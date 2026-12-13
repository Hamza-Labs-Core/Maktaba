"""The storage check's fix button: mount definitions learnt from the live mount, the
platforms that can remount, the mount itself (never over files, never an unmount) and
the request one worker of the machine takes."""

from __future__ import annotations

import subprocess
import sys
import threading
import time
from datetime import UTC, datetime, timedelta
from pathlib import Path
from typing import Any

import pytest

from maktaba_pipeline.cluster import remount
from maktaba_pipeline.cluster.remount import MountDef
from maktaba_pipeline.engine.sql import dumps, is_pg, loads
from maktaba_pipeline.runtime import Database

NFSSTAT = """\
/Users/x/nas-nfs from 192.168.50.94:/volume1/Originals
  -- Original mount options:
     General mount flags: 0x0
     NFS parameters: nolocks
     File system locations:
       /volume1/Originals @ 192.168.50.94 (192.168.50.94)
  -- Current mount parameters:
     General mount flags: 0x4000018 nodev,nosuid multilabel
     NFS parameters: vers=3,tcp,port=2049,nomntudp,hard,nointr,noresvport,nolocks
/Volumes/Archive from nas.local:/volume2/Archive
  -- Original mount options:
     General mount flags: 0x1 rdonly
     NFS parameters: vers=4
"""

NFS = MountDef(local="/Users/x/nas-nfs/", host="192.168.50.94", export="/volume1/Originals",
               options="rw,nolocks")  # fmt: skip


@pytest.mark.unit
def test_macos_keeps_the_options_the_mount_was_made_with() -> None:
    got = remount.parse_nfsstat(NFSSTAT)
    assert got == [
        NFS,
        MountDef(local="/Volumes/Archive/", host="nas.local", export="/volume2/Archive",
                 options="ro,vers=4"),
    ]  # fmt: skip
    assert remount.mount_command(got[0]) == [
        "mount", "-t", "nfs", "-o", "rw,nolocks,nosuid,nodev", "192.168.50.94:/volume1/Originals",
        "/Users/x/nas-nfs",
    ]  # fmt: skip


@pytest.mark.unit
def test_linux_reads_proc_mounts() -> None:
    text = (
        "192.168.50.94:/volume1/Originals /mnt/nas\\040nfs nfs rw,relatime,vers=3 0 0\n"
        "//nas/Movies /mnt/movies cifs rw 0 0\n"
    )
    assert remount.parse_proc_nfs(text) == [
        MountDef(local="/mnt/nas nfs/", host="192.168.50.94", export="/volume1/Originals",
                 options="rw,relatime,vers=3"),
    ]  # fmt: skip


@pytest.mark.unit
def test_only_the_path_map_folders_mounted_now_are_learnt() -> None:
    def live() -> list[MountDef]:
        return [NFS, MountDef(local="/Volumes/Other/", host="h", export="/x")]

    mounted = {"/Users/x/nas-nfs"}
    got = remount.learn(["/Users/x/nas-nfs/", "/Volumes/Gone/"], live=live,
                        is_mount=lambda p: p in mounted)  # fmt: skip
    assert got == [NFS]

    # nothing mounted: the mount table is not even read
    def no_live() -> list[MountDef]:
        raise AssertionError("read the mount table with nothing mounted")

    assert remount.learn(["/Users/x/nas-nfs/"], live=no_live, is_mount=lambda _p: False) == []


@pytest.mark.unit
@pytest.mark.parametrize(
    ("change", "why"),
    [
        ({"host": "nas; rm -rf /"}, "host"),
        ({"host": "-oProxyCommand"}, "host"),
        ({"export": "volume1"}, "export"),
        ({"export": "/a b"}, "export"),
        ({"options": "rw nolocks"}, "options"),
        ({"options": "rw;reboot"}, "options"),
        ({"options": "rw,suid"}, "options"),
        ({"options": "rw,DEV"}, "options"),
        ({"export": "/v$(reboot)"}, "export"),
        ({"export": "/v'x"}, "export"),
        ({"local": "relative/"}, "local"),
        ({"local": "/a/../etc/"}, "local"),
        ({"protocol": "smb"}, "protocol"),
    ],
)
def test_a_definition_that_could_not_be_handed_to_mount_is_refused(
    change: dict[str, str], why: str
) -> None:
    d = MountDef(**{**NFS.as_json(), **change})
    assert remount.validate(d) == why
    assert remount.validate(NFS) is None


@pytest.mark.unit
def test_which_machines_remount_themselves() -> None:
    assert remount.support(NFS, platform="darwin") == (True, "ok")
    assert remount.support(NFS, platform="linux", euid=1000) == (False, "needs_root")
    assert remount.support(NFS, platform="linux", euid=0) == (True, "ok")
    assert remount.support(NFS, platform="win32") == (False, "unsupported_platform")
    smb = MountDef(local="/Volumes/O/", host="nas", export="/O", protocol="smb")
    assert remount.support(smb, platform="darwin") == (False, "smb")
    assert remount.support(None, platform="darwin") == (False, "no_definition")


@pytest.fixture(autouse=True)
def _no_real_mounts(monkeypatch: pytest.MonkeyPatch, tmp_path: Path) -> None:
    """This computer's own mount table, user and lock stay out of every test."""
    monkeypatch.setattr(remount, "_mount_table", lambda: "")
    monkeypatch.setattr(remount, "_euid", lambda: 501)
    monkeypatch.setattr(remount, "_in_container", lambda: False)
    monkeypatch.setattr(remount, "_lock_path", lambda: str(tmp_path.parent / "mount.lock"))


def _at(tmp_path: Path) -> MountDef:
    return MountDef(local=tmp_path.as_posix() + "/", host="192.168.50.94",
                    export="/volume1/Originals", options="rw,nolocks")  # fmt: skip


# a remount mounts on a POSIX folder (macOS, Linux); Windows never remounts
posix_only = pytest.mark.skipif(sys.platform == "win32", reason="mount runs on macOS and Linux")


def _no_run(*_: Any, **__: Any) -> subprocess.CompletedProcess[str]:
    raise AssertionError("mount was run")


@pytest.mark.unit
@posix_only
def test_the_remount_mounts_on_the_empty_mount_point(
    tmp_path: Path, monkeypatch: pytest.MonkeyPatch
) -> None:
    monkeypatch.setattr(remount, "_platform", lambda: "darwin")
    calls: list[list[str]] = []

    def run(cmd: list[str], **kw: Any) -> subprocess.CompletedProcess[str]:
        calls.append(cmd)
        assert kw["timeout"] == remount.MOUNT_TIMEOUT_SEC and not kw.get("shell")
        return subprocess.CompletedProcess(cmd, 0, "", "")

    d = _at(tmp_path)
    assert remount.perform(d, run=run) == (True, "mounted", "")
    assert calls == [remount.mount_command(d)]

    def refused(cmd: list[str], **_: Any) -> subprocess.CompletedProcess[str]:
        return subprocess.CompletedProcess(
            cmd, 32, "", "mount_nfs: can't mount: Permission denied\n"
        )

    assert remount.perform(d, run=refused) == (
        False, "mount_failed", "mount_nfs: can't mount: Permission denied",
    )  # fmt: skip


@pytest.mark.unit
@posix_only
def test_the_remount_never_hides_files_nor_mounts_twice(
    tmp_path: Path, monkeypatch: pytest.MonkeyPatch
) -> None:
    monkeypatch.setattr(remount, "_platform", lambda: "darwin")
    (tmp_path / "a.mp4").write_text("x")
    assert remount.perform(_at(tmp_path), run=_no_run) == (False, "not_empty", "a.mp4")
    monkeypatch.setattr("os.path.ismount", lambda _p: True)
    assert remount.perform(_at(tmp_path), run=_no_run) == (True, "already_mounted", "")


@pytest.mark.unit
@posix_only
def test_a_file_the_system_left_does_not_stop_the_remount(
    tmp_path: Path, monkeypatch: pytest.MonkeyPatch
) -> None:
    monkeypatch.setattr(remount, "_platform", lambda: "darwin")
    (tmp_path / ".DS_Store").write_text("x")  # Finder opened the empty mount point
    (tmp_path / ".maktaba-1a2b3c4d.tmp").write_text("x")  # the storage check's write probe

    def ok(cmd: list[str], **_kw: Any) -> subprocess.CompletedProcess[str]:
        return subprocess.CompletedProcess(cmd, 0, "", "")

    assert remount.perform(_at(tmp_path), run=ok) == (True, "mounted", "")
    (tmp_path / ".hidden").write_text("x")  # a person's own hidden file still does
    assert remount.perform(_at(tmp_path), run=_no_run) == (False, "not_empty", ".hidden")


@pytest.mark.unit
def test_a_platform_that_cannot_remount_runs_nothing(
    tmp_path: Path, monkeypatch: pytest.MonkeyPatch
) -> None:
    monkeypatch.setattr(remount, "_platform", lambda: "win32")
    # a POSIX folder, so the definition is valid on every runner and only the platform says no
    srv = _at(Path("/srv/nas"))
    assert remount.perform(srv, run=_no_run) == (False, "unsupported_platform", "")
    bad = MountDef(**{**_at(tmp_path).as_json(), "options": "a b"})
    assert remount.perform(bad, run=_no_run) == (False, "invalid_definition", "options")


# -- the settings ---------------------------------------------------------------------


async def _put(db: Database, key: str, value: Any) -> None:
    cast = "::jsonb" if is_pg(db) else ""
    await db.execute(
        f"INSERT INTO app_settings (key, value) VALUES ($1, $2{cast})"
        f" ON CONFLICT (key) DO UPDATE SET value = excluded.value",
        key,
        dumps(value),
    )


async def _get(db: Database, key: str) -> Any:
    row = await db.fetchrow("SELECT value FROM app_settings WHERE key = $1", key)
    return None if row is None else loads(row["value"])


@pytest.mark.asyncio
async def test_a_learnt_definition_is_kept_and_an_admins_stays(db: Database) -> None:
    assert await remount.save_learned(db, "home", [NFS]) is True
    assert await remount.save_learned(db, "home", [NFS]) is False  # unchanged: no write
    assert await remount.load_defs(db, "home") == [NFS]
    admin = MountDef(**{**NFS.as_json(), "options": "rw,nolocks,soft", "origin": "admin"})
    await _put(db, remount.mounts_key("home"), {"mounts": [admin.as_json()]})
    assert await remount.save_learned(db, "home", [NFS]) is False
    assert await remount.load_defs(db, "home") == [admin]
    # another machine's are its own
    assert await remount.load_defs(db, "6d1f0c2e-0000-4000-8000-000000000001") == []


@pytest.mark.asyncio
async def test_one_worker_takes_the_request_and_writes_the_outcome(db: Database) -> None:
    await remount.save_learned(db, "home", [NFS])
    req = remount.new_request("/Users/x/nas-nfs", "user:a1")
    await _put(db, remount.remount_key("home"), req)
    seen: list[MountDef] = []

    def perform(d: MountDef) -> tuple[bool, str, str]:
        seen.append(d)
        return True, "mounted", ""

    done = await remount.serve(db, "home", ["/Users/x/nas-nfs/"], perform_fn=perform)
    assert done is not None and done["state"] == "done" and done["code"] == "mounted"
    assert seen == [NFS]
    stored = await _get(db, remount.remount_key("home"))
    assert stored["state"] == "done" and stored["id"] == req["id"] and stored["finished_at"]
    # nothing pending any more: a second worker takes nothing
    assert await remount.serve(db, "home", ["/Users/x/nas-nfs/"], perform_fn=perform) is None
    assert len(seen) == 1


@pytest.mark.asyncio
async def test_a_request_taken_by_another_worker_is_not_taken_again(db: Database) -> None:
    await _put(db, remount.remount_key("home"), remount.new_request("/x", "user:a1"))
    assert await remount.claim(db, "home") is not None
    assert await remount.claim(db, "home") is None


@pytest.mark.asyncio
async def test_a_request_for_a_folder_with_no_definition_fails_and_says_so(db: Database) -> None:
    await _put(db, remount.remount_key("home"), remount.new_request("/Volumes/Gone", "user:a1"))

    def perform(d: MountDef) -> tuple[bool, str, str]:
        raise AssertionError("nothing to mount")

    done = await remount.serve(db, "home", ["/Volumes/Gone/"], perform_fn=perform)
    assert done is not None and (done["state"], done["code"]) == ("failed", "no_definition")


@pytest.mark.asyncio
async def test_only_a_folder_of_the_path_map_is_ever_mounted(db: Database) -> None:
    # a definition for /etc/ (say) is never mounted, whoever stored it
    etc = MountDef(**{**NFS.as_json(), "local": "/etc/"})
    await remount.save_learned(db, "home", [NFS, etc])
    await _put(db, remount.remount_key("home"), remount.new_request("/etc", "user:a1"))

    def perform(d: MountDef) -> tuple[bool, str, str]:
        raise AssertionError("not a path-map folder")

    done = await remount.serve(db, "home", ["/Users/x/nas-nfs/"], perform_fn=perform)
    assert done is not None and (done["state"], done["code"]) == ("failed", "not_in_path_map")


@pytest.mark.unit
def test_a_mount_always_brings_nosuid_and_nodev() -> None:
    d = MountDef(**{**NFS.as_json(), "options": "ro,NoSuid"})
    assert remount.mount_options(d) == "ro,NoSuid,nodev"
    assert remount.mount_options(MountDef(**{**NFS.as_json(), "options": ""})) == "nosuid,nodev"


# -- root's options, races and dead mounts ----------------------------------------------


@pytest.mark.unit
def test_a_worker_that_is_not_root_mounts_without_resvport() -> None:
    d = MountDef(**{**NFS.as_json(), "options": "rw,resvport,nolocks"})
    assert remount.mount_options(d, euid=501) == "rw,nolocks,nosuid,nodev"
    assert remount.mount_options(d, euid=0) == "rw,resvport,nolocks,nosuid,nodev"
    assert "resvport" not in " ".join(remount.mount_command(d))


@pytest.mark.asyncio
async def test_a_learnt_root_only_definition_never_replaces_one_that_works(db: Database) -> None:
    root = MountDef(**{**NFS.as_json(), "options": "rw,resvport,nolocks"})
    await remount.save_learned(db, "home", [NFS])
    assert await remount.save_learned(db, "home", [root]) is False
    assert await remount.load_defs(db, "home") == [NFS]
    # another NAS is another share: kept as it is mounted
    other = MountDef(**{**root.as_json(), "host": "192.168.1.11"})
    assert await remount.save_learned(db, "home", [other]) is True
    # and a stored root-only one is repaired by the first mount made without it
    repaired = MountDef(**{**other.as_json(), "options": "rw,nolocks"})
    assert await remount.save_learned(db, "home", [repaired]) is True
    assert await remount.load_defs(db, "home") == [repaired]


@pytest.mark.asyncio
async def test_learning_never_undoes_what_an_admin_wrote_meanwhile(db: Database) -> None:
    await remount.save_learned(db, "home", [NFS])
    key = remount.mounts_key("home")
    raw, _ = await remount._read(db, key)
    admin = MountDef(**{**NFS.as_json(), "origin": "admin"})
    await _put(db, key, {"mounts": [admin.as_json()]})
    assert await remount._swap(db, key, raw, {"mounts": []}) is False
    assert await remount.load_defs(db, "home") == [admin]


@pytest.mark.unit
@posix_only
def test_the_mount_table_alone_is_enough_to_never_mount_twice(
    tmp_path: Path, monkeypatch: pytest.MonkeyPatch
) -> None:
    monkeypatch.setattr(remount, "_platform", lambda: "darwin")
    line = f"192.168.1.10:/volume1/Originals on {tmp_path.as_posix()} (nfs, nodev, nosuid)\n"
    monkeypatch.setattr(remount, "_mount_table", lambda: line)
    assert remount.perform(_at(tmp_path), run=_no_run) == (True, "already_mounted", "")


@pytest.mark.unit
def test_the_mount_table_of_linux(monkeypatch: pytest.MonkeyPatch) -> None:
    monkeypatch.setattr(remount, "_platform", lambda: "linux")
    table = "nas:/v /mnt/nas\\040nfs nfs rw 0 0\n"
    assert remount._in_table("/mnt/nas nfs", table)
    assert not remount._in_table("/mnt/nas", table)


@pytest.mark.unit
@posix_only
def test_a_mount_that_hangs_is_never_waited_for_nor_mounted_over(
    tmp_path: Path, monkeypatch: pytest.MonkeyPatch
) -> None:
    monkeypatch.setattr(remount, "_platform", lambda: "darwin")
    monkeypatch.setattr(remount, "PROBE_TIMEOUT_SEC", 0.02)
    release = threading.Event()
    looks: list[str] = []

    def hang(path: str) -> tuple[str, str]:
        looks.append(path)
        release.wait(10)
        return "empty", ""

    monkeypatch.setattr(remount, "_look", hang)
    try:
        for _ in range(3):
            got = remount.perform(_at(tmp_path), run=_no_run)
            assert got == (False, "not_answering", "")
        assert len(looks) == 1  # one thread waits on the dead mount, not one per try
    finally:
        release.set()


@pytest.mark.unit
@posix_only
def test_two_mounts_never_run_at_once(tmp_path: Path, monkeypatch: pytest.MonkeyPatch) -> None:
    monkeypatch.setattr(remount, "_platform", lambda: "darwin")
    seen: list[tuple[bool, str, str]] = []

    def run(cmd: list[str], **kw: Any) -> subprocess.CompletedProcess[str]:
        assert len(kw["pass_fds"]) == 1  # mount holds the lock itself
        seen.append(remount.perform(_at(tmp_path), run=_no_run))
        return subprocess.CompletedProcess(cmd, 0, "", "")

    assert remount.perform(_at(tmp_path), run=run) == (True, "mounted", "")
    assert seen == [(False, "busy", "")]


@pytest.mark.integration
@posix_only
def test_a_mount_that_takes_too_long_is_stopped_with_what_it_started(tmp_path: Path) -> None:
    late = tmp_path / "late"
    with pytest.raises(subprocess.TimeoutExpired):
        remount._run_mount(["sh", "-c", f"(sleep 1; touch '{late}') & wait"], timeout=0.2)
    time.sleep(1.3)
    assert not late.exists()
    got = remount._run_mount(["sh", "-c", "echo no >&2; exit 3"], timeout=10)
    assert (got.returncode, got.stderr) == (3, "no\n")


# -- network folders --------------------------------------------------------------------


@pytest.mark.unit
def test_where_network_folders_go(monkeypatch: pytest.MonkeyPatch) -> None:
    monkeypatch.setattr(remount, "_platform", lambda: "linux")
    assert remount.network_root() == "/mnt/maktaba/"
    assert remount.facility() == {
        "supported": False, "code": "needs_root", "root": "/mnt/maktaba/",
    }  # fmt: skip
    monkeypatch.setattr(remount, "_in_container", lambda: True)
    assert remount.facility() == {"supported": False, "code": "container", "root": None}
    monkeypatch.setattr(remount, "_platform", lambda: "win32")
    assert remount.network_root() is None


@pytest.mark.unit
def test_only_an_admins_folder_right_under_the_root_is_a_network_folder() -> None:
    root = "/Users/x/maktaba-network/"
    ok = MountDef(local=root + "Media/", host="h", export="/v", origin="admin")
    assert remount.may_mount_on(ok, [], root)
    assert not remount.may_mount_on(MountDef(**{**ok.as_json(), "origin": "learned"}), [], root)
    assert not remount.may_mount_on(ok, [], None)
    for local in (root, root + "a/b/", root + "../", root + ".ssh/", "/Users/x/", "/etc/"):
        assert not remount.may_mount_on(MountDef(**{**ok.as_json(), "local": local}), [], root)


@pytest.mark.asyncio
async def test_an_admins_network_folder_is_mounted_on_request(
    db: Database, monkeypatch: pytest.MonkeyPatch
) -> None:
    monkeypatch.setattr(remount, "network_root", lambda: "/Users/x/maktaba-network/")
    d = MountDef(local="/Users/x/maktaba-network/Media/", host="192.168.1.10",
                 export="/volume1/Media", options="rw", origin="admin")  # fmt: skip
    await _put(db, remount.mounts_key("home"), {"mounts": [d.as_json()]})
    await _put(db, remount.remount_key("home"), remount.new_request(d.local, "user:a1"))
    seen: list[MountDef] = []

    def perform(x: MountDef) -> tuple[bool, str, str]:
        seen.append(x)
        return True, "mounted", ""

    done = await remount.serve(db, "home", ["/Users/x/nas-nfs/"], perform_fn=perform)
    assert done is not None and done["state"] == "done" and seen == [d]


# -- the automatic reconnect --------------------------------------------------------------

FOLDERS = ["/Users/x/nas-nfs/"]


class _Fake:
    def __init__(self, state: str = "empty", ok: bool = True) -> None:
        self.state, self.ok = state, ok
        self.mounts: list[MountDef] = []

    def probe(self, _path: str) -> tuple[str, str]:
        return self.state, ""

    def perform(self, d: MountDef) -> tuple[bool, str, str]:
        self.mounts.append(d)
        if self.ok:
            self.state = "mounted"
            return True, "mounted", ""
        return False, "mount_failed", "refused"

    async def auto(self, db: Database, now: datetime) -> list[dict[str, Any]]:
        return await remount.auto(
            db, "home", FOLDERS, perform_fn=self.perform, probe_fn=self.probe, now=now
        )


NOW = datetime(2026, 12, 13, 10, tzinfo=UTC)


@pytest.fixture
def mac(monkeypatch: pytest.MonkeyPatch) -> None:
    monkeypatch.setattr(remount, "_platform", lambda: "darwin")


@pytest.mark.asyncio
async def test_a_dropped_share_comes_back_by_itself(db: Database, mac: None) -> None:
    await remount.save_learned(db, "home", [NFS])
    f = _Fake()
    [got] = await f.auto(db, NOW)
    assert (got["state"], got["code"], got["requested_by"]) == ("done", "mounted", "auto")
    assert (await _get(db, remount.remount_key("home")))["state"] == "done"
    assert await f.auto(db, NOW) == [] and f.mounts == [NFS]


@pytest.mark.asyncio
async def test_a_share_that_stays_away_is_tried_less_and_less(db: Database, mac: None) -> None:
    await remount.save_learned(db, "home", [NFS])
    f = _Fake(ok=False)
    assert len(await f.auto(db, NOW)) == 1
    assert await f.auto(db, NOW + timedelta(seconds=59)) == []
    assert len(await f.auto(db, NOW + timedelta(seconds=61))) == 1
    assert await f.auto(db, NOW + timedelta(seconds=61 + 119)) == []
    assert [remount.backoff_sec(n) for n in (1, 2, 5, 6, 400)] == [60, 120, 960, 1800, 1800]
    # mounted meanwhile by hand: the next drop is tried at once
    f.state = "mounted"
    assert await f.auto(db, NOW + timedelta(seconds=70)) == []
    f.state, f.ok = "empty", True
    assert len(await f.auto(db, NOW + timedelta(seconds=71))) == 1


@pytest.mark.asyncio
@pytest.mark.parametrize("state", ["mounted", "files", "not_answering", "error"])
async def test_only_a_missing_mount_is_tried(db: Database, mac: None, state: str) -> None:
    await remount.save_learned(db, "home", [NFS])
    f = _Fake(state)
    assert await f.auto(db, NOW) == [] and f.mounts == []


@pytest.mark.asyncio
async def test_an_admin_turns_the_automatic_reconnect_off(db: Database, mac: None) -> None:
    await remount.save_learned(db, "home", [NFS])
    await _put(db, remount.AUTO_KEY, {"on": False})
    f = _Fake()
    assert await f.auto(db, NOW) == [] and f.mounts == []


@pytest.mark.asyncio
async def test_it_never_runs_beside_an_admins_remount(db: Database, mac: None) -> None:
    await remount.save_learned(db, "home", [NFS])
    req = remount.new_request(NFS.local, "user:a1")
    await _put(db, remount.remount_key("home"), req)
    f = _Fake()
    at = datetime.now(UTC)
    assert await f.auto(db, at) == [] and f.mounts == []
    assert (await _get(db, remount.remount_key("home")))["id"] == req["id"]
    assert len(await f.auto(db, at + timedelta(minutes=6))) == 1  # one no machine ever took


@pytest.mark.asyncio
async def test_it_leaves_other_folders_and_other_machines_alone(
    db: Database, monkeypatch: pytest.MonkeyPatch
) -> None:
    etc = MountDef(**{**NFS.as_json(), "local": "/etc/", "origin": "admin"})
    await _put(db, remount.mounts_key("home"), {"mounts": [etc.as_json()]})
    f = _Fake()
    monkeypatch.setattr(remount, "_platform", lambda: "darwin")
    assert await f.auto(db, NOW) == []
    await _put(db, remount.mounts_key("home"), {"mounts": [NFS.as_json()]})
    monkeypatch.setattr(remount, "_platform", lambda: "linux")
    assert await f.auto(db, NOW) == [] and f.mounts == []
