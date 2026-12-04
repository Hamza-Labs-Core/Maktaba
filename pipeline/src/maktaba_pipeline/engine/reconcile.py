"""The reconciler (plan 06-11 section 6.5).

Runs every 60 s on whichever worker holds the leader lock (Postgres: a session
advisory lock held for the pass, engine/leader.py; on SQLite there is one process, so it
is always the leader). It repairs and schedules:

1. ``done`` rows whose propagation never ran (a crash between a legacy
   handler's ``mark_done`` and the engine bookkeeping);
2. a scheduled ``youtube_sync`` refresh for libraries that have YouTube channels;
3. the version sweep: after a stage ``version`` bump, every subject whose last
   success ran at an older version is queued once (bulk priority 500);
4. the periodic library sweep (story 9.3): a library whose
   ``settings.sweep_interval_sec`` is above 0 gets a ``scan`` once its last one is
   that old (0, the default: only scans someone asks for);
5. the periodic stages: a catalog stage with ``every_minutes_rule`` (Plex Live TV's
   channel-map check) is queued once that many minutes passed since its last job
   (0: never);
6. the semantic store (Epic 43): once search reads ``segment_embeddings``, a video whose
   last ``index`` succeeded but has no vector there (a new home after a switchover: the
   machines' copies hold none) is indexed again; its fingerprint says so
   (stages/index.py);
7. the file trash (Epic 47): a ``trash_purge`` once a day for each library whose trash
   holds an entry past its ``purge_after``;
8. thumbnails in a folder's ``.thumbs/`` (2026-11): a ``thumb_hash`` once for each video
   whose latest one found no thumbnail of its own, so one found there now is used;
9. results a Windows runner read wrong on a share (v0.3.105, story 54.23): a ``thumb_small``
   that ended done with no thumbnail, and a ``dedup_apply`` failed as its keeper unreadable,
   are queued once more (:func:`_share_miss_sweep`);
10. YouTube sources from the links (slot 0182): every library's sources are derived from
   its linked videos (:mod:`..library_mgmt.youtube_derive`, new ones off) when no library
   was decided yet or the last decision is ``MAKTABA_YT_DERIVE_HOURS`` old (default 6;
   0: never). The first pass after the update covers the links made before it.
"""

from __future__ import annotations

import asyncio
import contextlib
import os
import weakref
from collections.abc import Mapping
from dataclasses import dataclass
from datetime import UTC, datetime, timedelta
from typing import Any
from uuid import UUID

from ..log import get_logger
from .enqueue import enqueue_job
from .graph import CATALOG_ID, EPIC47_PRIORITIES, StageDef
from .leader import leader
from .propagate import after_legacy_done
from .sql import is_pg, loads, now, parse_ts, to_ts, uid

__all__ = ["LEADER_KEY", "ReconcileReport", "reconcile_once", "run_reconciler"]

_log = get_logger()

SUCCESS = "('changed','unchanged','skipped_unchanged','imported')"
SWEEP_BATCH = 1000
SWEEP_PRIORITY = 500
UNPROPAGATED_AFTER_SEC = 60
DEFAULT_YT_REFRESH_HOURS = 168
#: Epic 47: a library with a YouTube source turned on refreshes daily by default
DEFAULT_SOURCE_REFRESH_HOURS = 24.0
SOURCE_REFRESH_PRIORITY = 110
#: Epic 47: the trash is emptied of what is past its grace period once a day
TRASH_PURGE_EVERY_HOURS = 24.0
#: the leader lock (Postgres): ``hashtext`` of it, a session advisory lock held for a pass
LEADER_KEY = "maktaba.reconciler"


@dataclass(frozen=True, slots=True)
class ReconcileReport:
    leader: bool
    propagated: int = 0
    yt_refresh: int = 0
    version_sweep: int = 0
    library_sweep: int = 0
    periodic: int = 0
    semantic_missing: int = 0
    trash_purge: int = 0
    thumbs_dir: int = 0
    #: libraries the YouTube source derivation made a source for (slot 0182)
    yt_derive: int = 0
    #: jobs queued again whose result a Windows runner read wrong on a share (54.23)
    share_miss: int = 0
    #: probed videos whose identity stage never ran, queued it (posters, transcripts)
    identity: int = 0


async def reconcile_once(
    db: Any,
    graph: Mapping[str, StageDef],
    *,
    yt_refresh_hours: float | None = None,
    at: datetime | None = None,
) -> ReconcileReport:
    """One reconciliation pass; returns what it did (``leader=False`` => nothing).

    There is no transaction around the pass, on either dialect: each unit of work
    commits on its own. The units are what must be atomic, and each already is: one
    enqueue (Postgres: one ``processing_jobs_enqueue`` statement; SQLite:
    ``_enqueue_sqlite``'s transaction, the coalescing and a sweep's reason together), one
    legacy repair (``finalize_success``'s transaction, guarded by ``propagated_at IS
    NULL``), one ``propagated_at`` mark (a statement). A pass stopped between them leaves
    only whole units; the next pass does the rest, as each step only selects what is
    still to do. Another loop may write between a step's read and its enqueue: the
    enqueue's coalescing makes that at most a rerun request.

    SQLite: every loop of the process shares one connection behind a lock, and one
    transaction over the pass held it for the pass (a 1000-row sweep: thousands of
    statements), long enough to miss the worker's heartbeat. There is one process, so it
    is always the leader.

    Postgres: one transaction over the pass also held the leader lock
    (``pg_try_advisory_xact_lock``), so the jobs it queued could not be claimed before
    the whole pass committed, and its row locks lasted as long. The leader lock is now a
    session lock on a connection of its own (engine/leader.py), held for the pass; the
    units run on other pool connections. Two workers never run passes at once, a dead
    worker's lock ends with its connection, and a stopped pass is finished by the next
    one, whichever worker runs it."""
    t = at or now()
    if not is_pg(db):
        return await _pass(db, graph, t, yt_refresh_hours)
    async with leader(db, LEADER_KEY) as got:
        if not got:
            return ReconcileReport(leader=False)
        return await _pass(db, graph, t, yt_refresh_hours)


async def _pass(
    db: Any, graph: Mapping[str, StageDef], t: datetime, yt_refresh_hours: float | None
) -> ReconcileReport:
    propagated = await _repair_unpropagated(db, graph, t)
    refresh = await _youtube_refresh(db, graph, t, yt_refresh_hours)
    sweep = await _version_sweep(db, graph)
    scans = await _library_sweeps(db, graph, t)
    periodic = await _periodic_stages(db, graph, t)
    missing = await _semantic_sweep(db, graph) + await _partial_copy_sweep(db, graph)
    await _prune_superseded_embeddings(db, graph)
    purges = await _trash_purges(db, graph, t)
    thumbs = await _thumbs_dir_sweep(db, graph)
    derived = await _youtube_derive(db, t)
    share_miss = await _share_miss_sweep(db, graph)
    identity = await _identity_sweep(db, graph)
    return ReconcileReport(
        True,
        propagated,
        refresh,
        sweep,
        scans,
        periodic,
        missing,
        purges,
        thumbs,
        derived,
        share_miss,
        identity,
    )


#: slot 0182: how often every library's YouTube sources are derived again
DEFAULT_YT_DERIVE_HOURS = 6.0


async def _youtube_derive(db: Any, t: datetime) -> int:
    """Every library's YouTube sources from its linked videos, once the last decision is
    old enough (or none was made yet while links exist); the libraries given a source."""
    from ..library_mgmt import youtube_derive

    hours = float(os.environ.get("MAKTABA_YT_DERIVE_HOURS", DEFAULT_YT_DERIVE_HOURS))
    if hours <= 0:
        return 0
    last = parse_ts(await db.fetchval("SELECT max(decided_at) FROM youtube_source_decisions"))
    if last is not None and last > t - timedelta(hours=hours):
        return 0
    linked = await db.fetchval(
        "SELECT 1 FROM media_metadata_enrichment WHERE provider = 'youtube' LIMIT 1"
    )
    if linked is None:
        return 0
    decisions = await youtube_derive.derive(db)
    made = [d for d in decisions if d.created]
    _log.info(
        "youtube_sources_derive_pass",
        libraries=len(decisions),
        created=sum(len(d.created) for d in made),
        clashes=sum(1 for d in decisions if d.outcome == "clash"),
    )
    return len(made)


async def _repair_unpropagated(db: Any, graph: Mapping[str, StageDef], t: datetime) -> int:
    cutoff = to_ts(db, t - timedelta(seconds=UNPROPAGATED_AFTER_SEC))
    rows = await db.fetch(
        "SELECT id, stage FROM processing_jobs WHERE state = 'done' AND propagated_at IS NULL"
        " AND (finished_at IS NULL OR finished_at < $1) ORDER BY id LIMIT 500",
        cutoff,
    )
    n = 0
    for r in rows:
        stage = graph.get(r["stage"])
        if stage is not None and stage.legacy:
            res = await after_legacy_done(db, int(r["id"]), graph)
            n += 1 if res is not None else 0
        else:
            # no propagation can be reconstructed (engine rows finish atomically):
            # mark it so it is not retried forever
            await db.execute(
                "UPDATE processing_jobs SET propagated_at = $2 WHERE id = $1",
                int(r["id"]),
                to_ts(db, t),
            )
    return n


def _refresh_hours(settings: Any) -> float | None:
    """``settings.youtube.refresh_every_hours`` (Epic 47), or None when not set."""
    yt = settings.get("youtube") if isinstance(settings, dict) else None
    every = yt.get("refresh_every_hours") if isinstance(yt, dict) else None
    if isinstance(every, bool) or not isinstance(every, int | float) or every < 0:
        return None
    return float(every)


async def _youtube_refresh(
    db: Any, graph: Mapping[str, StageDef], t: datetime, hours: float | None
) -> int:
    """A ``youtube_sync`` for each library with YouTube channels or sources once its last
    one is old enough: the library's ``settings.youtube.refresh_every_hours`` (0: only by
    hand), else every :data:`DEFAULT_SOURCE_REFRESH_HOURS` for a library with a source
    turned on (Epic 47), else the old listing-only interval."""
    from .. import offline

    if "youtube_sync" not in graph or offline.offline():
        return 0  # offline (#640): nothing to fetch a listing with
    if hours is None:
        hours = float(os.environ.get("MAKTABA_YT_REFRESH_HOURS", DEFAULT_YT_REFRESH_HOURS))
    rows = await db.fetch(
        "SELECT l.id AS id, l.settings AS settings,"
        " EXISTS (SELECT 1 FROM youtube_sources s WHERE s.library_id = l.id"
        "   AND s.mode <> 'off') AS sources_on FROM libraries l"
        " WHERE l.deleted_at IS NULL AND (EXISTS (SELECT 1 FROM youtube_channels c"
        "   WHERE c.library_id = l.id) OR EXISTS (SELECT 1 FROM youtube_sources s"
        "   WHERE s.library_id = l.id AND s.mode <> 'off'))"
    )
    n = 0
    for r in rows:
        try:
            settings = loads(r["settings"])
        except ValueError:
            settings = None
        sources_on = bool(r["sources_on"])
        every = _refresh_hours(settings)
        if every is None:
            every = DEFAULT_SOURCE_REFRESH_HOURS if sources_on else hours
        if every <= 0:
            continue
        recent = await db.fetchval(
            "SELECT 1 FROM processing_jobs j WHERE j.subject_kind = 'library'"
            " AND j.subject_id = $1 AND j.stage = 'youtube_sync'"
            " AND (j.state IN ('pending','claimed','running','resuming','paused')"
            "      OR (j.state = 'done' AND j.finished_at >= $2)) LIMIT 1",
            str(r["id"]),
            to_ts(db, t - timedelta(hours=every)),
        )
        if recent:
            continue
        res = await enqueue_job(
            db,
            subject_kind="library",
            subject_id=UUID(str(r["id"])),
            stage="youtube_sync",
            # a library that downloads lists ahead of its back catalogue (300), which
            # shares the pool: at the sweep's 500 it would wait behind every batch
            priority=SOURCE_REFRESH_PRIORITY if sources_on else SWEEP_PRIORITY,
            reason={"why": "scheduled refresh", "by": "system"},
        )
        n += 1 if res.job_id is not None else 0
    return n


async def _trash_purges(db: Any, graph: Mapping[str, StageDef], t: datetime) -> int:
    """A ``trash_purge`` for each library whose trash holds an entry past its
    ``purge_after``, once :data:`TRASH_PURGE_EVERY_HOURS` passed since its last one
    (queued, running or finished); none while one is live."""
    if "trash_purge" not in graph:
        return 0
    rows = await db.fetch(
        "SELECT DISTINCT a.library_id AS id FROM file_actions a JOIN libraries l"
        " ON l.id = a.library_id WHERE l.deleted_at IS NULL AND a.state = 'done'"
        " AND a.trash_path IS NOT NULL AND a.purged_at IS NULL AND a.purge_after IS NOT NULL"
        " AND a.purge_after <= $1",
        to_ts(db, t),
    )
    cutoff = to_ts(db, t - timedelta(hours=TRASH_PURGE_EVERY_HOURS))
    n = 0
    for r in rows:
        recent = await db.fetchval(
            "SELECT 1 FROM processing_jobs WHERE subject_kind = 'library' AND subject_id = $1"
            " AND stage = 'trash_purge' AND (state IN ('pending','claimed','running','resuming',"
            "'paused') OR finished_at >= $2) LIMIT 1",
            r["id"],
            cutoff,
        )
        if recent is not None:
            continue
        res = await enqueue_job(
            db,
            subject_kind="library",
            subject_id=UUID(str(r["id"])),
            stage="trash_purge",
            priority=EPIC47_PRIORITIES["trash_purge"],
            reason={"why": "daily trash purge", "by": "system"},
        )
        n += 1 if res.job_id is not None else 0
    return n


async def _library_sweeps(db: Any, graph: Mapping[str, StageDef], t: datetime) -> int:
    """A ``scan`` for each library whose ``sweep_interval_sec`` has passed since its
    last scan (queued, running or finished); none while one is live."""
    if "scan" not in graph:
        return 0
    n = 0
    for r in await db.fetch("SELECT id, settings FROM libraries WHERE deleted_at IS NULL"):
        try:
            settings = loads(r["settings"])
        except ValueError:  # a malformed settings blob: no sweep for it
            continue
        every = settings.get("sweep_interval_sec") if isinstance(settings, dict) else None
        if isinstance(every, bool) or not isinstance(every, int | float) or every <= 0:
            continue
        cutoff = to_ts(db, t - timedelta(seconds=float(every)))
        recent = await db.fetchval(
            "SELECT 1 FROM processing_jobs WHERE subject_kind = 'library' AND subject_id = $1"
            " AND stage = 'scan' AND (state IN ('pending','claimed','running','resuming','paused')"
            " OR finished_at >= $2) LIMIT 1",
            r["id"],
            cutoff,
        )
        if recent is not None:
            continue
        res = await enqueue_job(
            db,
            subject_kind="library",
            subject_id=UUID(str(r["id"])),
            stage="scan",
            priority=SWEEP_PRIORITY,
            reason={"why": "periodic sweep", "by": "system", "every_sec": every},
        )
        n += 1 if res.job_id is not None else 0
    return n


async def _periodic_stages(db: Any, graph: Mapping[str, StageDef], t: datetime) -> int:
    """Each stage with ``every_minutes_rule``, for the catalog, once its interval has
    passed since its last job (queued, running or finished); none while one is live. A
    stage that is off (its extension disabled) is answered ``disabled`` by the enqueue and
    leaves no row."""
    from ..rules import read

    n = 0
    for stage in graph.values():
        if stage.every_minutes_rule is None or "catalog" not in stage.subject_kinds:
            continue
        section, name = stage.every_minutes_rule
        cfg, _, _ = await read(db, section)
        every = getattr(cfg, name, 0)
        if isinstance(every, bool) or not isinstance(every, int | float) or every <= 0:
            continue
        cutoff = to_ts(db, t - timedelta(minutes=float(every)))
        recent = await db.fetchval(
            "SELECT 1 FROM processing_jobs WHERE subject_kind = 'catalog' AND subject_id = $1"
            " AND stage = $2 AND (state IN ('pending','claimed','running','resuming','paused')"
            " OR finished_at >= $3) LIMIT 1",
            uid(CATALOG_ID),
            stage.name,
            cutoff,
        )
        if recent is not None:
            continue
        res = await enqueue_job(
            db,
            subject_kind="catalog",
            subject_id=CATALOG_ID,
            stage=stage.name,
            priority=SWEEP_PRIORITY,
            reason={"why": "periodic check", "by": "system", "every_minutes": every},
        )
        n += 1 if res.job_id is not None else 0
    return n


async def _version_sweep(db: Any, graph: Mapping[str, StageDef]) -> int:
    total = 0
    for stage in graph.values():
        if stage.legacy:
            continue
        rows = await db.fetch(
            "SELECT j.subject_kind AS kind, j.subject_id AS sid FROM processing_jobs j"
            " WHERE j.stage = $1 AND j.state = 'done' AND j.stage_version < $2"
            f" AND j.outcome IN {SUCCESS}"
            " AND j.id = (SELECT max(k.id) FROM processing_jobs k"
            "  WHERE k.subject_kind = j.subject_kind AND k.subject_id = j.subject_id"
            f"  AND k.stage = j.stage AND k.state = 'done' AND k.outcome IN {SUCCESS})"
            " AND NOT EXISTS (SELECT 1 FROM processing_jobs l WHERE l.subject_kind = j.subject_kind"
            "  AND l.subject_id = j.subject_id AND l.stage = j.stage"
            "  AND l.state IN ('pending','claimed','running','resuming','paused'))"
            " ORDER BY j.id LIMIT $3",
            stage.name,
            stage.version,
            SWEEP_BATCH,
        )
        for r in rows:
            res = await enqueue_job(
                db,
                subject_kind=r["kind"],
                subject_id=UUID(str(r["sid"])),
                stage=stage.name,
                priority=SWEEP_PRIORITY,
                reason={"why": f"{stage.name} version bumped", "by": "system"},
            )
            total += 1 if res.job_id is not None else 0
    return total


#: the reason of the ``thumb_hash`` jobs :func:`_thumbs_dir_sweep` queues; a video that
#: ever had one is not queued by it again
THUMBS_SWEEP_WHY = "thumbnail may be in .thumbs/"


async def _thumbs_dir_sweep(db: Any, graph: Mapping[str, StageDef]) -> int:
    """A ``thumb_hash`` once for each video whose latest run found no thumbnail of its own
    (it hashed the poster, or nothing). Until 2026-11 the stage looked next to the video
    only; a thumbnail in the folder's ``.thumbs/`` now changes the job's fingerprint, so
    such a video runs again (and ``thumb_small`` after it, the hash having changed) while
    every other one is skipped after a few stats. No file is touched here.

    Only results of the old rule are looked at (a run of this release records
    ``thumbs_dir`` in its summary), and each video is queued by this once (the reason
    marks it), so the sweep ends by itself. Imported results (mediaintel's, made from its
    own thumbnails) are left alone."""
    if "thumb_hash" not in graph:
        return 0

    def field(name: str) -> str:
        if is_pg(db):
            return f"(j.output_summary->>'{name}')"
        return f"json_extract(j.output_summary, '$.{name}')"

    source = field("source")
    rows = await db.fetch(
        "SELECT j.subject_id AS sid FROM processing_jobs j"
        " WHERE j.stage = 'thumb_hash' AND j.subject_kind = 'video' AND j.state = 'done'"
        " AND j.outcome IN ('changed','unchanged')"
        " AND j.id = (SELECT max(k.id) FROM processing_jobs k WHERE k.subject_kind = 'video'"
        "  AND k.subject_id = j.subject_id AND k.stage = 'thumb_hash' AND k.state = 'done'"
        "  AND k.outcome IN ('changed','unchanged','imported'))"
        f" AND ({source} IS NULL OR {source} LIKE 'poster.%')"
        # a run of this release looked in .thumbs/ already
        f" AND {field('thumbs_dir')} IS NULL"
        " AND NOT EXISTS (SELECT 1 FROM processing_jobs l WHERE l.subject_kind = 'video'"
        "  AND l.subject_id = j.subject_id AND l.stage = 'thumb_hash'"
        "  AND (l.state IN ('pending','claimed','running','resuming','paused')"
        "   OR CAST(l.reasons AS TEXT) LIKE $1))"
        " AND EXISTS (SELECT 1 FROM videos v WHERE v.id = j.subject_id AND v.deleted_at IS NULL)"
        " ORDER BY j.id LIMIT $2",
        f"%{THUMBS_SWEEP_WHY}%",
        SWEEP_BATCH,
    )
    n = 0
    for r in rows:
        res = await enqueue_job(
            db,
            subject_kind="video",
            subject_id=UUID(str(r["sid"])),
            stage="thumb_hash",
            priority=SWEEP_PRIORITY,
            reason={"why": THUMBS_SWEEP_WHY, "by": "system"},
        )
        n += 1 if res.job_id is not None else 0
    return n


#: #977's merge (2026-11-08 06:34:50 UTC), the first build whose Windows runners ran
#: first-party stages, so no result before it was read in one; v0.3.105 shipped it
SHARE_MISS_SINCE = datetime(2026, 11, 8, 6, 34, 50, tzinfo=UTC)
#: the reason of the jobs :func:`_share_miss_sweep` queues; a subject that ever had one is
#: not queued by it again
SHARE_MISS_WHY = "a Windows runner read a share file as missing (54.23)"


def _on_share(path: str) -> bool:
    from ..plugins.native import remote_path
    from .paths import to_local

    try:
        return remote_path(to_local(path))
    except (OSError, ValueError):
        return False


async def _share_miss_sweep(db: Any, graph: Mapping[str, StageDef]) -> int:
    """Results a Windows runner read wrong on a share, queued once more (story 54.23).

    On v0.3.105 a runner answered a refused look on a share as a missing file (fixed by
    #988), and two results of it stay without a rerun of their own:

    * ``thumb_small`` ended done with no thumbnail (its sidecar look found nothing). Its
      input fingerprint is unchanged, so a plain rerun would be skipped: it is queued
      forced;
    * ``dedup_apply`` failed as ``keeper_unreadable`` (a library written in full has no
      broker there, so the keeper's probe failed). The group went back to review; the job
      is queued with the approval it carried, and the merge's own checks run again.

    Only results since :data:`SHARE_MISS_SINCE` whose file is on a share (a
    ``\\\\server\\share`` path or a mapped network drive) are looked at, each subject is
    queued by this once (the reason marks it), and a subject with a live job is left alone,
    so the sweep ends by itself. A ``convert_mp4`` failed as ``file_missing`` needs nothing
    here: the next completed scan queues it again once the file answers
    (:mod:`.missing_files`)."""
    since = to_ts(db, SHARE_MISS_SINCE)
    n = 0

    def field(name: str) -> str:
        if is_pg(db):
            return f"(j.output_summary->>'{name}')"
        return f"json_extract(j.output_summary, '$.{name}')"

    def untouched(stage: str, kind: str) -> str:
        return (
            " AND NOT EXISTS (SELECT 1 FROM processing_jobs l"
            f" WHERE l.subject_kind = '{kind}' AND l.subject_id = j.subject_id"
            f" AND l.stage = '{stage}'"
            " AND (l.state IN ('pending','claimed','running','resuming','paused')"
            "  OR CAST(l.reasons AS TEXT) LIKE $1))"
            " AND j.id = (SELECT max(k.id) FROM processing_jobs k"
            f" WHERE k.subject_kind = '{kind}' AND k.subject_id = j.subject_id"
            f" AND k.stage = '{stage}')"
        )

    marker = f"%{SHARE_MISS_WHY}%"
    if "thumb_small" in graph:
        rows = await db.fetch(
            "SELECT j.subject_id AS sid, v.path AS path FROM processing_jobs j"
            " JOIN videos v ON v.id = j.subject_id"
            " WHERE j.stage = 'thumb_small' AND j.subject_kind = 'video' AND j.state = 'done'"
            f" AND {field('reason')} = 'no_thumbnail' AND j.finished_at >= $2"
            " AND v.deleted_at IS NULL"
            + untouched("thumb_small", "video")
            + " ORDER BY j.id LIMIT $3",
            marker,
            since,
            SWEEP_BATCH,
        )
        for r in rows:
            if not await asyncio.to_thread(_on_share, str(r["path"])):
                continue
            res = await enqueue_job(
                db,
                subject_kind="video",
                subject_id=UUID(str(r["sid"])),
                stage="thumb_small",
                priority=SWEEP_PRIORITY,
                force=True,
                reason={"why": SHARE_MISS_WHY, "by": "system"},
            )
            n += 1 if res.job_id is not None else 0
    if "dedup_apply" in graph:
        rows = await db.fetch(
            "SELECT j.subject_id AS sid, j.payload AS payload, l.roots AS roots"
            " FROM processing_jobs j"
            " JOIN duplicate_groups g ON g.id = j.subject_id"
            " JOIN libraries l ON l.id = g.library_id"
            " WHERE j.stage = 'dedup_apply' AND j.subject_kind = 'dup_group'"
            " AND j.state = 'failed' AND j.error_cause LIKE 'keeper_unreadable%'"
            " AND j.finished_at >= $2 AND g.status = 'failed'"
            + untouched("dedup_apply", "dup_group")
            + " ORDER BY j.id LIMIT $3",
            marker,
            since,
            SWEEP_BATCH,
        )
        from .failure_policy import _roots

        for r in rows:
            roots = _roots(r["roots"])
            if not any([await asyncio.to_thread(_on_share, x) for x in roots]):
                continue
            payload = loads(r["payload"]) if r["payload"] is not None else None
            res = await enqueue_job(
                db,
                subject_kind="dup_group",
                subject_id=UUID(str(r["sid"])),
                stage="dedup_apply",
                priority=SWEEP_PRIORITY,
                force=True,
                reason={"why": SHARE_MISS_WHY, "by": "system"},
                payload=payload if isinstance(payload, dict) else None,
            )
            n += 1 if res.job_id is not None else 0
    return n


#: the reason of the ``content_hash`` jobs :func:`_identity_sweep` queues
IDENTITY_SWEEP_WHY = "probed, its identity stage never ran: no poster or transcript followed"


async def _identity_sweep(db: Any, graph: Mapping[str, StageDef]) -> int:
    """A ``content_hash`` once for each video whose latest probe succeeded and that never
    had one. The poster (``thumbnail``), the small copy and the transcript follow
    ``content_hash``, and until the first probe asked for it (Epic 59) only an imported
    video was ever given one: every video a scan or a download found had no poster and no
    transcript. A video that has any ``content_hash`` job is left alone, so the sweep ends
    by itself; the stage reads only the head and tail of each file."""
    if "content_hash" not in graph or "probe" not in graph:
        return 0
    rows = await db.fetch(
        "SELECT j.subject_id AS sid FROM processing_jobs j"
        " JOIN videos v ON v.id = j.subject_id"
        " WHERE j.stage = 'probe' AND j.subject_kind = 'video' AND j.state = 'done'"
        f" AND j.outcome IN {SUCCESS} AND v.deleted_at IS NULL"
        " AND j.id = (SELECT max(k.id) FROM processing_jobs k WHERE k.subject_kind = 'video'"
        "  AND k.subject_id = j.subject_id AND k.stage = 'probe')"
        " AND NOT EXISTS (SELECT 1 FROM processing_jobs h WHERE h.subject_kind = 'video'"
        "  AND h.subject_id = j.subject_id AND h.stage = 'content_hash')"
        " ORDER BY j.id LIMIT $1",
        SWEEP_BATCH,
    )
    n = 0
    for r in rows:
        res = await enqueue_job(
            db,
            subject_kind="video",
            subject_id=UUID(str(r["sid"])),
            stage="content_hash",
            priority=SWEEP_PRIORITY,
            reason={"why": IDENTITY_SWEEP_WHY, "by": "system"},
        )
        n += 1 if res.job_id is not None else 0
    return n


async def _semantic_sweep(db: Any, graph: Mapping[str, StageDef]) -> int:
    """An ``index`` for each video whose latest index job succeeded, whose active
    transcript has words, and that has no vector in ``segment_embeddings`` (a switchover's
    new home; a video whose vectors were only in Chroma, retired in story 43.5). A failed
    or live job is the latest: not queued again."""
    if not is_pg(db) or "index" not in graph:
        return 0
    from ..search.pgstore import copy_lock_held, store_state

    state = await store_state(db)
    if not state.ready or state.copying or await copy_lock_held(db):
        return 0  # the Chroma copy is bringing the vectors (story 43.5)
    rows = await db.fetch(
        "SELECT j.subject_id AS sid FROM processing_jobs j"
        " WHERE j.stage = 'index' AND j.subject_kind = 'video' AND j.state = 'done'"
        f" AND j.outcome IN {SUCCESS}"
        " AND j.id = (SELECT max(k.id) FROM processing_jobs k"
        "  WHERE k.subject_kind = 'video' AND k.subject_id = j.subject_id AND k.stage = 'index')"
        " AND NOT EXISTS (SELECT 1 FROM segment_embeddings e WHERE e.video_id = j.subject_id)"
        " AND EXISTS (SELECT 1 FROM transcripts t"
        "  JOIN transcript_segments s ON s.transcript_id = t.id"
        "  WHERE t.video_id = j.subject_id AND t.is_active AND btrim(s.text) <> '')"
        " ORDER BY j.id LIMIT $1",
        SWEEP_BATCH,
    )
    n = 0
    for r in rows:
        res = await enqueue_job(
            db,
            subject_kind="video",
            subject_id=UUID(str(r["sid"])),
            stage="index",
            priority=SWEEP_PRIORITY,
            reason={"why": "no vectors in segment_embeddings", "by": "system"},
        )
        n += 1 if res.job_id is not None else 0
    return n


#: the videos one pass of :func:`_partial_copy_sweep` looks at
PARTIAL_SWEEP_BATCH = 500

#: where this process's partial-copy sweep is: the last video id looked at ("" before the
#: first), None once a whole pass found the copy's videos complete
_partial_cursor: str | None = ""


async def _partial_copy_sweep(db: Any, graph: Mapping[str, StageDef]) -> int:
    """Story 43.5: a home whose Chroma copy (story 43.3, a release before) stopped part
    way and whose Chroma folder is gone (so no copy runs to finish it) has videos with
    some of their vectors only: the copy committed page by page. While
    ``semantic_store_state`` says such a copy was under way (rows copied, never done)
    and no copy is running here, each pass looks at the next :data:`PARTIAL_SWEEP_BATCH`
    videos by id and queues
    an ``index`` for each whose latest index job succeeded and whose active transcript
    has more non-blank segments than vectors. Once a whole pass is done it stops (until
    the process starts again): bounded work each minute, nothing written but the jobs."""
    global _partial_cursor
    if _partial_cursor is None or not is_pg(db) or "index" not in graph:
        return 0
    from ..search.pgstore import copy_lock_held, store_state

    state = await store_state(db)
    if not state.ready or state.copying or await copy_lock_held(db):
        return 0  # the copy itself finishes what it began
    try:
        partial = await db.fetchval(
            "SELECT EXISTS (SELECT 1 FROM semantic_store_state"
            " WHERE copy_done_at IS NULL AND copied_rows > 0)"
        )
    except Exception:  # noqa: BLE001 - no state table: no copy ever ran
        partial = False
    if not partial:
        _partial_cursor = None
        return 0
    vids = await db.fetch(
        "SELECT id FROM videos WHERE id::text > $1 ORDER BY id::text LIMIT $2",
        _partial_cursor,
        PARTIAL_SWEEP_BATCH,
    )
    if not vids:
        _partial_cursor = None
        return 0
    _partial_cursor = str(vids[-1]["id"])
    rows = await db.fetch(
        "SELECT v.id AS sid FROM unnest($1::uuid[]) AS v(id)"
        " JOIN LATERAL (SELECT t.id FROM transcripts t WHERE t.video_id = v.id AND t.is_active"
        "  ORDER BY t.created_at DESC, t.id DESC LIMIT 1) a ON true"
        " WHERE (SELECT j.state = 'done' AND j.outcome IN " + SUCCESS + " FROM processing_jobs j"
        "  WHERE j.subject_kind = 'video' AND j.subject_id = v.id AND j.stage = 'index'"
        "  ORDER BY j.id DESC LIMIT 1)"
        " AND (SELECT count(*) FROM transcript_segments s"
        "  WHERE s.transcript_id = a.id AND btrim(s.text) <> '')"
        " > (SELECT count(*) FROM segment_embeddings e JOIN transcript_segments s"
        "  ON s.id = e.segment_id WHERE e.video_id = v.id AND s.transcript_id = a.id)",
        [str(r["id"]) for r in vids],
    )
    n = 0
    for r in rows:
        res = await enqueue_job(
            db,
            subject_kind="video",
            subject_id=UUID(str(r["sid"])),
            stage="index",
            priority=SWEEP_PRIORITY,
            reason={"why": "vectors copied from Chroma in part", "by": "system"},
        )
        n += 1 if res.job_id is not None else 0
    return n


#: bounded rows deleted per reconciler pass when reclaiming superseded embedder vectors
EMBEDDING_PRUNE_BATCH = 10_000
#: last active embedder id confirmed clean (zero rows of other models left) per db
_pruned_clean_model: weakref.WeakKeyDictionary[Any, str] = weakref.WeakKeyDictionary()


async def _prune_superseded_embeddings(db: Any, graph: Mapping[str, StageDef]) -> int:
    """Reclaim superseded-model rows from ``segment_embeddings`` in bounded batches once
    a rollout cutover is complete (never while ``resolve_search_model`` still serves the
    fallback model). Once a pass deletes 0 rows for the active model, skips subsequent
    scans until the active model changes."""
    if not is_pg(db) or "index" not in graph:
        return 0
    from ..search.pgstore import (
        copy_lock_held,
        prune_superseded_models,
        resolve_search_model,
        store_state,
    )
    from ..search.semantic import (
        DEFAULT_EMBED_MODEL,
        MODEL_ENV,
        active_embed_model_ref,
        embed_model_fingerprint,
    )

    state = await store_state(db)
    if not state.ready or state.copying or await copy_lock_held(db):
        return 0
    try:
        preferred_ref = await active_embed_model_ref(db)
    except Exception:  # noqa: BLE001 - settings unavailable: never prune blindly
        return 0
    fallback_ref = os.getenv(MODEL_ENV, "").strip() or DEFAULT_EMBED_MODEL
    preferred_id = embed_model_fingerprint(preferred_ref)
    fallback_id = embed_model_fingerprint(fallback_ref)
    try:
        if _pruned_clean_model.get(db) == preferred_id:
            return 0
    except TypeError:
        pass
    chosen = await resolve_search_model(db, preferred_id, fallback_id)
    if chosen != preferred_id:
        return 0
    deleted = await prune_superseded_models(
        db, preferred_id, fallback_id, batch_size=EMBEDDING_PRUNE_BATCH
    )
    try:
        if deleted == 0:
            _pruned_clean_model[db] = preferred_id
        else:
            _pruned_clean_model.pop(db, None)
    except TypeError:
        pass
    if deleted > 0:
        _log.info("segment_embeddings_pruned", model=preferred_id, deleted=deleted)
    return deleted


async def run_reconciler(
    db: Any,
    graph: Mapping[str, StageDef],
    stop: asyncio.Event,
    *,
    interval_sec: float = 60.0,
) -> None:
    while not stop.is_set():
        try:
            report = await reconcile_once(db, graph)
            if report.leader and (
                report.propagated or report.yt_refresh or report.version_sweep
                or report.library_sweep or report.periodic or report.semantic_missing
                or report.thumbs_dir or report.yt_derive or report.identity
            ):  # fmt: skip
                _log.info(
                    "reconciled",
                    propagated=report.propagated,
                    yt_refresh=report.yt_refresh,
                    version_sweep=report.version_sweep,
                    library_sweep=report.library_sweep,
                    periodic=report.periodic,
                    semantic_missing=report.semantic_missing,
                    thumbs_dir=report.thumbs_dir,
                    yt_derive=report.yt_derive,
                    identity=report.identity,
                )
        except Exception:  # noqa: BLE001 - the reconciler must never take the worker down
            _log.exception("reconcile_failed")
        with contextlib.suppress(TimeoutError, asyncio.TimeoutError):  # noqa: UP041
            await asyncio.wait_for(stop.wait(), timeout=interval_sec)
