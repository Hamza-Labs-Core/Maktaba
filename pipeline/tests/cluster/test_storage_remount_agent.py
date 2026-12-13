"""The home's worker agent: its storage check names why the libraries are unreadable and
whether this machine can remount, the failure policy parks on it, and an admin's Remount
is carried out at the next refresh, followed by a check at once."""

from __future__ import annotations

import asyncio
import sys
import uuid
from pathlib import Path
from typing import Any

import pytest

from maktaba_pipeline.cluster import remount
from maktaba_pipeline.cluster.node import WorkerAgent
from maktaba_pipeline.cluster.remount import MountDef
from maktaba_pipeline.cluster.stages import StageSelector
from maktaba_pipeline.engine import failure_policy
from maktaba_pipeline.engine.paths import PathMap, active_path_map, set_active_path_map
from maktaba_pipeline.engine.sql import dumps, is_pg, loads
from maktaba_pipeline.runtime import Database
from tests.engine.factory import make_library, make_video


async def _home_storage(db: Database) -> dict[str, Any]:
    row = await db.fetchrow("SELECT storage FROM instance_identity WHERE id = 1")
    return dict(loads(row["storage"]))


@pytest.mark.asyncio
async def test_a_dropped_mount_is_named_parked_on_and_remounted(
    db: Database, tmp_path: Path, monkeypatch: pytest.MonkeyPatch
) -> None:
    monkeypatch.setattr(remount, "_platform", lambda: "darwin")
    mnt = tmp_path / "nas-nfs"
    mnt.mkdir()
    local = mnt.as_posix() + "/"
    await db.execute(
        "INSERT INTO instance_identity (id, instance_id, name) VALUES (1, $1, 'home')"
        " ON CONFLICT (id) DO NOTHING",
        str(uuid.uuid4()),
    )
    lib = await make_library(db)
    v = await make_video(db, lib, path="/Volumes/Originals/Movies/a.mp4")
    nfs = MountDef(local=local, host="192.168.50.94", export="/volume1/Originals",
                   options="rw,nolocks")  # fmt: skip
    # the admin turned the automatic reconnect off: Remount is what brings it back
    cast = "::jsonb" if is_pg(db) else ""
    await db.execute(
        f"INSERT INTO app_settings (key, value) VALUES ($1, $2{cast})",
        remount.AUTO_KEY,
        dumps({"on": False}),
    )
    # learnt while it was mounted
    await remount.save_learned(db, "home", [nfs])
    agent = WorkerAgent(
        db=db,
        worker_id="w1",
        selector=StageSelector(
            graph=[], requested=None, excluded=frozenset(), handlers=frozenset()
        ),
        graph=[],
        shutdown=asyncio.Event(),
        explicit_path_map=True,
        explicit=PathMap.parse(f"/Volumes/Originals/={local}"),
        mounts=[],
    )
    prev = active_path_map()
    try:
        await agent.start_home()
        rep = await _home_storage(db)
        assert rep["read"] == "error" and rep["unreadable"] == [str(lib)]
        [row] = rep["diagnosis"]
        assert (row["prefix"], row["local"], row["cause"]) == (
            "/Volumes/Originals/", local, "empty_mount_point",
        )  # fmt: skip
        assert row["mount"] == nfs.as_json()
        assert row["remount"] == {"supported": True, "code": "ok"}
        # the failure policy parks this library's missing files on the home's storage
        assert await failure_policy.storage_down(db, v) == "home"

        # the admin presses Remount (the API writes the request)
        req = remount.new_request(local, "user:a1")
        await db.execute(
            f"INSERT INTO app_settings (key, value) VALUES ($1, $2{cast})",
            remount.remount_key("home"),
            dumps(req),
        )
        mounted: list[MountDef] = []

        def perform(d: MountDef) -> tuple[bool, str, str]:
            mounted.append(d)
            (mnt / "Movies").mkdir()
            (mnt / "Movies" / "a.mp4").write_bytes(b"x" * 1000)
            return True, "mounted", ""

        monkeypatch.setattr(remount, "perform", perform)
        await agent.refresh()
        assert mounted == [nfs]
        row2 = await db.fetchrow(
            "SELECT value FROM app_settings WHERE key = $1", remount.remount_key("home")
        )
        assert loads(row2["value"])["state"] == "done"
        # checked again at once: readable, nothing parks any more
        rep = await _home_storage(db)
        assert rep["read"] == "ok" and "diagnosis" not in rep
        assert await failure_policy.storage_down(db, v) is None
    finally:
        set_active_path_map(prev)


@pytest.mark.asyncio
@pytest.mark.skipif(sys.platform == "win32", reason="a mount point is a POSIX path")
async def test_a_share_that_is_not_mounted_at_the_start_comes_back_before_the_check(
    db: Database, tmp_path: Path, monkeypatch: pytest.MonkeyPatch
) -> None:
    """A network folder's library: no path map, its share's folder not there yet."""
    monkeypatch.setattr(remount, "_platform", lambda: "darwin")
    root = tmp_path.as_posix() + "/"
    monkeypatch.setattr(remount, "network_root", lambda: root)
    local = root + "Media/"
    await db.execute(
        "INSERT INTO instance_identity (id, instance_id, name) VALUES (1, $1, 'home')"
        " ON CONFLICT (id) DO NOTHING",
        str(uuid.uuid4()),
    )
    lib = await make_library(db)
    await make_video(db, lib, path=local + "Movies/a.mp4")
    nfs = MountDef(local=local, host="192.168.1.10", export="/volume1/Media", origin="admin")
    cast = "::jsonb" if is_pg(db) else ""
    await db.execute(
        f"INSERT INTO app_settings (key, value) VALUES ($1, $2{cast})",
        remount.mounts_key("home"),
        dumps({"mounts": [nfs.as_json()]}),
    )
    up = False

    def perform(d: MountDef) -> tuple[bool, str, str]:
        if not up:
            return False, "mount_failed", "no route"
        (tmp_path / "Media" / "Movies").mkdir(parents=True)
        (tmp_path / "Media" / "Movies" / "a.mp4").write_bytes(b"x" * 1000)
        return True, "mounted", ""

    monkeypatch.setattr(remount, "perform", perform)

    def agent() -> WorkerAgent:
        return WorkerAgent(
            db=db,
            worker_id="w1",
            selector=StageSelector(
                graph=[], requested=None, excluded=frozenset(), handlers=frozenset()
            ),
            graph=[],
            shutdown=asyncio.Event(),
            explicit_path_map=True,
            explicit=PathMap(),
            mounts=[],
        )

    prev = active_path_map()
    try:
        await agent().start_home()
        rep = await _home_storage(db)
        assert rep["read"] == "error" and rep["mounting"]["root"] == root
        [row] = rep["diagnosis"]
        # the folder to mount, not the one the file is in
        assert (row["local"], row["cause"], row["mount"]) == (local, "mount_missing", nfs.as_json())

        up = True
        await db.execute("DELETE FROM app_settings WHERE key = $1", remount.BACKOFF_PREFIX + "home")
        await agent().start_home()
        assert (await _home_storage(db))["read"] == "ok"
    finally:
        set_active_path_map(prev)
