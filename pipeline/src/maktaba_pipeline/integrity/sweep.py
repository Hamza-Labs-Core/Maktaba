"""The file check: is each video's file still the one Maktaba read (story 24.7)?

The home's worker reads the start and end of a few files at a time, so that every video is
read about once a week, and compares them with ``videos.content_hash``
(:func:`.verify.verify_video`). A file whose content or size changed while its date did not
was not edited or replaced: the disk lost or changed bytes. It is reported, never acted on:
the System health page lists it (api ``handlers/systemstatus/filecheck.go``), and it is
read again the next day, so the line clears by itself once the file is good.

Not a damaged file, and never called one:

* a file whose date changed: the next scan reads it and updates its row;
* a file that is not there, or whose library folder does not answer: scans and the
  dependency checks handle those (it is looked at again the next day);
* a row that changed while its file was read (a conversion put a new file in place).

``integrity_checks`` keeps each video's latest check, and its problems for 90 days.
"""

from __future__ import annotations

import asyncio
import contextlib
import math
import os
import uuid
from dataclasses import dataclass
from datetime import datetime, timedelta
from typing import Any

from ..engine.leader import leader
from ..engine.paths import find_existing, to_local
from ..engine.sql import is_pg, now, parse_ts, to_ts, uid
from ..log import get_logger
from .verify import IntegrityResult, verify_video

__all__ = ["DAMAGED", "FileCheckReport", "check_once", "run_file_check"]

_log = get_logger()

#: the pass's leader lock (Postgres): one worker of the home checks at a time
LEADER_KEY = "maktaba.file_check"
#: ``integrity_checks.error`` of a damaged file starts with this; the API reads it
#: (handlers/systemstatus/filecheck.go)
DAMAGED = "damaged: "
#: each file about once in this time; one with a problem again the next day
EVERY = timedelta(days=7)
AGAIN = timedelta(days=1)
INTERVAL_S = 3600.0
#: the first pass, once the start's own work is done; well under the time between updates
FIRST_S = 300.0
#: files of one pass: the library's share of the week, between these
MIN_BATCH = 20
MAX_BATCH = 500
#: a read that takes longer (a stalled share) ends the pass
READ_TIMEOUT_S = 120.0
#: how far a file's date may be from the recorded one and still be the same (a database
#: and a share keep different fractions of a second; FAT keeps two seconds)
SAME_DATE_S = 2.0
KEEP_PROBLEMS = timedelta(days=90)


@dataclass(frozen=True, slots=True)
class FileCheckReport:
    checked: int = 0
    damaged: int = 0
    #: the pass ended early: a file did not answer in time
    stalled: bool = False


@dataclass(frozen=True, slots=True)
class _Look:
    """What one look at a file found: ``error`` is what the row records."""

    result: IntegrityResult
    error: str | None


#: a file whose library folder does not answer
_AWAY = _Look(IntegrityResult(False, None, None, None, None, None), "folder away")

_PENDING_PG = "COALESCE(v.metadata ->> 'hash_pending', '') <> 'true'"
_PENDING_SQLITE = "COALESCE(json_extract(v.metadata, '$.hash_pending'), 0) <> 1"

_ROW = (
    "SELECT path, size_bytes, mtime, content_hash FROM videos WHERE id = $1 AND deleted_at IS NULL"
)


def _due_sql(pg: bool) -> str:
    return (
        "SELECT v.id, v.path, v.size_bytes, v.mtime, v.content_hash, l.roots"
        " FROM videos v JOIN libraries l ON l.id = v.library_id"
        " LEFT JOIN (SELECT video_id, max(checked_at) AS at FROM integrity_checks"
        "   GROUP BY video_id) c ON c.video_id = v.id"
        " LEFT JOIN integrity_checks last ON last.video_id = c.video_id"
        "   AND last.checked_at = c.at"
        " WHERE v.deleted_at IS NULL AND l.deleted_at IS NULL"
        " AND v.missing_confirmed_at IS NULL"
        f" AND {_PENDING_PG if pg else _PENDING_SQLITE}"
        " AND (c.at IS NULL OR c.at < $1 OR (last.error IS NOT NULL AND c.at < $2))"
        " ORDER BY (c.at IS NOT NULL), c.at, v.id LIMIT $3"
    )


def _look(path: str, size: int, digest: str, recorded: datetime | None) -> _Look:
    """Read the file (in a thread). A mismatch or a failed read is tried once more: only
    what two reads agree on is called damaged."""
    local = find_existing(to_local(path))
    result = verify_video(path=local, expected_size=size, expected_hash=digest)
    if result.is_ok() or not result.file_present:
        return _Look(result, result.error)
    if not _same_date(local, recorded):
        return _Look(result, None)  # edited or replaced: the next scan's work
    again = verify_video(path=local, expected_size=size, expected_hash=digest)
    if again.is_ok() or not again.file_present:
        return _Look(again, again.error)
    if (again.size_bytes, again.content_hash) != (result.size_bytes, result.content_hash):
        return _Look(again, "two reads differ")
    if not _same_date(local, recorded):  # being written while it was read
        return _Look(again, None)
    return _Look(again, f"{DAMAGED}{again.error}")


def _same_date(local: str, recorded: datetime | None) -> bool:
    if recorded is None:
        return False
    try:
        return abs(os.stat(local).st_mtime - recorded.timestamp()) <= SAME_DATE_S
    except OSError:
        return False


async def _record(db: Any, video_id: str, look: _Look, at: datetime) -> None:
    pg = is_pg(db)
    r = look.result

    def flag(v: bool) -> Any:
        return v if pg else int(v)

    async with db.transaction():
        await db.execute(
            "DELETE FROM integrity_checks WHERE video_id = $1"
            " AND (error IS NULL OR checked_at < $2)",
            video_id,
            to_ts(db, at - KEEP_PROBLEMS),
        )
        await db.execute(
            "INSERT INTO integrity_checks"
            " (id, video_id, checked_at, file_present, size_bytes, content_hash, error)"
            " VALUES ($1, $2, $3, $4, $5, $6, $7)",
            str(uuid.uuid4()),
            video_id,
            to_ts(db, at),
            flag(r.file_present),
            r.size_bytes,
            r.content_hash,
            None if look.error is None else look.error[:300],
        )


async def check_once(
    db: Any, *, at: datetime | None = None, limit: int | None = None
) -> FileCheckReport | None:
    """One pass; None when another worker of the home is at it."""
    if not is_pg(db):
        return await _pass(db, at or now(), limit)
    async with leader(db, LEADER_KEY) as got:
        return await _pass(db, at or now(), limit) if got else None


async def _pass(db: Any, t: datetime, limit: int | None) -> FileCheckReport:
    from ..engine.failure_policy import _roots, read_config, root_answers

    if limit is None:
        total = int(await db.fetchval("SELECT count(*) FROM videos WHERE deleted_at IS NULL") or 0)
        share = math.ceil(total * INTERVAL_S / EVERY.total_seconds())
        limit = min(MAX_BATCH, max(MIN_BATCH, share))
    rows = await db.fetch(_due_sql(is_pg(db)), to_ts(db, t - EVERY), to_ts(db, t - AGAIN), limit)
    if not rows:
        return FileCheckReport()
    timeout = (await read_config(db)).probe_timeout_seconds
    answers: dict[str, bool] = {}
    checked = damaged = 0
    for row in rows:
        roots = [r for r in _roots(row["roots"]) if _under(str(row["path"]), r)]
        for root in roots:
            if root not in answers:
                answers[root] = await root_answers(root, timeout)
        vid = str(uid(row["id"]))
        if not any(answers[r] for r in roots):
            # recorded, so that the files of a share that is off are not the first ones due
            # in every pass, before those that can be read
            await _record(db, vid, _AWAY, t)
            continue
        before = _facts(row)
        try:
            look = await asyncio.wait_for(asyncio.to_thread(_look, *before), READ_TIMEOUT_S)
        except TimeoutError:
            _log.warning("file_check_stalled", video_id=vid, timeout_sec=READ_TIMEOUT_S)
            return FileCheckReport(checked, damaged, stalled=True)
        if not look.result.file_present or look.error is not None:
            # the folder went away meanwhile, or the row's file was replaced
            if not any([await root_answers(r, timeout) for r in roots]):
                await _record(db, vid, _AWAY, t)
                continue
            fresh = await db.fetchrow(_ROW, vid)
            if fresh is None or _facts(fresh) != before:
                continue
        await _record(db, vid, look, t)
        checked += 1
        if look.error is not None and look.error.startswith(DAMAGED):
            damaged += 1
            _log.warning("file_damaged", video_id=vid, path=before[0], error=look.error)
    return FileCheckReport(checked, damaged)


def _facts(row: Any) -> tuple[str, int, str, datetime | None]:
    return (
        str(row["path"]),
        int(row["size_bytes"]),
        str(row["content_hash"]),
        parse_ts(row["mtime"]),
    )


def _under(path: str, root: str) -> bool:
    p, r = path.replace("\\", "/"), root.replace("\\", "/").rstrip("/")
    return p.startswith(f"{r}/")


async def run_file_check(
    db: Any,
    stop: asyncio.Event,
    *,
    first_sec: float = FIRST_S,
    interval_sec: float = INTERVAL_S,
) -> None:
    """A pass ``first_sec`` after the start and then every ``interval_sec`` until ``stop``
    (what is due is in the database, so a restart repeats nothing); never takes the worker
    down."""
    wait = first_sec
    while True:
        with contextlib.suppress(TimeoutError):
            await asyncio.wait_for(stop.wait(), timeout=wait)
        wait = interval_sec
        if stop.is_set():
            return
        try:
            report = await check_once(db)
            if report is not None and (report.checked or report.stalled):
                _log.info(
                    "files_checked",
                    checked=report.checked,
                    damaged=report.damaged,
                    stalled=report.stalled,
                )
        except Exception:  # noqa: BLE001 - a check must never take the worker down
            _log.exception("file_check_failed")
