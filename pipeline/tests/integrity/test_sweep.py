"""Story 24.7: the weekly file check finds a file whose bytes changed under its old date,
and calls nothing else damaged."""

from __future__ import annotations

import asyncio
import json
import os
import threading
from datetime import UTC, datetime, timedelta
from pathlib import Path
from typing import Any
from uuid import UUID

import pytest

from maktaba_pipeline.engine.sql import is_pg, now, to_ts
from maktaba_pipeline.identity import hash_file
from maktaba_pipeline.integrity import sweep
from maktaba_pipeline.integrity.sweep import DAMAGED, check_once, run_file_check
from maktaba_pipeline.integrity.verify import verify_video
from maktaba_pipeline.runtime import Database
from tests.engine.factory import make_library, make_video

DATE = datetime(2024, 5, 1, 12, tzinfo=UTC)


async def _library(db: Database, root: Path) -> UUID:
    lib = await make_library(db)
    roots = [root.as_posix()]
    await db.execute(
        "UPDATE libraries SET roots = $1 WHERE id = $2",
        roots if is_pg(db) else json.dumps(roots),
        str(lib),
    )
    return lib


def _write(f: Path, data: bytes, date: datetime = DATE) -> None:
    f.write_bytes(data)
    os.utime(f, (date.timestamp(), date.timestamp()))


async def _video(db: Database, lib: UUID, f: Path, data: bytes = b"a good file") -> UUID:
    """A video as a scan leaves it: the file, and the row that holds what was read."""
    _write(f, data)
    vid = await make_video(db, lib, filename=f.name, path=f.as_posix(), size=len(data), mtime=DATE)
    await db.execute(
        "UPDATE videos SET content_hash = $1 WHERE id = $2", hash_file(f).content_hash, str(vid)
    )
    return vid


async def _checks(db: Database, vid: UUID) -> list[tuple[bool, str | None]]:
    rows = await db.fetch(
        "SELECT file_present, error FROM integrity_checks WHERE video_id = $1 ORDER BY checked_at",
        str(vid),
    )
    return [(bool(r["file_present"]), r["error"]) for r in rows]


@pytest.mark.anyio
async def test_a_file_whose_bytes_changed_under_its_old_date_is_damaged(
    db: Database, tmp_path: Path
) -> None:
    lib = await _library(db, tmp_path)
    good = await _video(db, lib, tmp_path / "good.mp4", b"good")
    rotten = await _video(db, lib, tmp_path / "rotten.mp4", b"was fine")
    short = await _video(db, lib, tmp_path / "short.mp4", b"was whole")
    _write(tmp_path / "rotten.mp4", b"was f\x00ne")
    _write(tmp_path / "short.mp4", b"was")

    report = await check_once(db)

    assert report is not None and (report.checked, report.damaged) == (3, 2)
    assert await _checks(db, good) == [(True, None)]
    assert await _checks(db, rotten) == [(True, f"{DAMAGED}hash mismatch")]
    assert await _checks(db, short) == [(True, f"{DAMAGED}size mismatch: expected 9, got 3")]
    # reported, never acted on
    state = await db.fetchval("SELECT deleted_at FROM videos WHERE id = $1", str(rotten))
    assert state is None and (tmp_path / "rotten.mp4").exists()


@pytest.mark.anyio
async def test_an_edited_a_missing_and_an_unread_file_are_not_damaged(
    db: Database, tmp_path: Path
) -> None:
    lib = await _library(db, tmp_path)
    edited = await _video(db, lib, tmp_path / "edited.mp4", b"first cut")
    _write(tmp_path / "edited.mp4", b"second cut", DATE + timedelta(days=3))
    gone = await _video(db, lib, tmp_path / "gone.mp4", b"gone")
    (tmp_path / "gone.mp4").unlink()
    pending = await _video(db, lib, tmp_path / "pending.mp4", b"pending")
    await db.execute(
        "UPDATE videos SET content_hash = $1, metadata = $2 WHERE id = $3",
        "0" * 64,
        json.dumps({"hash_pending": True}),
        str(pending),
    )

    report = await check_once(db)

    assert report is not None and report.damaged == 0
    assert await _checks(db, edited) == [(True, None)]
    assert await _checks(db, gone) == [(False, "missing")]
    assert await _checks(db, pending) == []


@pytest.mark.anyio
async def test_a_share_that_is_off_is_no_damage_and_holds_nothing_up(
    db: Database, tmp_path: Path
) -> None:
    off = await _library(db, tmp_path / "off")
    (tmp_path / "off").mkdir()
    away = [await _video(db, off, tmp_path / "off" / f"{i}.mp4", bytes([i])) for i in range(3)]
    for f in (tmp_path / "off").iterdir():
        f.unlink()
    (tmp_path / "off").rmdir()
    (tmp_path / "on").mkdir()
    on = await _library(db, tmp_path / "on")
    here = await _video(db, on, tmp_path / "on" / "a.mp4")

    t = now()
    for i in range(4):  # one file a pass
        await check_once(db, at=t + timedelta(hours=i), limit=1)

    for vid in away:
        assert await _checks(db, vid) == [(False, "folder away")]
    assert await _checks(db, here) == [(True, None)]


@pytest.mark.anyio
async def test_a_good_file_is_due_after_a_week_a_damaged_one_the_next_day(
    db: Database, tmp_path: Path
) -> None:
    lib = await _library(db, tmp_path)
    good = await _video(db, lib, tmp_path / "good.mp4", b"good")
    bad = await _video(db, lib, tmp_path / "bad.mp4", b"abc")
    _write(tmp_path / "bad.mp4", b"abd")
    t = now()

    async def checked(at: datetime) -> int:
        report = await check_once(db, at=at)
        assert report is not None
        return report.checked

    assert await checked(t) == 2
    assert await checked(t + timedelta(hours=12)) == 0
    _write(tmp_path / "bad.mp4", b"abc")  # the good copy is back
    assert await checked(t + timedelta(days=1, minutes=1)) == 1
    assert await _checks(db, bad) == [(True, f"{DAMAGED}hash mismatch"), (True, None)]
    assert await checked(t + timedelta(days=7, minutes=1)) == 1
    # one row for a file that is good, however many times it was read
    assert await _checks(db, good) == [(True, None)]
    # a problem is kept for 90 days
    await checked(t + timedelta(days=92))
    assert await _checks(db, bad) == [(True, None)]


@pytest.mark.anyio
async def test_a_file_replaced_while_it_was_read_is_left_for_the_next_pass(
    db: Database, tmp_path: Path, monkeypatch: pytest.MonkeyPatch
) -> None:
    lib = await _library(db, tmp_path)
    f = tmp_path / "a.mp4"
    vid = await _video(db, lib, f, b"before")
    _write(f, b"after!")
    look = sweep._look  # noqa: SLF001
    loop = asyncio.get_running_loop()

    def swapped(*args: Any) -> Any:
        found = look(*args)  # what the old row says of the new file
        update = db.execute(
            "UPDATE videos SET content_hash = $1, mtime = $2 WHERE id = $3",
            hash_file(f).content_hash, to_ts(db, DATE), str(vid),
        )  # fmt: skip
        asyncio.run_coroutine_threadsafe(update, loop).result(10)
        return found

    monkeypatch.setattr(sweep, "_look", swapped)
    report = await check_once(db)
    assert report is not None and report.checked == 0
    assert await _checks(db, vid) == []


def test_two_reads_must_agree(tmp_path: Path, monkeypatch: pytest.MonkeyPatch) -> None:
    f = tmp_path / "a.mp4"
    _write(f, b"abc")
    good = hash_file(f).content_hash
    reads: list[int] = []

    def flaky(**kw: Any) -> Any:
        reads.append(1)
        return verify_video(**{**kw, "expected_hash": "0" * 64} if len(reads) == 1 else kw)

    monkeypatch.setattr(sweep, "verify_video", flaky)
    assert sweep._look(str(f), 3, good, DATE).error is None  # noqa: SLF001
    assert len(reads) == 2


@pytest.mark.anyio
async def test_a_read_that_never_answers_holds_up_no_other_file(
    db: Database, tmp_path: Path, monkeypatch: pytest.MonkeyPatch
) -> None:
    lib = await _library(db, tmp_path)
    hung = {f"{i}.mp4": await _video(db, lib, tmp_path / f"{i}.mp4", bytes([i])) for i in range(3)}
    good = await _video(db, lib, tmp_path / "good.mp4")
    release = threading.Event()
    look = sweep._look  # noqa: SLF001

    def hangs(path: str, *rest: Any) -> Any:
        if Path(path).name in hung:
            release.wait(20)
        return look(path, *rest)

    monkeypatch.setattr(sweep, "_look", hangs)
    monkeypatch.setattr(sweep, "READ_TIMEOUT_S", 0.05)
    monkeypatch.setattr(sweep, "MAX_STUCK", 4)
    t = now()
    try:
        # each pass ends at the first read that hangs, and its file goes behind the others
        for i in range(4):
            report = await check_once(db, at=t + timedelta(hours=i))
            assert report is not None
        assert await _checks(db, good) == [(True, None)]
        for vid in hung.values():
            assert await _checks(db, vid) == [(True, "no answer")]
        # three reads still hang: with a limit of three no more are started
        monkeypatch.setattr(sweep, "MAX_STUCK", 3)
        later = t + timedelta(days=2)
        report = await check_once(db, at=later)
        assert report is not None and (report.checked, report.stalled) == (0, True)
        assert len(sweep._stuck) == 3  # noqa: SLF001
    finally:
        release.set()
    for thread in list(sweep._stuck):  # noqa: SLF001
        await asyncio.to_thread(thread.join, 10)
    report = await check_once(db, at=later)
    assert report is not None and (report.checked, report.damaged) == (3, 0)


def test_a_share_is_the_same_in_any_case() -> None:
    assert sweep._under("//NAS/Media/a.mp4", "//nas/media/")  # noqa: SLF001
    assert not sweep._under("/media2/a.mp4", "/media")  # noqa: SLF001


@pytest.mark.anyio
async def test_the_loop_waits_before_its_first_pass_and_outlives_a_failed_one(
    monkeypatch: pytest.MonkeyPatch,
) -> None:
    calls = 0
    stop = asyncio.Event()

    async def fails(_db: Any) -> None:
        nonlocal calls
        calls += 1
        if calls == 2:
            stop.set()
        raise RuntimeError("no database")

    monkeypatch.setattr(sweep, "check_once", fails)
    await asyncio.wait_for(run_file_check(None, stop, first_sec=0.01, interval_sec=0.01), 5)
    assert calls == 2
    stop.set()
    await run_file_check(None, stop)  # stopped before the first pass
    assert calls == 2
