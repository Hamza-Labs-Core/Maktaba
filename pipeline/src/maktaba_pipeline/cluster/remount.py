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
outcome. Nothing here ever unmounts, and nothing mounts over a folder that has files.

Remounting runs as the worker's own user: on macOS a user mounts NFS on a folder it owns
(the way such a mount is made by hand), elsewhere a mount needs root, so the problem
says what to run instead (:func:`support`). An SMB share needs its password, which is
never stored: it is remounted from the machine itself.
"""

from __future__ import annotations

import asyncio
import os
import re
import subprocess
import sys
import uuid
from collections.abc import Callable, Iterable, Mapping
from dataclasses import dataclass
from datetime import UTC, datetime
from typing import Any

from ..engine.sql import dumps, is_pg, loads
from ..log import get_logger

__all__ = [
    "HOME",
    "MountDef",
    "claim",
    "finish",
    "learn",
    "load_defs",
    "mount_command",
    "mounts_key",
    "parse_nfsstat",
    "parse_proc_nfs",
    "perform",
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

_HOST_RE = re.compile(r"^[A-Za-z0-9][A-Za-z0-9.\-]*$|^\[[0-9A-Fa-f:.]+\]$")
_EXPORT_RE = re.compile(r"^/[A-Za-z0-9._/\-]*$")
_OPTIONS_RE = re.compile(r"^[A-Za-z0-9=,._\-]*$")
# a share never brings set-user-id programs or device files onto the machine: these
# are refused in a definition and nosuid,nodev are always added to the mount
_REFUSED_OPTIONS = frozenset({"suid", "dev"})
_FORCED_OPTIONS = ("nosuid", "nodev")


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


def support(
    d: MountDef | None, *, platform: str | None = None, euid: int | None = None
) -> tuple[bool, str]:
    """Can this machine remount ``d`` itself? ``(True, "ok")`` or ``(False, why)``:
    ``no_definition``, ``smb`` (its password is not stored), ``needs_root`` (Linux, the
    worker is not root), ``unsupported_platform`` (Windows)."""
    plat = platform or _platform()
    if d is None:
        return False, "no_definition"
    if d.protocol != "nfs":
        return False, "smb"
    if plat == "darwin":
        return True, "ok"
    if plat.startswith("linux"):
        uid = euid if euid is not None else (os.geteuid() if hasattr(os, "geteuid") else -1)
        return (True, "ok") if uid == 0 else (False, "needs_root")
    return False, "unsupported_platform"


def mount_options(d: MountDef) -> str:
    """The definition's options with nosuid,nodev always added."""
    opts = [o.strip() for o in d.options.split(",") if o.strip()]
    have = {o.lower() for o in opts}
    return ",".join([*opts, *(o for o in _FORCED_OPTIONS if o not in have)])


def mount_command(d: MountDef) -> list[str]:
    return ["mount", "-t", "nfs", "-o", mount_options(d), d.source, d.local.rstrip("/") or "/"]


Run = Callable[..., "subprocess.CompletedProcess[str]"]


def perform(d: MountDef, *, run: Run = subprocess.run) -> tuple[bool, str, str]:
    """Mount ``d``: ``(ok, code, message)``. ``already_mounted`` when it is mounted,
    ``not_empty`` when the folder has files (a mount would hide them), ``mount_failed``
    with what ``mount`` said."""
    if (bad := validate(d)) is not None:
        return False, "invalid_definition", bad
    ok, why = support(d)
    if not ok:
        return False, why, ""
    path = d.local.rstrip("/") or "/"
    if os.path.ismount(path):
        return True, "already_mounted", ""
    try:
        os.makedirs(path, exist_ok=True)
        with os.scandir(path) as it:
            if next(it, None) is not None:
                return False, "not_empty", ""
    except OSError as exc:
        return False, "mount_failed", str(exc.strerror or exc)[:300]
    try:
        res = run(
            mount_command(d),
            capture_output=True,
            text=True,
            timeout=MOUNT_TIMEOUT_SEC,
            check=False,
        )
    except (OSError, subprocess.SubprocessError) as exc:
        return False, "mount_failed", str(exc)[:300]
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
        point = re.sub(r"\\([0-7]{3})", lambda m: chr(int(m.group(1), 8)), parts[1])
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


async def load_defs(db: Any, machine: str) -> list[MountDef]:
    doc = await _get(db, mounts_key(machine))
    rows = doc.get("mounts") if isinstance(doc, dict) else None
    out: list[MountDef] = []
    for r in rows or []:
        if isinstance(r, dict) and (d := MountDef.from_json(r)) is not None:
            out.append(d)
    return out


async def save_learned(db: Any, machine: str, learned: Iterable[MountDef]) -> bool:
    """Keep the live mounts' definitions; one an admin wrote stays. True when stored."""
    have = await load_defs(db, machine)
    by_local = {d.local.lower(): d for d in have}
    changed = False
    for d in learned:
        old = by_local.get(d.local.lower())
        if old is not None and (old.origin == "admin" or old == d):
            continue
        by_local[d.local.lower()] = d
        changed = True
    if changed:
        rows = [d.as_json() for d in sorted(by_local.values(), key=lambda x: x.local)]
        await _put(db, mounts_key(machine), {"mounts": rows})
    return changed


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
    perform_fn: Callable[[MountDef], tuple[bool, str, str]] | None = None,
) -> dict[str, Any] | None:
    """Take and carry out the machine's pending Remount; the finished request, or None.
    Only a folder of the machine's path map (``folders``) is ever mounted: a definition
    for any other folder is refused as ``not_in_path_map``."""
    req = await claim(db, machine)
    if req is None:
        return None
    local = _dir(str(req.get("local") or ""))
    allowed = {_dir(f).lower() for f in folders}
    d = next((x for x in await load_defs(db, machine) if x.local.lower() == local.lower()), None)
    if local.lower() not in allowed:
        ok, code, msg = False, "not_in_path_map", ""
    elif d is None:
        ok, code, msg = False, "no_definition", ""
    else:
        fn = perform_fn or perform
        try:
            ok, code, msg = await asyncio.to_thread(fn, d)
        except Exception as exc:  # noqa: BLE001 - the outcome is written either way
            ok, code, msg = False, "mount_failed", str(exc)[:300]
    try:
        await finish(db, machine, req, ok, code, msg)
    except Exception:  # noqa: BLE001 - the request stays "running"; the admin can ask again
        _log.warning("storage_remount_outcome_not_written", machine=machine, exc_info=True)
    _log.info("storage_remount", machine=machine, local=local, ok=ok, code=code, message=msg)
    return {**req, "state": "done" if ok else "failed", "code": code, "message": msg or None}
