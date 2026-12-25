"""Mount definitions and the admin's Remount (the storage check's fix button).

A machine reads its libraries through its path map (``/Volumes/Originals/ ->
~/nas-nfs/``). When the share behind a path-map folder is an NFS mount, the storage check
learns how it is mounted while it is (:func:`learn`: macOS's ``nfsstat -m`` keeps the
options the mount was made with, Linux's ``/proc/mounts`` its current ones) and keeps it
in the setting ``storage.mounts.<machine>`` (``home`` or the node's id). An admin may
write one there too (``origin: admin``), which learning never replaces.

When the mount drops, System health shows the machine's problem with a Remount button
(the API, admins only), which writes ``storage.remount.<machine>``. The machine's
worker that checks the storage takes it within 30 s (:func:`claim`: one worker of the
machine wins), mounts with the stored definition (:func:`perform`) and writes the
outcome. Nothing here ever unmounts, and nothing mounts over a folder that has files or
over another mount: the folder is looked at under a lock of this computer, which the
``mount`` program holds too, so two mounts never race.

The same worker also mounts a dropped share by itself (:func:`auto`), at its start and
later with a growing wait, unless an admin turned that off (``storage.auto_remount``).

Besides the path map's folders, a *network folder* is mounted: one an admin added in the
folder picker, always ``<network root>/<name>/`` (:func:`network_root`) and only with an
``origin: admin`` definition. No other folder is ever mounted.

Remounting runs as the worker's own user: on macOS a user mounts NFS on a folder it owns
(the way such a mount is made by hand), elsewhere a mount needs root, so the problem
says what to run instead (:func:`support`). An SMB share needs its password, which is
never stored: it is remounted from the machine itself.

``resvport`` (a source port below 1024) needs root. A worker that is not root leaves it
out, and a definition learned with it never replaces one that mounts without it.
"""

from __future__ import annotations

import asyncio
import contextlib
import os
import re
import signal
import subprocess
import sys
import tempfile
import threading
import uuid
from collections.abc import Callable, Iterable, Iterator, Mapping, Sequence
from dataclasses import dataclass
from datetime import UTC, datetime, timedelta
from typing import Any

from ..engine.sql import dumps, is_pg, loads
from ..log import get_logger

__all__ = [
    "HOME",
    "MountDef",
    "auto",
    "auto_enabled",
    "claim",
    "facility",
    "finish",
    "learn",
    "load_defs",
    "mount_command",
    "mounts_key",
    "network_root",
    "parse_nfsstat",
    "parse_proc_nfs",
    "perform",
    "probe",
    "remount_key",
    "save_learned",
    "support",
    "validate",
]

_log = get_logger()

#: the machine name of the home in the settings' keys
HOME = "home"
MOUNTS_PREFIX = "storage.mounts."
REMOUNT_PREFIX = "storage.remount."
#: how long a mount may take before it counts as failed
MOUNT_TIMEOUT_SEC = 60.0
#: how long ``nfsstat -m`` may take (a hung mount can hold it)
LEARN_TIMEOUT_SEC = 10.0
#: how long looking at a mount point may take before it counts as not answering
PROBE_TIMEOUT_SEC = 5.0
#: {"on": false} turns the automatic reconnect off on every machine; absent: on
AUTO_KEY = "storage.auto_remount"
BACKOFF_PREFIX = "storage.remount_backoff."
#: the wait after the first failed automatic reconnect, doubled each time up to the cap
BACKOFF_FIRST_SEC = 60.0
BACKOFF_MAX_SEC = 1800.0
#: a request older than this no longer holds the machine (the API's RemountStale)
REQUEST_STALE = timedelta(minutes=5)

_HOST_RE = re.compile(r"^[A-Za-z0-9][A-Za-z0-9.\-]*$|^\[[0-9A-Fa-f:.]+\]$")
_EXPORT_RE = re.compile(r"^/[A-Za-z0-9._/\-]*$")
_OPTIONS_RE = re.compile(r"^[A-Za-z0-9=,._\-]*$")
# a share never brings set-user-id programs or device files onto the machine: these
# are refused in a definition and nosuid,nodev are always added to the mount
_REFUSED_OPTIONS = frozenset({"suid", "dev"})
_FORCED_OPTIONS = ("nosuid", "nodev")
#: options only root may mount with
_ROOT_OPTIONS = frozenset({"resvport"})
#: a network folder's name, the one segment under :func:`network_root`
_NAME_RE = re.compile(r"^[A-Za-z0-9][A-Za-z0-9._\-]{0,63}$")


@dataclass(frozen=True, slots=True)
class MountDef:
    """How one folder is mounted: ``mount -t nfs -o <options> <host>:<export> <local>``."""

    local: str  #: the mount point, forward slashes, trailing ``/``
    host: str
    export: str
    options: str = ""
    protocol: str = "nfs"
    #: ``learned`` from the live mount, or ``admin`` (written on the System health page)
    origin: str = "learned"

    @property
    def source(self) -> str:
        return f"{self.host}:{self.export}"

    def as_json(self) -> dict[str, str]:
        return {
            "local": self.local,
            "protocol": self.protocol,
            "host": self.host,
            "export": self.export,
            "options": self.options,
            "origin": self.origin,
        }

    @classmethod
    def from_json(cls, d: Mapping[str, Any]) -> MountDef | None:
        try:
            return cls(
                local=_dir(str(d["local"])),
                host=str(d["host"]),
                export=str(d["export"]),
                options=str(d.get("options") or ""),
                protocol=str(d.get("protocol") or "nfs"),
                origin=str(d.get("origin") or "learned"),
            )
        except (KeyError, TypeError):
            return None


def _dir(p: str) -> str:
    p = p.replace("\\", "/")
    return p if p.endswith("/") else p + "/"


def mounts_key(machine: str) -> str:
    return MOUNTS_PREFIX + machine


def remount_key(machine: str) -> str:
    return REMOUNT_PREFIX + machine


def validate(d: MountDef) -> str | None:
    """None when the definition can be handed to ``mount``; else what is wrong. The API
    checks the same before it stores one; this check is the last word."""
    if d.protocol != "nfs":
        return "protocol"
    if not _HOST_RE.match(d.host):
        return "host"
    if not _EXPORT_RE.match(d.export):
        return "export"
    if not _OPTIONS_RE.match(d.options) or any(
        o.strip().lower() in _REFUSED_OPTIONS for o in d.options.split(",")
    ):
        return "options"
    if not d.local.startswith("/") or "\x00" in d.local or "/../" in d.local:
        return "local"
    return None


def _platform() -> str:
    """This machine's OS (a test stands in for another)."""
    return sys.platform


def _euid() -> int:
    """The worker's user id (-1 where there is none; a test stands in for another)."""
    return os.geteuid() if hasattr(os, "geteuid") else -1


def _in_container() -> bool:
    return bool(os.environ.get("MAKTABA_CONTAINER", "").strip()) or any(
        os.path.exists(p) for p in ("/.dockerenv", "/run/.containerenv")
    )


def _may_mount() -> bool:
    """Linux: this process holds CAP_SYS_ADMIN (root in a plain container does not)."""
    try:
        with open("/proc/self/status", encoding="ascii", errors="replace") as fh:
            for line in fh:
                if line.startswith("CapEff:"):
                    return bool(int(line.split()[1], 16) >> 21 & 1)
    except (OSError, ValueError, IndexError):
        pass
    return True


def support(
    d: MountDef | None, *, platform: str | None = None, euid: int | None = None
) -> tuple[bool, str]:
    """Can this machine remount ``d`` itself? ``(True, "ok")`` or ``(False, why)``:
    ``no_definition``, ``smb`` (its password is not stored), ``needs_root`` (Linux, the
    worker is not root), ``container`` (it runs in a container that may not mount),
    ``unsupported_platform`` (Windows)."""
    if d is None:
        return False, "no_definition"
    if d.protocol != "nfs":
        return False, "smb"
    return _machine_support(platform or _platform(), _euid() if euid is None else euid)


def _machine_support(plat: str, euid: int) -> tuple[bool, str]:
    if plat == "darwin":
        return True, "ok"
    if plat.startswith("linux"):
        if _in_container() and (euid != 0 or not _may_mount()):
            return False, "container"
        return (True, "ok") if euid == 0 else (False, "needs_root")
    return False, "unsupported_platform"


def network_root() -> str | None:
    """Where the network folders an admin adds are mounted, one folder each. Never inside
    Maktaba's data folder: that one is moved, backed up and deleted as a whole. None where
    a folder cannot be added (Windows, a container)."""
    plat = _platform()
    if plat == "darwin":
        home = os.path.expanduser("~")
        return _dir(os.path.join(home, "maktaba-network")) if home.startswith("/") else None
    if plat.startswith("linux") and not _in_container():
        return "/mnt/maktaba/"
    return None


def facility() -> dict[str, Any]:
    """What this machine can mount, for its storage report (the folder picker reads it)."""
    ok, code = _machine_support(_platform(), _euid())
    return {"supported": ok, "code": code, "root": network_root()}


def is_network_folder(local: str, root: str | None) -> bool:
    """``local`` is one named folder directly under ``root``."""
    if not root or not local.startswith(root):
        return False
    return _NAME_RE.match(local[len(root) :].rstrip("/")) is not None


def may_mount_on(d: MountDef, folders: Iterable[str], root: str | None) -> bool:
    """Only a folder of the machine's path map, or an admin's network folder."""
    if d.local.lower() in {_dir(f).lower() for f in folders}:
        return True
    return d.origin == "admin" and is_network_folder(d.local, root)


def root_only(options: str) -> bool:
    return any(o.strip().lower() in _ROOT_OPTIONS for o in options.split(","))


def mount_options(d: MountDef, *, euid: int | None = None) -> str:
    """The definition's options with nosuid,nodev always added, and without the ones only
    root may use when the worker is not root."""
    uid = _euid() if euid is None else euid
    opts = [o.strip() for o in d.options.split(",") if o.strip()]
    if uid != 0:
        opts = [o for o in opts if o.lower() not in _ROOT_OPTIONS]
    have = {o.lower() for o in opts}
    return ",".join([*opts, *(o for o in _FORCED_OPTIONS if o not in have)])


def mount_command(d: MountDef, *, euid: int | None = None) -> list[str]:
    opts = mount_options(d, euid=euid)
    return ["mount", "-t", "nfs", "-o", opts, d.source, d.local.rstrip("/") or "/"]


# -- looking at a mount point, never held by a dead one --------------------------------

_probing: set[str] = set()
_probing_lock = threading.Lock()


def _bounded[T](key: str, fn: Callable[[], T], timeout: float) -> T | None:
    """``fn()`` in a daemon thread; None when it did not answer in time, or when the
    last look at ``key`` still hangs (a dead mount holds one thread, never more)."""
    with _probing_lock:
        if key in _probing:
            return None
        _probing.add(key)
    box: list[T] = []

    def look() -> None:
        try:
            box.append(fn())
        finally:
            with _probing_lock:
                _probing.discard(key)

    t = threading.Thread(target=look, name="mount-probe", daemon=True)
    t.start()
    t.join(timeout)
    return box[0] if box else None


def _mount_table() -> str:
    """The mount table as text. Reading it never touches a mount, so a dead one cannot
    hold it."""
    if _platform().startswith("linux"):
        try:
            with open("/proc/mounts", encoding="utf-8", errors="replace") as fh:
                return fh.read()
        except OSError:
            return ""
    try:
        res = subprocess.run(
            ["mount"], capture_output=True, text=True, timeout=LEARN_TIMEOUT_SEC, check=False
        )
    except (OSError, subprocess.SubprocessError):
        return ""
    return res.stdout or ""


def _unescape(p: str) -> str:
    return re.sub(r"\\([0-7]{3})", lambda m: chr(int(m.group(1), 8)), p)


def _in_table(path: str, table: str) -> bool:
    if _platform().startswith("linux"):
        rows = (line.split() for line in table.splitlines())
        return any(len(r) > 1 and _unescape(r[1]) == path for r in rows)
    want = f" on {path} (".lower()
    return any(want in line.lower() for line in table.splitlines())


def _left_over(name: str) -> bool:
    """A file that does not make an empty mount point a folder with files: Finder's, and
    the storage check's own write probe (the API's ``leftOver``)."""
    return name == ".DS_Store" or (name.startswith(".maktaba-") and name.endswith(".tmp"))


def _look(path: str) -> tuple[str, str]:
    if os.path.ismount(path):
        return "mounted", ""
    try:
        with os.scandir(path) as it:
            first = next((e for e in it if not _left_over(e.name)), None)
    except FileNotFoundError:
        return "missing", ""
    except (PermissionError, NotADirectoryError) as exc:
        return "error", str(exc.strerror or exc)
    except OSError as exc:
        return "dead", str(exc.strerror or exc)
    return ("empty", "") if first is None else ("files", first.name)


def probe(path: str) -> tuple[str, str]:
    """What is at a mount point: ``mounted``, ``missing``, ``empty``, ``files`` (with the
    first one's name), ``not_answering`` (a mount that is there and dead, or a look that
    did not come back) or ``error`` with the reason."""
    listed = _in_table(path, _mount_table())
    got = _bounded(path, lambda: _look(path), PROBE_TIMEOUT_SEC)
    if got is None:
        return "not_answering", ""
    if listed:
        return ("not_answering", got[1]) if got[0] == "dead" else ("mounted", "")
    return ("error", got[1]) if got[0] == "dead" else got


# -- the mount ------------------------------------------------------------------------

Run = Callable[..., "subprocess.CompletedProcess[str]"]
PerformFn = Callable[[MountDef], tuple[bool, str, str]]


def _run_mount(
    cmd: Sequence[str], *, timeout: float, pass_fds: Sequence[int] = ()
) -> subprocess.CompletedProcess[str]:
    """``cmd`` in a session of its own, stopped whole after ``timeout``: ``mount`` starts
    ``mount_nfs``, which would otherwise go on and mount later. Its output goes to a file,
    so a program that cannot be stopped never holds the worker."""
    with tempfile.TemporaryFile() as out:
        p = subprocess.Popen(
            list(cmd),
            stdin=subprocess.DEVNULL,
            stdout=out,
            stderr=subprocess.STDOUT,
            start_new_session=True,
            pass_fds=pass_fds,
        )
        try:
            code = p.wait(timeout)
        except subprocess.TimeoutExpired:
            if sys.platform != "win32":
                with contextlib.suppress(OSError):
                    os.killpg(p.pid, signal.SIGKILL)
            with contextlib.suppress(subprocess.TimeoutExpired):
                p.wait(5)
            raise
        out.seek(0)
        return subprocess.CompletedProcess(
            list(cmd), code, "", out.read().decode("utf-8", "replace")
        )


def _lock_path() -> str:
    return os.path.join(tempfile.gettempdir(), f"maktaba-mount-{_euid()}.lock")


@contextlib.contextmanager
def _mount_lock() -> Iterator[int | None]:
    """This computer's one mount at a time: the lock's descriptor, or None while another
    process mounts. The ``mount`` program gets the descriptor too, so the lock lasts as
    long as it runs, even when the worker that started it is gone."""
    if sys.platform == "win32":
        yield None
        return
    import fcntl

    flags = os.O_RDWR | os.O_CREAT | getattr(os, "O_NOFOLLOW", 0)
    fd = os.open(_lock_path(), flags, 0o600)
    try:
        try:
            fcntl.flock(fd, fcntl.LOCK_EX | fcntl.LOCK_NB)
        except OSError:
            yield None
            return
        yield fd
    finally:
        os.close(fd)


def perform(d: MountDef, *, run: Run = _run_mount) -> tuple[bool, str, str]:
    """Mount ``d``: ``(ok, code, message)``. ``already_mounted`` when it is mounted,
    ``not_answering`` when it is but the NAS does not answer, ``not_empty`` when the folder
    has files (a mount would hide them; the message names one), ``busy`` while another
    mount runs, ``mount_timeout``, or ``mount_failed`` with what ``mount`` said."""
    if (bad := validate(d)) is not None:
        return False, "invalid_definition", bad
    ok, why = support(d)
    if not ok:
        return False, why, ""
    path = d.local.rstrip("/") or "/"
    try:
        with _mount_lock() as fd:
            if fd is None:
                return False, "busy", ""
            state, said = probe(path)
            if state == "mounted":
                return True, "already_mounted", ""
            if state == "not_answering":
                return False, "not_answering", ""
            if state == "files":
                return False, "not_empty", said[:300]
            if state == "error":
                return False, "mount_failed", said[:300]
            if state == "missing":
                os.makedirs(path, exist_ok=True)
            # Linux's mount may leave a daemon (rpc.statd) that would keep the lock
            keep = (fd,) if _platform() == "darwin" else ()
            res = run(mount_command(d), timeout=MOUNT_TIMEOUT_SEC, pass_fds=keep)
    except subprocess.TimeoutExpired:
        return False, "mount_timeout", ""
    except (OSError, subprocess.SubprocessError) as exc:
        said = str(getattr(exc, "strerror", None) or exc)
        return False, "mount_failed", said[:300]
    if res.returncode != 0:
        msg = (res.stderr or res.stdout or f"exit {res.returncode}").strip()
        return False, "mount_failed", msg[:300]
    return True, "mounted", ""


# -- learning a live mount ----------------------------------------------------------


def parse_nfsstat(text: str) -> list[MountDef]:
    """macOS ``nfsstat -m``: each mount's ``<point> from <host>:<export>`` and, under
    ``-- Original mount options:``, the ``NFS parameters:`` it was mounted with and the
    general flags (``rdonly``)."""
    out: list[MountDef] = []
    cur: dict[str, Any] | None = None
    section = ""

    def flush() -> None:
        if cur is not None:
            opts = [o for o in cur["nfs"] if o]
            opts.insert(0, "ro" if cur["ro"] else "rw")
            out.append(
                MountDef(
                    local=_dir(cur["point"]),
                    host=cur["host"],
                    export=cur["export"],
                    options=",".join(dict.fromkeys(opts)),
                )
            )

    for raw in text.splitlines():
        line = raw.strip()
        m = re.match(r"^(/.*?) from (\S+?):(/\S*)$", raw.rstrip())
        if m and not raw.startswith((" ", "\t")):
            flush()
            cur = {"point": m.group(1), "host": m.group(2), "export": m.group(3)}
            cur.update(nfs=[], ro=False)
            section = ""
            continue
        if cur is None:
            continue
        if line.startswith("-- Original mount options"):
            section = "original"
        elif line.startswith("-- "):
            section = "other"
        elif section == "original" and line.startswith("NFS parameters:"):
            cur["nfs"] = [o.strip() for o in line.split(":", 1)[1].split(",")]
        elif section == "original" and line.startswith("General mount flags:"):
            cur["ro"] = "rdonly" in line
    flush()
    return out


def parse_proc_nfs(text: str) -> list[MountDef]:
    """Linux ``/proc/mounts``' NFS lines, with their options."""
    out: list[MountDef] = []
    for line in text.splitlines():
        parts = line.split()
        if len(parts) < 4 or parts[2] not in ("nfs", "nfs4"):
            continue
        host, sep, export = parts[0].partition(":/")
        if not sep:
            continue
        point = _unescape(parts[1])
        out.append(MountDef(local=_dir(point), host=host, export="/" + export, options=parts[3]))
    return out


def _live_nfs() -> list[MountDef]:
    if _platform() == "darwin":
        try:
            res = subprocess.run(
                ["nfsstat", "-m"],
                capture_output=True,
                text=True,
                timeout=LEARN_TIMEOUT_SEC,
                check=False,
            )
        except (OSError, subprocess.SubprocessError):
            return []
        return parse_nfsstat(res.stdout or "")
    if _platform().startswith("linux"):
        try:
            with open("/proc/mounts", encoding="utf-8") as fh:
                return parse_proc_nfs(fh.read())
        except OSError:
            return []
    return []


def learn(
    folders: Iterable[str],
    *,
    live: Callable[[], list[MountDef]] = _live_nfs,
    is_mount: Callable[[str], bool] = os.path.ismount,
) -> list[MountDef]:
    """The NFS mounts of the path-map folders ``folders`` that are mounted now (the mount
    table is read only when one of them is a mount point)."""
    want = {
        _dir(f).lower() for f in folders if f.startswith("/") and is_mount(f.rstrip("/") or "/")
    }
    if not want:
        return []
    return [d for d in live() if d.local.lower() in want and validate(d) is None]


# -- the settings ---------------------------------------------------------------------


async def _get(db: Any, key: str) -> Any:
    row = await db.fetchrow("SELECT value FROM app_settings WHERE key = $1", key)
    return None if row is None else loads(row["value"])


async def _put(db: Any, key: str, value: Any) -> None:
    if is_pg(db):
        await db.execute(
            "INSERT INTO app_settings (key, value, updated_at) VALUES ($1, $2::jsonb, now())"
            " ON CONFLICT (key) DO UPDATE SET value = excluded.value,"
            " updated_at = excluded.updated_at",
            key,
            dumps(value),
        )
    else:
        await db.execute(
            "INSERT INTO app_settings (key, value, updated_at)"
            " VALUES ($1, $2, strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))"
            " ON CONFLICT (key) DO UPDATE SET value = excluded.value,"
            " updated_at = excluded.updated_at",
            key,
            dumps(value),
        )


async def _read(db: Any, key: str) -> tuple[str | None, Any]:
    """A setting as stored (its text, for :func:`_swap`) and its value."""
    col = "value::text AS value" if is_pg(db) else "value"
    row = await db.fetchrow(f"SELECT {col} FROM app_settings WHERE key = $1", key)
    return (None, None) if row is None else (row["value"], loads(row["value"]))


async def _swap(db: Any, key: str, old: str | None, value: Any) -> bool:
    """Write ``value`` only while the setting is still ``old`` (None: not there)."""
    cast, now = ("::jsonb", "now()") if is_pg(db) else ("", "strftime('%Y-%m-%dT%H:%M:%fZ', 'now')")
    if old is None:
        row = await db.fetchrow(
            f"INSERT INTO app_settings (key, value, updated_at) VALUES ($1, $2{cast}, {now})"
            " ON CONFLICT (key) DO NOTHING RETURNING key",
            key,
            dumps(value),
        )
    else:
        row = await db.fetchrow(
            f"UPDATE app_settings SET value = $2{cast}, updated_at = {now}"
            f" WHERE key = $1 AND value = $3{cast} RETURNING key",
            key,
            dumps(value),
            old,
        )
    return row is not None


async def load_defs(db: Any, machine: str) -> list[MountDef]:
    return _defs(await _get(db, mounts_key(machine)))


def _defs(doc: Any) -> list[MountDef]:
    rows = doc.get("mounts") if isinstance(doc, dict) else None
    out: list[MountDef] = []
    for r in rows or []:
        if isinstance(r, dict) and (d := MountDef.from_json(r)) is not None:
            out.append(d)
    return out


async def save_learned(db: Any, machine: str, learned: Iterable[MountDef]) -> bool:
    """Keep the live mounts' definitions; one an admin wrote stays, and so does one that
    mounts without root when the same share is now mounted with root's options. True when
    stored (never over an admin's change made meanwhile: learnt at the next check)."""
    raw, doc = await _read(db, mounts_key(machine))
    by_local = {d.local.lower(): d for d in _defs(doc)}
    changed = False
    for d in learned:
        old = by_local.get(d.local.lower())
        if old is not None and (old.origin == "admin" or old == d):
            continue
        if (
            old is not None
            and old.source == d.source
            and root_only(d.options)
            and not root_only(old.options)
        ):
            continue
        by_local[d.local.lower()] = d
        changed = True
    if changed:
        rows = [d.as_json() for d in sorted(by_local.values(), key=lambda x: x.local)]
        return await _swap(db, mounts_key(machine), raw, {"mounts": rows})
    return False


def _stamp() -> str:
    return datetime.now(UTC).isoformat().replace("+00:00", "Z")


async def claim(db: Any, machine: str) -> dict[str, Any] | None:
    """The machine's pending Remount, now ``running`` for this worker; None when there is
    none or another worker of the machine took it."""
    req = await _get(db, remount_key(machine))
    if not isinstance(req, dict) or req.get("state") != "requested" or not req.get("id"):
        return None
    taken = {**req, "state": "running", "started_at": _stamp()}
    if is_pg(db):
        row = await db.fetchrow(
            "UPDATE app_settings SET value = $2::jsonb, updated_at = now() WHERE key = $1"
            " AND value->>'id' = $3 AND value->>'state' = 'requested' RETURNING key",
            remount_key(machine),
            dumps(taken),
            str(req["id"]),
        )
    else:
        row = await db.fetchrow(
            "UPDATE app_settings SET value = $2 WHERE key = $1"
            " AND json_extract(value, '$.id') = $3"
            " AND json_extract(value, '$.state') = 'requested' RETURNING key",
            remount_key(machine),
            dumps(taken),
            str(req["id"]),
        )
    return taken if row is not None else None


async def finish(
    db: Any, machine: str, req: Mapping[str, Any], ok: bool, code: str, message: str
) -> None:
    await _put(
        db,
        remount_key(machine),
        {
            **req,
            "state": "done" if ok else "failed",
            "code": code,
            "message": message or None,
            "finished_at": _stamp(),
        },
    )


def new_request(local: str, by: str) -> dict[str, Any]:
    """A request as the API writes it (tests)."""
    return {
        "id": str(uuid.uuid4()),
        "local": _dir(local),
        "state": "requested",
        "requested_by": by,
        "requested_at": _stamp(),
    }


async def serve(
    db: Any,
    machine: str,
    folders: Iterable[str],
    *,
    perform_fn: PerformFn | None = None,
) -> dict[str, Any] | None:
    """Take and carry out the machine's pending Remount; the finished request, or None.
    Only a folder of the machine's path map (``folders``) or an admin's network folder is
    ever mounted: a definition for any other folder is refused as ``not_in_path_map``."""
    req = await claim(db, machine)
    if req is None:
        return None
    local = _dir(str(req.get("local") or ""))
    d = next((x for x in await load_defs(db, machine) if x.local.lower() == local.lower()), None)
    in_map = local.lower() in {_dir(f).lower() for f in folders}
    if d is None:
        ok, code, msg = False, "no_definition" if in_map else "not_in_path_map", ""
    elif not may_mount_on(d, folders, network_root()):
        ok, code, msg = False, "not_in_path_map", ""
    else:
        ok, code, msg = await _mount(d, perform_fn)
    return await _outcome(db, machine, req, ok, code, msg)


async def _mount(d: MountDef, perform_fn: PerformFn | None) -> tuple[bool, str, str]:
    try:
        return await asyncio.to_thread(perform_fn or perform, d)
    except Exception as exc:  # noqa: BLE001 - the outcome is written either way
        return False, "mount_failed", str(exc)[:300]


async def _outcome(
    db: Any, machine: str, req: Mapping[str, Any], ok: bool, code: str, msg: str
) -> dict[str, Any]:
    try:
        await finish(db, machine, req, ok, code, msg)
    except Exception:  # noqa: BLE001 - the request stays "running"; the admin can ask again
        _log.warning("storage_remount_outcome_not_written", machine=machine, exc_info=True)
    _log.info(
        "storage_remount",
        machine=machine,
        local=req.get("local"),
        by=req.get("requested_by"),
        ok=ok,
        code=code,
        message=msg,
    )
    return {**req, "state": "done" if ok else "failed", "code": code, "message": msg or None}


# -- the automatic reconnect ------------------------------------------------------------


async def auto_enabled(db: Any) -> bool:
    doc = await _get(db, AUTO_KEY)
    return not (isinstance(doc, dict) and doc.get("on") is False)


def _when(v: Any) -> datetime | None:
    try:
        t = datetime.fromisoformat(str(v))
    except ValueError:
        return None
    return t if t.tzinfo is not None else t.replace(tzinfo=UTC)


def backoff_sec(failures: int) -> float:
    """The wait after the ``failures``-th failure in a row."""
    doublings = min(max(failures, 1) - 1, 16)
    return min(BACKOFF_FIRST_SEC * float(1 << doublings), BACKOFF_MAX_SEC)


async def _take_slot(db: Any, machine: str, local: str, now: datetime) -> dict[str, Any] | None:
    """The machine's one remount, already running and asked by ``auto``; None while
    another is under way (an admin's, or another worker's)."""
    raw, prev = await _read(db, remount_key(machine))
    if isinstance(prev, dict) and prev.get("state") in ("requested", "running"):
        asked = _when(prev.get("requested_at"))
        if asked is not None and now - asked < REQUEST_STALE:
            return None
    req = {**new_request(local, "auto"), "state": "running", "started_at": _stamp()}
    return req if await _swap(db, remount_key(machine), raw, req) else None


async def auto(
    db: Any,
    machine: str,
    folders: Iterable[str],
    *,
    perform_fn: PerformFn | None = None,
    probe_fn: Callable[[str], tuple[str, str]] | None = None,
    now: datetime | None = None,
) -> list[dict[str, Any]]:
    """Mount again every share of this machine that is not mounted, where it can do so by
    itself; what was tried. A folder that failed waits longer each time
    (``storage.remount_backoff.<machine>``, one for all the machine's workers). A folder
    with files, a mount that hangs and a definition no one gave are left alone."""
    if not await auto_enabled(db):
        return []
    folders = list(folders)
    root = network_root()
    defs = sorted(
        (
            d
            for d in await load_defs(db, machine)
            if validate(d) is None and support(d)[0] and may_mount_on(d, folders, root)
        ),
        key=lambda d: d.local,
    )
    if not defs:
        return []
    doc = await _get(db, BACKOFF_PREFIX + machine)
    waits: dict[str, Any] = dict(doc) if isinstance(doc, dict) else {}
    done: list[dict[str, Any]] = []
    down: list[str] = []
    look = probe_fn or probe
    for d in defs:
        key = d.local.lower()
        if any(key.startswith(p) for p in down):
            continue  # inside another share that is not there: its folder would be made up
        state, _ = await asyncio.to_thread(look, d.local.rstrip("/") or "/")
        if state not in ("missing", "empty"):
            if state == "mounted" and waits.pop(key, None) is not None:
                await _put(db, BACKOFF_PREFIX + machine, waits)
            continue
        at = now or datetime.now(UTC)
        had = waits.get(key)
        wait: dict[str, Any] = had if isinstance(had, dict) else {}
        next_at = _when(wait.get("next_at"))
        if next_at is not None and at < next_at:
            down.append(key)
            continue
        req = await _take_slot(db, machine, d.local, at)
        if req is None:
            break
        ok, code, msg = await _mount(d, perform_fn)
        if ok:
            waits.pop(key, None)
        else:
            down.append(key)
            n = int(wait.get("failures") or 0) + 1
            again = at + timedelta(seconds=backoff_sec(n))
            waits[key] = {"failures": n, "next_at": again.isoformat()}
        await _put(db, BACKOFF_PREFIX + machine, waits)
        done.append(await _outcome(db, machine, req, ok, code, msg))
    return done
