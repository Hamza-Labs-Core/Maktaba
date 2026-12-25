"""A file still being copied when a scan finds it waits for the next scan."""

from __future__ import annotations

import asyncio
import os
import time
from collections.abc import Callable
from pathlib import Path

import pytest

from maktaba_pipeline.scanner import service
from maktaba_pipeline.scanner.service import Scanner, ScanOptions

from .test_scanner import FakeScanStore, _LoggerSink, _make_lib, _touch


def _world(tmp_path: Path) -> tuple[FakeScanStore, service.LibraryRecord]:
    store = FakeScanStore()
    lib = _make_lib(tmp_path)
    store.libraries[lib.id] = lib
    return store, lib


def _during_the_wait(monkeypatch: pytest.MonkeyPatch, act: Callable[[], object]) -> list[float]:
    waits: list[float] = []

    async def sleep(seconds: float) -> None:
        waits.append(seconds)
        act()

    monkeypatch.setattr(asyncio, "sleep", sleep)
    return waits


@pytest.mark.asyncio
async def test_a_growing_file_waits_for_the_next_scan(
    tmp_path: Path, monkeypatch: pytest.MonkeyPatch
) -> None:
    growing = _touch(tmp_path, "growing.mp4", content=b"half")
    _touch(tmp_path, "whole.mp4", content=b"all of it")
    store, lib = _world(tmp_path)
    waits = _during_the_wait(monkeypatch, lambda: growing.write_bytes(b"half and the rest"))
    scanner = Scanner(store, log=_LoggerSink())

    res = await scanner.run(lib.id)
    assert (res.files_walked, res.files_inserted, res.files_settling) == (2, 1, 1)
    assert len(waits) == 1, "one wait for all of them"

    _during_the_wait(monkeypatch, lambda: None)
    res = await scanner.run(lib.id)
    assert (res.files_inserted, res.files_unchanged, res.files_settling) == (1, 1, 0)
    assert {v.size_bytes for v in store.videos.values()} == {9, 17}


@pytest.mark.asyncio
async def test_a_file_renamed_at_the_copys_end_is_not_an_error(
    tmp_path: Path, monkeypatch: pytest.MonkeyPatch
) -> None:
    f = _touch(tmp_path, "a.mp4", content=b"x")
    store, lib = _world(tmp_path)
    _during_the_wait(monkeypatch, lambda: f.rename(tmp_path / "b.mp4"))
    res = await Scanner(store, log=_LoggerSink()).run(lib.id)
    assert (res.files_inserted, res.files_settling, res.errors) == (0, 1, [])


@pytest.mark.asyncio
async def test_old_and_known_files_and_a_dry_run_do_not_wait(
    tmp_path: Path, monkeypatch: pytest.MonkeyPatch
) -> None:
    old = _touch(tmp_path, "old.mp4", content=b"old")
    at = time.time() - 2 * service.YOUNG_S
    os.utime(old, (at, at))
    store, lib = _world(tmp_path)
    waits = _during_the_wait(monkeypatch, lambda: None)
    scanner = Scanner(store, log=_LoggerSink())
    assert (await scanner.run(lib.id)).files_inserted == 1
    assert waits == []
    _touch(tmp_path, "new.mp4", content=b"new")
    await scanner.run(lib.id, ScanOptions(dry_run=True))
    assert waits == []
    _touch(tmp_path, "newer.mp4", content=b"newer")
    await scanner.run(lib.id)
    assert (await scanner.run(lib.id)).files_unchanged == 3
    assert len(waits) == 1, "a file it already has is not waited for"
