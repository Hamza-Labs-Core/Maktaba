"""What a failure does to its job (Epic 40): park, retry within the class budget, or fail.

:func:`decide` is called by ``mark_failed_or_retry`` on an engine connection, inside the
transaction that writes the failure. It reads the ``queue_health`` rules, classifies the
failure (:mod:`.failure_classes`), refines the class with what it can see from here (the
stage's model, the item's library root) and the dependency's last probe
(``dependency_health``), and answers:

* **park** - a dependency or a resource is down (a missing or unreadable file while this
  machine's storage check finds the item's library unreadable parks on
  ``dependency:storage:<machine>`` until that check passes again): the row goes back to
  ``pending`` with ``parked_on`` set and ``not_before`` at the ``park_max_hours``
  backstop; the attempt the claim took is refunded. A dependency whose last probe said
  healthy is not the cause: the failure is then ``unknown`` (no endless park and
  release);
* **retry** - with the usual backoff, while ``attempts`` is under the class budget;
* **fail** - ``item_permanent``, a stage that said ``retryable=False``, or a spent budget.
"""

from __future__ import annotations

import asyncio
import errno
import os
import random
from collections.abc import Iterable
from dataclasses import dataclass
from datetime import datetime, timedelta
from typing import Any, Literal

from ..log import get_logger
from .causes import classify
from .failure_classes import (
    ITEM_PERMANENT,
    MODEL,
    SHARE,
    STORAGE,
    TRANSIENT,
    UNKNOWN,
    QueueHealthConfig,
    class_for,
    is_parking,
)
from .paths import to_local
from .sql import is_pg, loads, now, parse_ts, to_ts, uid

__all__ = [
    "Decision",
    "budget",
    "decide",
    "dependency_state",
    "library_root",
    "mark_unhealthy",
    "not_before",
    "read_config",
    "root_answers",
    "root_of",
    "set_storage_report",
    "storage_down",
]

_log = get_logger()


@dataclass(frozen=True, slots=True)
class Decision:
    failure_class: str
    action: Literal["park", "retry", "fail"]
    cause: str
    #: seconds until ``not_before`` (park: the backstop; retry: the backoff)
    delay_sec: float | None = None
    #: the row's ``max_attempts`` from now on: a class budget above the stage's own
    #: raises it (the table checks ``attempts <= max_attempts + 1``)
    max_attempts: int | None = None

    @property
    def parked_on(self) -> str | None:
        return self.failure_class if self.action == "park" else None


async def read_config(db: Any) -> QueueHealthConfig:
    from .. import rules

    cfg, _, _ = await rules.read(db, "queue_health")
    assert isinstance(cfg, QueueHealthConfig)
    return cfg


def budget(cls: str, max_attempts: int, cfg: QueueHealthConfig) -> int:
    """How many tries a failure of ``cls`` gets. A stage that runs once by design
    (``max_attempts`` 1) keeps its one try whatever the class."""
    if cls == ITEM_PERMANENT:
        return 0
    if cls == TRANSIENT and max_attempts > 1:
        return max(max_attempts, cfg.transient_attempts)
    return max_attempts


async def dependency_state(db: Any, name: str, fresh_sec: float) -> bool | None:
    """The dependency's last probe: True/False when it is younger than ``fresh_sec``,
    None when there is none."""
    row = await db.fetchrow(
        "SELECT healthy, checked_at FROM dependency_health WHERE name = $1", name
    )
    if row is None:
        return None
    at = parse_ts(row["checked_at"])
    if at is None or (now() - at).total_seconds() > fresh_sec:
        return None
    return bool(row["healthy"])


async def mark_unhealthy(db: Any, name: str, message: str) -> None:
    """Record that a job just ran into ``name`` (a resource's cooldown starts here)."""
    t = to_ts(db, now())
    await db.execute(
        "INSERT INTO dependency_health (name, healthy, message, checked_at, since)"
        " VALUES ($1, $2, $3, $4, $4) ON CONFLICT (name) DO UPDATE SET"
        " healthy = EXCLUDED.healthy, message = EXCLUDED.message,"
        " checked_at = EXCLUDED.checked_at,"
        " since = CASE WHEN dependency_health.healthy THEN EXCLUDED.since"
        " ELSE dependency_health.since END",
        name,
        False if is_pg(db) else 0,
        message[:300],
        t,
    )


def _roots(value: Any) -> tuple[str, ...]:
    if value is None:
        return ()
    if isinstance(value, list | tuple):
        return tuple(str(v) for v in value)
    parsed = loads(value)
    return tuple(str(v) for v in parsed) if isinstance(parsed, list) else ()


def _norm(p: str) -> str:
    return p.replace("\\", "/").rstrip("/").lower()


async def library_root(db: Any, video_id: Any) -> str | None:
    """The library root (as stored) that holds the video's file, or None."""
    if video_id is None:
        return None
    row = await db.fetchrow(
        "SELECT v.path AS path, l.roots AS roots FROM videos v"
        " JOIN libraries l ON l.id = v.library_id WHERE v.id = $1",
        uid(video_id),
    )
    if row is None or row["path"] is None:
        return None
    return root_of(str(row["path"]), _roots(row["roots"]))


def root_of(path: str, roots: Iterable[str]) -> str | None:
    """The one of ``roots`` (the longest) that holds ``path``, or None."""
    path = _norm(path)
    best: str | None = None
    for root in roots:
        r = _norm(root)
        if r and (path == r or path.startswith(r + "/")) and (best is None or len(r) > len(best)):
            best = root
    return best


#: this process's machine and its last storage check (:mod:`..cluster.node` sets them at
#: its start and after each check); a home process that does not check the storage (a
#: worker that leaves the share to the others) reads the home's report from the database
_storage_machine: str | None = None
_storage_report: dict[str, Any] | None = None
#: a storage report older than this is not used to park
STORAGE_REPORT_MAX_AGE_SEC = 3600.0


def set_storage_report(machine: str | None, report: dict[str, Any] | None) -> None:
    global _storage_machine, _storage_report
    _storage_machine, _storage_report = machine, report


async def _home_report(db: Any) -> dict[str, Any] | None:
    try:
        row = await db.fetchrow("SELECT storage FROM instance_identity WHERE id = 1")
    except Exception:  # noqa: BLE001 - an older schema, a node's role: no report
        return None
    raw = row["storage"] if row is not None else None
    rep = loads(raw) if raw is not None else None
    return rep if isinstance(rep, dict) else None


def _fresh(report: dict[str, Any]) -> bool:
    at = parse_ts(report.get("checked_at"))
    return at is not None and (now() - at).total_seconds() <= STORAGE_REPORT_MAX_AGE_SEC


async def storage_down(db: Any, video_id: Any) -> str | None:
    """The machine whose last storage check found the video's library unreadable here,
    or None (the check passed, is old, or does not name the library)."""
    from ..cluster.remount import HOME

    if _storage_report is not None and _storage_machine is not None:
        machine, rep = _storage_machine, _storage_report
    elif _storage_machine in (None, HOME):
        machine, rep = HOME, await _home_report(db) or {}
    else:
        return None  # a node before its first check: it never reads the home's tables
    if rep.get("read") != "error" or not _fresh(rep):
        return None
    libs = rep.get("unreadable")
    if not isinstance(libs, list):
        return machine  # a report from before the list: the whole machine
    if video_id is None:
        return None
    row = await db.fetchrow("SELECT library_id FROM videos WHERE id = $1", uid(video_id))
    lib = row["library_id"] if row is not None else None
    return machine if lib is not None and str(lib) in {str(x) for x in libs} else None


#: False in a worker that never touches the share (``--no-share``, the index worker): a
#: missing file is then never put down to the share, whose probe could hang a thread
_share_probes = True


def set_share_probes(on: bool) -> None:
    global _share_probes
    _share_probes = on


async def root_answers(root: str, timeout_s: float) -> bool:
    """The root's folder exists and lists on this machine within ``timeout_s`` (a dead SMB
    mount can hang a stat for minutes: a check that does not answer is a no)."""

    def look() -> bool:
        local = to_local(root)
        if not os.path.isdir(local):
            return False
        with os.scandir(local) as it:
            next(it, None)
        return True

    try:
        ok = await asyncio.wait_for(asyncio.to_thread(look), timeout=timeout_s)
    except TimeoutError:
        _note_root(root, "timeout", f"no answer within {timeout_s}s")
        return False
    except OSError as exc:
        code = errno.errorcode.get(exc.errno, str(exc.errno)) if exc.errno else "oserror"
        _note_root(root, code, str(exc))
        return False
    _note_root(root, None if ok else "not_a_directory", None)
    return ok


#: root -> why it last failed to answer; a line is written when that changes, not on
#: every probe (the watchers and the backfill probe a down share over and over)
_root_down: dict[str, str] = {}


def _note_root(root: str, reason: str | None, error: str | None) -> None:
    before = _root_down.get(root)
    if reason == before:
        return
    if reason is None:
        _root_down.pop(root, None)
        _log.info("share_root_reachable", root=root, was=before)
        return
    _root_down[root] = reason
    _log.warning("share_root_unreachable", root=root, errno=reason, error=error)


def _model_section(stage: str) -> str:
    from .graph import get_stage

    s = get_stage(stage)
    return (s.model_rules if s is not None else None) or "model"


async def decide(
    db: Any,
    *,
    stage: str,
    video_id: Any,
    kind: str,
    message: str,
    retryable: bool,
    attempts: int,
    max_attempts: int,
    rng: random.Random | None = None,
    cfg: QueueHealthConfig | None = None,
) -> Decision:
    cfg = cfg or await read_config(db)
    cause = classify(kind, message)
    cls = class_for(cause, cfg.class_overrides)
    if cls == MODEL:
        cls = f"{MODEL}:{_model_section(stage)}"
    elif (
        cls == ITEM_PERMANENT
        and cause.startswith(("file_missing", "permission_denied"))
        and (machine := await storage_down(db, video_id))
    ):
        # the machine's storage check already knows: the whole library is unreadable here
        # (a dropped mount, an empty mount point), not this one file
        cls = f"{STORAGE}:{machine}"
    elif cause.startswith("file_missing") and cls == ITEM_PERMANENT and _share_probes:
        root = await library_root(db, video_id)
        if root is not None and not await root_answers(root, cfg.probe_timeout_seconds):
            cls = f"{SHARE}:{root}"

    if is_parking(cls):
        park = timedelta(hours=cfg.park_max_hours).total_seconds()
        if cls.startswith("resource:"):
            await mark_unhealthy(db, cls, message)
            return Decision(cls, "park", cause, park)
        fresh = max(3.0 * cfg.probe_interval_seconds, 180.0)
        if await dependency_state(db, cls, fresh) is not True:
            return Decision(cls, "park", cause, park)
        # the dependency answers its probe: it is not why this job failed
        cls = UNKNOWN

    if cls == ITEM_PERMANENT or not retryable:
        return Decision(cls, "fail", cause)
    tries = budget(cls, max_attempts, cfg)
    if attempts < tries:
        from ..pipeline.backoff import compute_backoff

        delay = compute_backoff(max(1, attempts), rng=rng)
        return Decision(cls, "retry", cause, delay, max(tries, max_attempts))
    return Decision(cls, "fail", cause)


def not_before(decision: Decision, at: datetime) -> datetime | None:
    if decision.delay_sec is None:
        return None
    return at + timedelta(seconds=decision.delay_sec)
