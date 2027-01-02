"""Running a first-party stage in its plugin runner (Epic 54, stories 54.23, 54.25 §3).

``job_stages.impl`` says, per stage, where it runs: ``inproc`` (the stage's code imported
here, on the worker's database) or ``plugin`` (the same code in ``maktaba-plugin-runner``,
which reaches the database only through the plugin API by its named statements). The
worker reads it for each job (:func:`choose`); a stage whose runner does not serve on this
machine (a runner that is starting, or failed its sandbox) runs here in-process instead,
which writes the same data (the parity proof, story 54.26), so a mixed cluster or a machine
without a runner never stops a stage.

:func:`run_native` is the plugin path of one job:

1. a token from the API (``POST /internal/plugins/invocations {job_id}``: a first-party
   job's, with its plugin's statements and settings);
2. ``run`` on the group's socket with the job, the token and the stage's entry;
3. while it runs, the runner asks for what only the worker writes (the job's progress, its
   log, its events, whether it was cancelled: ``engine`` frames), answered here;
4. the ``result``: the :class:`StageResult`, or the failure exactly as the in-process
   handler would have raised it (the same kind, message and retry class); a statement the
   plugin did not register (``unregistered``), or a file its sandbox refused
   (``sandbox_refused``), runs the job in-process instead, logged;
5. the token ends in a ``finally``.
"""

from __future__ import annotations

import asyncio
import contextlib
import dataclasses
import json
import os
import struct
import sys
import time
from collections.abc import Awaitable, Callable
from datetime import UTC, datetime
from typing import Any
from uuid import UUID

from maktaba_plugin_sdk.native.codec import decode, encode

from maktaba_plugin_runner import socket_path

from ..engine.context import JobCancelled, JobDeferred, JobPaused, StageFailure
from ..engine.graph import GraphViolation, Request, StageResult
from ..log import get_logger
from . import firstparty

__all__ = [
    "FALLBACKS",
    "note_fallback",
    "count_fallback",
    "write_fallbacks",
    "ImplChoice",
    "SandboxRefused",
    "Unregistered",
    "choose",
    "touches_library",
    "share_guarded",
    "SHARE_RUNNER_STAGES",
    "hello",
    "result_from_wire",
    "result_to_wire",
    "run_native",
    "serving",
    "await_runner",
]

_log = get_logger()

MAX_FRAME = 256 << 20
#: how long a runner's hello is believed
HELLO_TTL = 15.0
#: how long "the runner did not answer" is believed: a moment, so a runner that has just
#: started (on demand, after an update) is used by the next job
HELLO_DOWN_TTL = 1.0
#: how long a job waits for a runner this worker asked the supervisor for, before it runs
#: in-process (a shared group's runner is up in seconds)
RUNNER_START_WAIT_SEC = 30.0
#: how often the job waiting for it asks the runner's socket
RUNNER_POLL_SEC = 0.25


#: (stage, why) -> how many of a plugin stage's jobs ran in the worker instead (a statement
#: the plugin did not register, a file its sandbox refused, or choose() declining: the
#: runner not serving, the role unusable …). A parity run fails on any for its stages.
FALLBACKS: dict[tuple[str, str], int] = {}


#: (stage, why) -> (count, first time, latest time) of the fallbacks counted since the last
#: :func:`write_fallbacks` (story 54.43): what the worker still has to add to
#: ``stage_fallbacks``. Every reason of :data:`FALLBACKS`, plus ``fingerprint_inproc`` and
#: ``sqlite`` (:func:`count_fallback`), which a parity run does not fail on.
_UNWRITTEN: dict[tuple[str, str], tuple[int, datetime, datetime]] = {}


def note_fallback(stage: str, why: str) -> None:
    FALLBACKS[(stage, why)] = FALLBACKS.get((stage, why), 0) + 1
    count_fallback(stage, why)


def count_fallback(stage: str, why: str, n: int = 1) -> None:
    """Count ``n`` fallbacks of ``stage`` for ``why`` toward ``stage_fallbacks`` only."""
    at = datetime.now(UTC)
    held = _UNWRITTEN.get((stage, why))
    _UNWRITTEN[(stage, why)] = (n, at, at) if held is None else (held[0] + n, held[1], at)


#: the machine name of the home's own worker in ``stage_fallbacks`` (a joined machine's is
#: its cluster node id)
HOME_MACHINE = "home"


async def write_fallbacks(db: Any, machine: str | None) -> int:
    """Add the fallbacks counted since the last call to ``stage_fallbacks`` (story 54.43),
    one statement per (stage, reason); how many rows were written. A row that cannot be
    written stays counted for the next call, added to whatever is counted meanwhile; this
    never raises."""
    from ..engine.sql import to_ts

    written = 0
    for key in list(_UNWRITTEN):
        n, first, last = _UNWRITTEN[key]
        stage, why = key
        try:
            await db.execute(
                "INSERT INTO stage_fallbacks (machine, stage, reason, count, first_at, last_at)"
                " VALUES ($1, $2, $3, $4, $5, $6) ON CONFLICT (machine, stage, reason)"
                " DO UPDATE SET count = stage_fallbacks.count + EXCLUDED.count,"
                " last_at = EXCLUDED.last_at",
                machine or HOME_MACHINE,
                stage,
                why,
                n,
                to_ts(db, first),
                to_ts(db, last),
            )
        except Exception:  # noqa: BLE001 - a database before slot 0218, or one that is away
            _log.debug("stage_fallbacks_unwritten", stage=stage, reason=why, exc_info=True)
            continue
        # what was counted while the statement ran stays for the next call
        now_held = _UNWRITTEN.get(key)
        if now_held is not None and now_held[0] > n:
            _UNWRITTEN[key] = (now_held[0] - n, last, now_held[2])
        else:
            _UNWRITTEN.pop(key, None)
        written += 1
    return written


class Unregistered(Exception):
    """The plugin ran a statement it does not have: the job runs in-process instead."""


class SandboxRefused(Exception):
    """The runner's sandbox refused a file the job needed (a folder added since the runner
    started, before it restarts on the new areas): the job runs in-process instead."""


def sandbox_refused(exc: BaseException) -> bool:
    """Whether a permission refusal is in the exception's chain (a stage that wraps an I/O
    error in a StageFailure keeps it as the cause)."""
    import errno

    seen: BaseException | None = exc
    for _ in range(10):
        if seen is None:
            return False
        if isinstance(seen, PermissionError) or (
            isinstance(seen, OSError) and seen.errno in (errno.EPERM, errno.EACCES)
        ):
            return True
        seen = seen.__cause__ or seen.__context__
    return False


async def write_frame(w: asyncio.StreamWriter, msg: dict[str, Any]) -> None:
    body = json.dumps(msg, separators=(",", ":"), ensure_ascii=False).encode()
    w.write(struct.pack(">I", len(body)) + body)
    await w.drain()


async def read_frame(r: asyncio.StreamReader) -> dict[str, Any]:
    (n,) = struct.unpack(">I", await r.readexactly(4))
    if n > MAX_FRAME:
        raise ConnectionError("frame too large")
    out: dict[str, Any] = json.loads(await r.readexactly(n))
    return out


# --- the runners serving here -----------------------------------------------------------


async def open_runner(
    group: str, *, limit: int = 1 << 20
) -> tuple[asyncio.StreamReader, asyncio.StreamWriter]:
    """A connection to the group's runner: its unix socket, or on Windows (no AF_UNIX in
    Python there) the supervisor's pipe to it, the prefix ``MAKTABA_RUNNER_PIPES`` and the
    group's name (story 54.23). Raises ``OSError`` when it does not answer, on every OS."""

    if sys.platform == "win32":
        from . import pipe

        prefix = os.environ.get("MAKTABA_RUNNER_PIPES", "").strip()
        if not prefix:
            raise FileNotFoundError("MAKTABA_RUNNER_PIPES is not set: no runner pipes here")
        return await pipe.open_pipe(prefix + group, limit=limit)
    return await asyncio.open_unix_connection(str(socket_path(group)), limit=limit)


_HELLO: dict[str, tuple[float, dict[str, Any] | None]] = {}


async def _probe(group: str) -> dict[str, Any] | None:
    """One ``hello`` on the group's socket: None when nothing answers."""
    with contextlib.suppress(
        OSError, asyncio.TimeoutError, asyncio.IncompleteReadError, ValueError
    ):
        r, w = await asyncio.wait_for(open_runner(group), 2)
        try:
            await write_frame(w, {"type": "hello"})
            msg = await asyncio.wait_for(read_frame(r), 5)
            if msg.get("type") == "hello":
                return msg
        finally:
            w.close()
    return None


async def hello(group: str, *, fresh: bool = False) -> dict[str, Any] | None:
    """The group's ``hello`` (an answer cached for a few seconds, no answer for a moment):
    None when it does not answer. ``fresh``: asked now, whatever the cache holds."""
    now = time.monotonic()
    hit = _HELLO.get(group)
    if (
        not fresh
        and hit is not None
        and now - hit[0] < (HELLO_TTL if hit[1] is not None else HELLO_DOWN_TTL)
    ):
        return hit[1]
    out = await _probe(group)
    if out is not None and out.get("bundle") != firstparty.bundle_digest():
        # a runner from another build (an update half done): never trusted with a job
        _log.warning("plugin_runner_bundle_mismatch", group=group, runner=out.get("bundle"))
        out = None
    _HELLO[group] = (now, out)
    if out is not None:
        _START_FAILED.discard(group)
    return out


def forget_hello() -> None:
    _HELLO.clear()


#: when this worker last asked the supervisor for each runner group (group -> monotonic)
_ASKED: dict[str, float] = {}
#: the asks in flight (a task with no reference may be collected before it runs)
_ASKING: set[asyncio.Task[None]] = set()
#: how often a group not up is asked for again
ASK_EVERY_SEC = 60.0
#: the groups whose last ask the supervisor refused (its component off, no such runner)
_ASK_REFUSED: set[str] = set()
#: the groups asked for that did not come up within RUNNER_START_WAIT_SEC: their jobs run
#: in-process without waiting, until the runner answers again (a runner that cannot start
#: costs one wait, not one per job)
_START_FAILED: set[str] = set()


def want_runner(group: str) -> None:
    """Ask the supervisor to start a shared group's runner (it starts on demand and stops
    when idle, so an idle home runs none). In the background: the job that found it down
    runs in the worker meanwhile, and the next ones go to the runner once it is up. At most
    once a minute per group; nothing without a supervisor (tests, a bare worker)."""
    base = os.environ.get("MAKTABA_SUPERVISOR_URL", "").strip()
    if not base:
        return
    now = time.monotonic()
    if now - _ASKED.get(group, -ASK_EVERY_SEC) < ASK_EVERY_SEC:
        return
    _ASKED[group] = now
    _ASK_REFUSED.discard(group)

    def post() -> None:
        import urllib.request

        req = urllib.request.Request(base.rstrip("/") + f"/runners/{group}/start", method="POST")
        try:
            with urllib.request.urlopen(req, timeout=5) as res:  # noqa: S310 - the local supervisor
                res.read()
        except Exception:  # noqa: BLE001 - asked again later; the worker runs the job
            _ASK_REFUSED.add(group)
            _log.debug("plugin_runner_ask_failed", group=group, exc_info=True)

    task = asyncio.ensure_future(asyncio.to_thread(post))
    _ASKING.add(task)
    task.add_done_callback(_ASKING.discard)


async def await_runner(group: str) -> dict[str, Any] | None:
    """The hello of a runner this worker asked the supervisor for, once it is up: waited
    for until RUNNER_START_WAIT_SEC after the ask. None at once with no ask (no supervisor),
    a refused one, or a runner that already failed to come up (:data:`_START_FAILED`)."""
    asked = _ASKED.get(group)
    if asked is None or group in _START_FAILED:
        return None
    while group not in _ASK_REFUSED and time.monotonic() - asked < RUNNER_START_WAIT_SEC:
        await asyncio.sleep(RUNNER_POLL_SEC)
        h = await hello(group, fresh=True)
        if h is not None:
            return h
    if group not in _ASK_REFUSED:
        _START_FAILED.add(group)
        _log.warning("plugin_runner_start_timeout", group=group, waited=RUNNER_START_WAIT_SEC)
    return None


async def serving(stage: str) -> tuple[bool, str | None]:
    """Whether the stage's runner serves it here, and its unavailable reason if it said one.
    A runner that is not up is asked for (:func:`want_runner`) and waited for
    (:func:`await_runner`): a shared group's runner starts on demand, so the first jobs
    after it stopped (idle, or an update that restarted every process) would otherwise run
    in-process beside a runner that serves seconds later."""
    group = firstparty.runner_instance(stage)
    if group is None:
        return False, None
    h = await hello(group)
    if h is None:
        want_runner(group)
        h = await await_runner(group)
    if h is None:
        return False, None
    stages = h.get("stages") or {}
    if stage not in stages:
        return False, None
    reason = stages.get(stage)
    return True, (str(reason) if reason else None)


async def serving_group(group: str, stage: str) -> tuple[bool, str | None]:
    """Whether ``group`` (``fp``, the fingerprint runner) serves the stage here."""
    h = await hello(group)
    if h is None:
        want_runner(group)
    if h is None or stage not in (h.get("stages") or {}):
        return False, None
    reason = (h.get("stages") or {}).get(stage)
    return True, (str(reason) if reason else None)


@dataclasses.dataclass(frozen=True)
class ImplChoice:
    impl: str  # "inproc" | "plugin"
    why: str = ""


async def stage_impl(db: Any, stage: str) -> str:
    try:
        v = await db.fetchval("SELECT impl FROM job_stages WHERE stage = $1", stage)
    except Exception:  # noqa: BLE001 - a database before slot 0198 has no column: in-process
        return "inproc"
    return "plugin" if v == "plugin" else "inproc"


#: set to 1, a Windows home with a library on a share runs its library stages in their
#: runners anyway (the Windows end to end does, to prove that path)
SHARE_RUNNERS_ENV = "MAKTABA_WINDOWS_SHARE_RUNNERS"


#: the library stages the Windows end to end proves in their runners on a share with the
#: worker's default environment (runners_windows_stages_e2e_test.go, a case each with the
#: override off): they read the share through the launcher's broker and write only the
#: thumbnail cache or subtitle files by name. Every other library stage stays in the worker
#: while a library is on a share: those that write the libraries in full (convert, dedup,
#: repair, youtube; their broker serves reads only), and transcribe and second_listen, which
#: run in the per-slot ml runners no end to end has run on a share yet.
SHARE_RUNNER_STAGES = frozenset({"thumb_small", "chapter_thumbs", "subtitle_gen"})


def share_guarded(stage: str) -> bool:
    """On Windows while a library is on a share, ``stage`` runs in the worker: it reads or
    writes the libraries and the end to end has not proven it in its runner there."""
    return touches_library(stage) and stage not in SHARE_RUNNER_STAGES


def touches_library(stage: str) -> bool:
    """The stage's plugin reads or writes the libraries (``files.read`` or ``files.write``
    names ``library`` or a part of it): thumbnails, subtitles, transcription, convert,
    dedup, repair and youtube."""
    fp = firstparty.by_stage(stage)
    files = (fp.trusted.get("files") or {}) if fp is not None else {}
    areas = [str(a) for k in ("read", "write") for a in (files.get(k) or [])]
    return any(a == "library" or a.startswith("library.") for a in areas)


def remote_path(path: str) -> bool:
    """``path`` is on a share: a ``\\\\server\\share`` path, or (on Windows) a drive letter
    mapped to one."""
    from maktaba_plugin_runner.winfiles import is_share

    if is_share(path):
        return True
    if sys.platform != "win32" or len(path) < 2 or path[1] != ":":
        return False
    import ctypes

    windll = getattr(ctypes, "windll", None)
    if windll is None:
        return False
    drive_remote = 4
    return bool(windll.kernel32.GetDriveTypeW(path[:2] + "\\") == drive_remote)


#: whether a library of this home has a root on a share, kept for a minute
_SHARE_LIBRARY: list[tuple[float, bool]] = []


async def share_library(db: Any) -> bool:
    """A library of this home has a root on a share (unknown: True, so the job runs in the
    worker)."""
    from ..engine.failure_policy import _roots
    from ..engine.paths import to_local

    now = time.monotonic()
    if _SHARE_LIBRARY and now - _SHARE_LIBRARY[-1][0] < _ROLE_TTL:
        return _SHARE_LIBRARY[-1][1]
    try:
        rows = await db.fetch("SELECT roots FROM libraries")
        found = any(remote_path(to_local(root)) for r in rows for root in _roots(r["roots"]))
    except Exception:  # noqa: BLE001 - unknown: the worker, which reaches every share
        found = True
    _SHARE_LIBRARY[:] = [(now, found)]
    return found


async def choose(db: Any, stage: str) -> ImplChoice:
    """Where this job of ``stage`` runs on this machine."""
    if firstparty.by_stage(stage) is None:
        return ImplChoice("inproc")
    if getattr(db, "dialect", "") != "postgres":
        # the plugin API and its per-plugin roles are Postgres only (story 54.36 §4 (b))
        return ImplChoice("inproc", "sqlite")
    if await stage_impl(db, stage) != "plugin":
        return ImplChoice("inproc")
    if (
        sys.platform == "win32"
        and share_guarded(stage)
        and os.environ.get(SHARE_RUNNERS_ENV) != "1"
        and await share_library(db)
    ):
        # a runner reaches a library on a share only through its launcher's broker, and
        # v0.3.105 showed a look there answered as a missing file (a small thumbnail done
        # with none): while a library is on a share, a library stage the Windows end to end
        # has not proven in its runner there runs in the worker, which reaches every share
        # (MAKTABA_WINDOWS_SHARE_RUNNERS=1 asks the runners anyway)
        return ImplChoice("inproc", "windows_share_library")
    ok, _ = await serving(stage)
    if not ok:
        return ImplChoice("inproc", "runner_not_serving_here")
    if not await role_usable(db, stage):
        return ImplChoice("inproc", "role_unusable")
    if files_stage(stage):
        want = _AREAS_WRITTEN[-1] if _AREAS_WRITTEN else ""
        if stage in AREAS_FIRST_STAGES:
            want = await _areas_now(db) or want
        group = firstparty.runner_instance(stage) or ""
        h = await hello(group)
        if not want or (h or {}).get("areas") != want:
            # the runner's sandbox is from other folders than this machine's now (a library
            # was added): this job runs here while the runner restarts on the new areas
            return ImplChoice("inproc", "runner_areas_stale")
    return ImplChoice("plugin")


# role -> (checked at, usable): a home whose migrations could not make or grant the
# plugin's role (no right to create roles; a role another database's owner made on a
# shared Postgres) runs the stage in-process; checked again every minute, so a later
# migration run that grants it is picked up.
_ROLE_OK: dict[str, tuple[float, bool]] = {}
_ROLE_TTL = 60.0


def plugin_role(plugin_id: str) -> str:
    """The Postgres role of a first-party plugin: ``maktaba_fp_<id without tv.maktaba.>``."""
    return "maktaba_fp_" + plugin_id.removeprefix("tv.maktaba.").replace("-", "_").replace(".", "_")


async def role_usable(db: Any, stage: str) -> bool:
    """Whether this machine's login may SET ROLE to the stage's plugin role (the API that
    runs the plugin's statements logs in as the same role as this worker)."""
    fp = firstparty.by_stage(stage)
    if fp is None:
        return False
    return await role_usable_for(db, fp.id)


async def role_usable_for(db: Any, plugin_id: str) -> bool:
    """Whether this machine's login may SET ROLE to a plugin's role, by the plugin's id
    (the core's data delete, story 62.05, runs a plugin's statements with no stage of it)."""
    role = plugin_role(plugin_id)
    now = time.monotonic()
    hit = _ROLE_OK.get(role)
    if hit is not None and now - hit[0] < _ROLE_TTL:
        return hit[1]
    try:
        ok = bool(
            await db.fetchval(
                "SELECT to_regrole($1::text) IS NOT NULL"
                " AND pg_has_role(current_user, $1::text, 'MEMBER')",
                role,
            )
        )
    except Exception:  # noqa: BLE001 - an unreadable answer is "not usable", never a failure
        ok = False
    _ROLE_OK[role] = (now, ok)
    return ok


# --- the wire format of a job and its result ---------------------------------------------


def job_to_wire(job: Any) -> dict[str, Any]:
    return {f.name: encode_any(getattr(job, f.name)) for f in dataclasses.fields(job)}


def job_from_wire(d: dict[str, Any]) -> Any:
    from ..db.jobs import Job

    names = {f.name for f in dataclasses.fields(Job)}
    return Job(**{k: decode_any(v) for k, v in d.items() if k in names})


def encode_any(v: Any) -> Any:
    if isinstance(v, dict):
        return {"$t": "map", "v": json.dumps({k: encode_any(x) for k, x in v.items()})}
    if isinstance(v, list | tuple):
        return [encode_any(x) for x in v]
    return encode(v)


def decode_any(v: Any) -> Any:
    if isinstance(v, dict) and v.get("$t") == "map":
        return {k: decode_any(x) for k, x in json.loads(v["v"]).items()}
    if isinstance(v, list):
        return [decode_any(x) for x in v]
    return decode(v)


def result_to_wire(r: StageResult) -> dict[str, Any]:
    return {
        "output_hash": r.output_hash,
        "outcome": r.outcome,
        "changed_subjects": [[k, str(i)] for k, i in r.changed_subjects],
        "requests": [
            {
                "stage": q.stage,
                "subject_kind": q.subject_kind,
                "subject_id": str(q.subject_id),
                "reason": q.reason,
                "payload": encode_any(q.payload) if q.payload is not None else None,
                "priority": q.priority,
            }
            for q in r.requests
        ],
        "summary": encode_any(r.summary),
        "log": [[lv, msg, encode_any(data)] for lv, msg, data in r.log],
        "input_hash": r.input_hash,
    }


def result_from_wire(d: dict[str, Any]) -> StageResult:
    return StageResult(
        output_hash=str(d["output_hash"]),
        outcome=d.get("outcome"),
        changed_subjects=tuple((str(k), UUID(i)) for k, i in d.get("changed_subjects") or []),  # type: ignore[misc]
        requests=tuple(
            Request(
                stage=q["stage"],
                subject_kind=q["subject_kind"],
                subject_id=UUID(q["subject_id"]),
                reason=q["reason"],
                payload=decode_any(q["payload"]) if q.get("payload") is not None else None,
                priority=q.get("priority"),
            )
            for q in d.get("requests") or []
        ),
        summary=decode_any(d.get("summary") or {"$t": "map", "v": "{}"}),
        log=tuple((lv, msg, decode_any(data)) for lv, msg, data in d.get("log") or []),
        input_hash=d.get("input_hash"),
    )


def failure_to_wire(exc: BaseException) -> dict[str, Any]:
    """An exception the stage's code raised, so the worker raises the same one."""
    if isinstance(exc, StageFailure):
        return {
            "status": "failure",
            "kind": exc.kind,
            "message": exc.message,
            "retryable": exc.retryable,
        }
    if isinstance(exc, JobDeferred):
        return {"status": "deferred", "reason": exc.reason, "retry_after_sec": exc.retry_after_sec}
    if isinstance(exc, JobCancelled):
        return {"status": "cancelled", "message": str(exc)}
    if isinstance(exc, JobPaused):
        return {"status": "paused", "message": str(exc)}
    if isinstance(exc, GraphViolation):
        return {"status": "graph_violation", "message": str(exc)}
    return {"status": "error", "error_type": type(exc).__name__, "message": str(exc)}


_ERRORS: dict[str, type[Exception]] = {}


def raise_failure(d: dict[str, Any]) -> None:
    st = d.get("status")
    if st == "failure":
        raise StageFailure(str(d["kind"]), str(d["message"]), retryable=bool(d["retryable"]))
    if st == "deferred":
        raise JobDeferred(str(d["reason"]), float(d["retry_after_sec"]))
    if st == "cancelled":
        raise JobCancelled(str(d.get("message") or "cancelled"))
    if st == "paused":
        raise JobPaused(str(d.get("message") or "paused"))
    if st == "graph_violation":
        raise GraphViolation(str(d["message"]))
    if st == "unregistered":
        raise Unregistered(str(d.get("message") or ""))
    if st == "sandbox_refused":
        raise SandboxRefused(str(d.get("message") or ""))
    if st == "refused":
        code = str(d.get("code") or "plugin_capability")
        # plugin_tx: the transaction the job had open is not known any more (the API
        # restarted, or it sat idle too long): another try begins its own. Any other refusal
        # is taken as final, as before. A refusal always says something: one with no reason
        # (from an older runner) says so, in place of an empty message
        message = str(d.get("message") or "").strip() or (
            f"the plugin API refused one of the job's calls ({code}) and gave no reason"
        )
        raise StageFailure(code, message, retryable=code == "plugin_tx")
    # any other exception: one of the same class name and message, so the failure's kind
    # and cause are the in-process handler's (run.py names a failure by its class)
    name = str(d.get("error_type") or "Exception")
    cls = _ERRORS.get(name)
    if cls is None:
        cls = type(name, (Exception,), {})
        _ERRORS[name] = cls
    raise cls(str(d.get("message") or ""))


# --- one job in the runner -------------------------------------------------------------


def _api_url() -> str:
    return (os.environ.get("MAKTABA_API_URL") or "http://127.0.0.1:8080").rstrip("/")


async def _mint(job_id: int) -> dict[str, Any]:
    from .dispatch import _api

    try:
        status, body = await asyncio.to_thread(
            _api, "POST", "/internal/plugins/invocations", {"job_id": job_id}
        )
    except OSError as exc:
        raise JobDeferred(f"plugin_api_unavailable: {exc}", 30) from None
    if status != 200:
        raise JobDeferred(f"plugin_held: {body.get('code', status)}", 60)
    return body


async def _end(invocation_id: str) -> None:
    from .dispatch import _api

    with contextlib.suppress(Exception):
        await asyncio.to_thread(_api, "DELETE", f"/internal/plugins/invocations/{invocation_id}")


#: the token ends in flight (kept so a task is not collected before it ran)
_ENDING: set[asyncio.Future[None]] = set()

EngineHandler = Callable[[str, dict[str, Any]], Awaitable[Any]]


def engine_handler(db: Any, ctx: Any, plugin_id: str = "") -> EngineHandler:
    """What the runner may ask of the worker while one job runs: the job's own progress,
    log, events and cancel flag, written by the worker with its own database. An event is
    published only when its kind, size, payload, topic and ids pass
    :func:`.publish_rules.check_publish`."""
    from ..engine import events
    from .publish_rules import check_publish

    async def handle(op: str, a: dict[str, Any]) -> Any:
        if op == "progress":
            await ctx.progress(
                str(a["step"]),
                int(a["done"]),
                int(a["total"]),
                a.get("message"),
                steps=a.get("steps"),
                force=bool(a.get("force")),
            )
            return None
        if op == "log":
            await ctx.log(str(a["level"]), str(a["message"]), decode_any(a.get("data")))
            return None
        if op == "check_cancel":
            try:
                await ctx.check_cancel()
            except JobCancelled:
                return True
            return False
        if op == "check_stop":
            try:
                await ctx.check_stop()
            except JobCancelled:
                return "cancel"
            except JobPaused:
                return "pause"
            return None
        if op == "log_event":
            kw = _own_job_event(ctx, {k: decode_any(v) for k, v in a.items()})
            await events.log_event(db, **kw)
            return None
        if op == "publish":
            kind = a.get("type")
            try:
                payload = decode_any(a.get("payload"))
            except Exception:  # noqa: BLE001 - an undecodable payload is refused as a schema
                payload = None  # mismatch (and logged) like any other
            check_publish(plugin_id or str(ctx.job.stage), kind, payload, ctx.job)
            await events.publish(db, str(kind), payload)
            return None
        if op == "job_ref":
            ref = await events.job_ref(db, _own_job_id(ctx, a.get("job_id")))
            return encode_any(ref) if ref is not None else None
        if op == "review_digest":
            ctx.review_digests.append(str(a["digest"]))
            return None
        if op == "enqueue":
            return await _relayed_enqueue(db, ctx, {k: decode_any(v) for k, v in a.items()})
        if op == "dedup_uncovered":
            from ..library_mgmt.dedup_merge import uncovered_foreign_keys

            return [list(x) for x in await uncovered_foreign_keys(db)]
        if op == "unsupersede":
            return await _relayed_unsupersede(db, ctx, {k: decode_any(v) for k, v in a.items()})
        if op == "dedup_commit":
            return await _relayed_dedup_commit(db, ctx, {k: decode_any(v) for k, v in a.items()})
        if op == "tv_source_ids":
            from ..channels.repo import SqlRepo

            # Only the catalog stages which build a TV generation may ask for
            # membership. No query text or private catalog metadata crosses the relay.
            if ctx.job.subject.kind != "catalog" or (plugin_id, ctx.job.stage) not in {
                ("tv.maktaba.livetv", "write_channels"),
                ("tv.maktaba.livetv-slots", "tv_stage"),
                ("tv.maktaba.livetv-slots", "tv_rollback"),
            }:
                raise EnqueueRefused("plugin_scope: TV sources require a catalog schedule job")
            items = await SqlRepo(db).catalog_source(str(a["kind"]), str(a["ref_id"]))
            return None if items is None else [str(item.video_id) for item in items]
        if op in ("tv_commit", "tv_rollback"):
            return await _relayed_tv(db, ctx, op)
        if op == "advance":
            return await _relayed_advance(db, ctx, a)
        if op == "requeue_failed":
            return await _relayed_requeue_failed(db, ctx, a)
        if op == "cancel_backfill":
            return await _relayed_cancel_backfill(db, ctx, a)
        if op == "storage_canonicalize":
            return await _relayed_storage_canonicalize(db, ctx)
        if op == "service_request":
            return await _relayed_service(ctx, a)
        raise ValueError(f"engine op {op!r}")

    return handle


def _entry_for(stage: str, kind: str) -> bool:
    """Whether ``stage`` is where the graph starts a new subject of ``kind`` (``probe`` for a
    video): a stage that makes one (a download) starts its pipeline."""
    from ..db.jobs import Stage
    from ..engine.graph import GRAPH

    if kind == "video" and stage == Stage.PROBE:
        return True  # where the scanner starts a new file (scanner/store.py)
    return any(s.name == stage and kind in (s.entry_for or ()) for s in GRAPH)


def _neighbours(a: str, b: str) -> bool:
    """Whether an edge of the graph joins the two stages, either way (``dedup_scan`` queues
    ``convert_mp4``, whose edge leads to it, for a video never planned for conversion)."""
    from ..engine.graph import GRAPH

    for s in GRAPH:
        for e in s.edges:
            if (s.name, e.to) in ((a, b), (b, a)):
                return True
    return False


class EnqueueRefused(Exception):
    """A plugin asked to queue what its stage may not (story 54.32: the plugin's scope)."""


async def _relayed_enqueue(
    db: Any, ctx: Any, a: dict[str, Any], *, hold: bool = True
) -> dict[str, Any]:
    """A job a plugin's stage queues, as the worker enqueues it: only the stage itself or a
    stage it may request (``may_request``), and only for a subject of the job's library (a
    video of it, or the library)."""
    from uuid import UUID

    from ..engine.enqueue import enqueue_job
    from ..engine.sql import uid

    job, sdef = ctx.job, ctx.stage
    stage = str(a["stage"])
    kind, subject = str(a["subject_kind"]), str(a["subject_id"])
    if (
        stage != sdef.name
        and stage not in (sdef.may_request or ())
        and not _neighbours(sdef.name, stage)
        and not _entry_for(stage, kind)
    ):
        raise EnqueueRefused(f"plugin_scope: {sdef.name} may not queue {stage}")
    lib = getattr(job, "library_id", None)
    if lib is None:
        raise EnqueueRefused("plugin_scope: this job has no library")
    if kind == "library":
        ok = str(lib) == str(UUID(subject))
    elif kind == "video":
        owner = await db.fetchval("SELECT library_id FROM videos WHERE id = $1", uid(subject))
        if owner is None and hold:
            # a video this job made in its own transaction, which this worker cannot see yet
            # (a download): queued, after the same checks, once the job's writes are committed
            held = getattr(ctx, "held_enqueues", None)
            if held is None:
                held = []
                ctx.held_enqueues = held
            held.append(dict(a))
            return {"job_id": None, "outcome": "held"}
        ok = owner is not None and str(owner) == str(lib)
    else:
        ok = False
    if not ok:
        raise EnqueueRefused(f"plugin_scope: {kind} {subject} is not of this job's library")
    res = await enqueue_job(
        db,
        subject_kind=kind,
        subject_id=subject,
        stage=stage,
        priority=a.get("priority"),
        force=bool(a.get("force")),
        force_cascade=bool(a.get("force_cascade")),
        reason=a.get("reason"),
        triggered_by=a.get("triggered_by"),
        payload=a.get("payload"),
        max_attempts=a.get("max_attempts"),
    )
    return {"job_id": res.job_id, "outcome": res.outcome}


async def _relayed_unsupersede(db: Any, ctx: Any, a: dict[str, Any]) -> None:
    """A restored duplicate's video back in its state, by the worker for ``file_restore``:
    only a superseded video of the job's library (the state is checked by the table's own
    constraint)."""
    from ..engine.sql import uid
    from ..library_mgmt.swap import unsupersede

    vid = str(a["video_id"])
    lib = getattr(ctx.job, "library_id", None)
    ok = lib is not None and await db.fetchval(
        "SELECT 1 FROM videos WHERE id = $1 AND library_id = $2 AND state = 'superseded'",
        uid(vid),
        uid(lib),
    )
    if not ok:
        raise EnqueueRefused(f"plugin_scope: video {vid} is not a superseded video of this library")
    await unsupersede(db, vid, str(a["state"]))


#: the TV commits the worker runs for a stage in its runner (story 54.34): the op, the stage
#: that may ask for it, and what tvrelease.for_job runs
_TV_OPS = {"tv_commit": ("tv_swap", "commit"), "tv_rollback": ("tv_rollback", "rollback")}


async def _relayed_tv(db: Any, ctx: Any, op: str) -> dict[str, Any]:
    """A TV change's swap commit or rollback, by the worker for ``tv_swap`` / ``tv_rollback``
    in its runner: only for that stage's job, and only for the change in the job's own
    payload (nothing the plugin sends is used)."""
    from ..tvrelease.for_job import run_for_job

    stage, kind = _TV_OPS[op]
    if ctx.job.stage != stage:
        raise EnqueueRefused(f"plugin_scope: {op} is {stage}'s, not {ctx.job.stage}'s")
    got = await run_for_job(db, kind, int(ctx.job.id), ctx.job.payload)
    return {k: encode_any(v) for k, v in got.items()}


#: the video-state trigger each stage's job may apply (story 54.36): ``advance_after_stage``
#: is the only writer of ``videos.state``, and only the queue engine's process runs it
_ADVANCE_TRIGGERS = {"probe": "probe", "thumbnail": "thumbnail", "extract": "extract"}


async def _relayed_advance(db: Any, ctx: Any, a: dict[str, Any]) -> dict[str, Any]:
    """A video's state transition, by the worker for ``probe``, ``thumbnail`` or ``extract``
    in its runner: only the job's own video, and only its stage's trigger (the outcome is
    checked by the state machine, which refuses a transition it does not have)."""
    from ..domain.states import Trigger
    from ..orchestrator.advance import advance_after_stage

    stage = str(ctx.job.stage)
    trigger = str(a.get("trigger") or "")
    if _ADVANCE_TRIGGERS.get(stage) != trigger:
        raise EnqueueRefused(f"plugin_scope: {stage} may not advance a video by {trigger!r}")
    vid = str(a.get("video_id") or "")
    own = getattr(ctx.job, "video_id", None)
    if own is None or str(own) != vid:
        raise EnqueueRefused(f"plugin_scope: video {vid} is not this {stage} job's")
    state = await advance_after_stage(
        db, own, Trigger(trigger), str(a.get("outcome") or ""), log=_log
    )
    return {"state": state.value}


async def _relayed_requeue_failed(db: Any, ctx: Any, a: dict[str, Any]) -> list[str]:
    """A video's failed stages queued again, by the worker for ``access_check`` (the job's
    own video) or ``scan`` (a missing file of the job's library found again)."""
    from ..engine.requeue import requeue_failed
    from ..engine.sql import uid

    stage = str(ctx.job.stage)
    vid = str(a.get("video_id") or "")
    if stage == "access_check":
        own = getattr(ctx.job, "video_id", None) or ctx.job.subject.id
        ok = str(own) == vid
    elif stage == "scan":
        lib = getattr(ctx.job, "library_id", None) or ctx.job.subject.id
        owner = await db.fetchval("SELECT library_id FROM videos WHERE id = $1", uid(vid))
        ok = owner is not None and str(owner) == str(lib)
    else:
        ok = False
    if not ok:
        raise EnqueueRefused(f"plugin_scope: {stage} may not queue video {vid} again")
    # checked above: the job's own video, or a row of its library, so a valid id
    return await requeue_failed(db, UUID(vid), str(a.get("why") or "requeued"))


async def _relayed_cancel_backfill(db: Any, ctx: Any, a: dict[str, Any]) -> int:
    """A library's ``word_check`` backfill jobs not started yet, cancelled by the worker for
    ``word_check``'s planning job (tv.maktaba.review, story 62.07): only that stage, only on a
    library subject, and only the job's own library."""
    from ..word_review.backfill import cancel_backfill

    job = ctx.job
    lib = str(a.get("library_id") or "")
    own = getattr(job, "library_id", None) or job.subject.id
    ok = (
        str(job.stage) == "word_check"
        and job.subject.kind == "library"
        and _same_id(own, lib)
        and _same_id(job.subject.id, lib)
    )
    if not ok:
        raise EnqueueRefused(f"plugin_scope: {job.stage} may not cancel library {lib}'s jobs")
    return await cancel_backfill(db, UUID(lib))


def _review_frame(stage: str, ctx: Any) -> dict[str, Any]:
    """``review_on`` for a stage whose commit applies the correction rules (Epic 62 story
    62.10): the worker read it from the home's ``components`` row (``engine/run.py``); the
    runner has only its job's frame."""
    from ..components.stages import LIGHT_LISTENER_STAGES, REVIEW_GATED_STAGES

    if stage not in REVIEW_GATED_STAGES:
        return {}
    frame = {"review_on": bool(getattr(ctx, "review_on", True))}
    if stage in LIGHT_LISTENER_STAGES:
        # Epic 54 story 54.55: the light Arabic listener, when the home turned it on
        frame["tinyasr_on"] = bool(getattr(ctx, "tinyasr_on", False))
    return frame


def _path_map_frame(pm: Any) -> dict[str, Any]:
    """The worker's path map for the runner: its entries, and on a resolver the shares
    and character maps too, so the runner maps a converted path (``smb://nas/Movies/...``)
    to this machine's folder and a found file back to the very form the conversion wrote."""
    import dataclasses

    return {
        "path_map": [list(e) for e in getattr(pm, "entries", ())],
        "path_shares": [list(dataclasses.astuple(s)) for s in getattr(pm, "shares", ())],
        "path_char_maps": [list(c) for c in getattr(pm, "char_maps", ())],
    }


async def _relayed_storage_canonicalize(db: Any, ctx: Any) -> dict[str, Any]:
    """The home's path conversion, by the worker for ``storage_canonicalize``'s job: it
    pauses and resumes stages and writes the share map, which a plugin never may; nothing
    the plugin sends is used."""
    from ..sharepath.auto import run_for_job

    if str(ctx.job.stage) != "storage_canonicalize":
        raise EnqueueRefused(f"plugin_scope: storage_canonicalize is not {ctx.job.stage}'s")
    got = await run_for_job(db)
    return {k: encode_any(v) for k, v in got.items()}


async def _relayed_dedup_commit(db: Any, ctx: Any, a: dict[str, Any]) -> dict[str, Any]:
    """A duplicate group's merge, committed by the worker for ``dedup_apply`` in its runner:
    only this job's group (its subject), and only the group's own members."""
    from ..engine.sql import uid
    from ..library_mgmt.dedup_merge import MergeRefused, commit_merge

    gid = str(a["group_id"])
    if str(ctx.job.subject.id) != gid:
        raise EnqueueRefused(f"plugin_scope: group {gid} is not this job's")
    members = {
        str(r["video_id"])
        for r in await db.fetch("SELECT video_id FROM duplicate_members WHERE group_id = $1", gid)
    }
    keeper, losers = str(a["keeper"]), [str(x) for x in a.get("losers") or []]
    if keeper not in members or not set(losers) <= members or keeper in losers:
        raise EnqueueRefused(f"plugin_scope: not the members of group {gid}")
    # the library the losers' rows move to is the keeper's own (README §15.12): compared as
    # uuids, never as text
    owner = await db.fetchval("SELECT library_id FROM videos WHERE id = $1", uid(keeper))
    if owner is None or not _same_id(owner, a.get("keeper_library")):
        raise EnqueueRefused(f"plugin_scope: {a.get('keeper_library')} is not the keeper's library")
    try:
        moved = await commit_merge(
            db,
            gid,
            keeper,
            losers,
            keeper_library=str(a["keeper_library"]),
            decided_by=a.get("decided_by"),
        )
    except MergeRefused as exc:
        return {"refused": [list(x) for x in exc.uncovered]}
    return {"moved": moved}


def _same_id(a: Any, b: Any) -> bool:
    """Two ids name one row: read as uuids when both are (any form Postgres takes), else
    as text; None only matches None."""
    from uuid import UUID

    if a is None or b is None:
        return a is None and b is None
    try:
        return UUID(str(a)) == UUID(str(b))
    except ValueError:
        return str(a) == str(b)


def _own_job_event(ctx: Any, kw: dict[str, Any]) -> dict[str, Any]:
    """A job event a plugin's job logs through the worker (README §15.12): only of its own
    job, subject, library and stage, written with the job's own values."""
    job = ctx.job
    own = {
        "job_id": int(job.id),
        "subject_kind": str(job.subject_kind),
        "subject_id": job.subject.id,
        "library_id": job.library_id,
        "stage": str(job.stage),
    }
    for k in ("subject_id", "library_id"):
        if not _same_id(kw.get(k), own[k]):
            raise EnqueueRefused(f"plugin_scope: {k} {kw.get(k)} is not this job's")
    for k in ("job_id", "subject_kind", "stage"):
        if str(kw.get(k)) != str(own[k]):
            raise EnqueueRefused(f"plugin_scope: {k} {kw.get(k)} is not this job's")
    return {**kw, **own}


def _own_job_id(ctx: Any, job_id: Any) -> int:
    """The job a plugin's job reads through the worker (``job_ref``, README §15.12): its own
    only; another job's state, subject and library are not its to read."""
    own = int(ctx.job.id)
    try:
        asked = int(job_id)
    except (TypeError, ValueError):
        raise EnqueueRefused(f"plugin_scope: job {job_id!r} is not this job's") from None
    if asked != own:
        raise EnqueueRefused(f"plugin_scope: job {asked} is not this job's")
    return own


def _services_of(stage: str) -> tuple[str, ...]:
    p = firstparty.by_stage(stage)
    return tuple(str(s) for s in (p.trusted.get("service") or ())) if p is not None else ()


def _service_frame(stage: str, ctx: Any) -> dict[str, Any]:
    """What a plugin's job gets for the services it reaches (story 54.35): the extensions'
    settings with no secret and no service address, and ``service_via``: ``api`` on the home
    (the plugin API's door), ``worker`` on a joined machine (this worker's channel to the
    home's door, as for its own Plex calls)."""
    from .. import relay
    from .service import holds_secret, plugin_settings

    services = _services_of(stage)
    if not services:
        return {}  # no service: the job gets no extension settings, as before
    settings = getattr(ctx, "settings", None) or {}
    # only a service with a secret is relayed (a machine without it asks the home's door)
    via = (
        "worker"
        if any(relay.relayed(settings.get(s, {})) for s in services if holds_secret(s))
        else "api"
    )
    return {"extension_settings": plugin_settings(settings, services), "service_via": via}


async def _relayed_service(ctx: Any, a: dict[str, Any]) -> dict[str, Any]:
    """A plugin's service call on a joined machine (story 54.35): through this worker's
    channel to the home's door, which checks it against the allow-list and adds the secret.
    Only a service the stage's plugin lists."""
    import base64

    from .. import relay

    service = str(a.get("service") or "")
    if service not in _services_of(str(ctx.job.stage)):
        raise EnqueueRefused(f"plugin_capability: {ctx.job.stage} does not reach {service}")
    t = relay.RelayTransport(service)
    headers = {
        "Accept": str(a.get("accept") or ""),
        "Content-Type": str(a.get("content_type") or ""),
    }
    status, data = await asyncio.to_thread(
        t.request,
        str(a.get("method") or "GET"),
        relay.RELAY_BASE + service + str(a.get("target") or "/"),
        {k: v for k, v in headers.items() if v},
        base64.b64decode(str(a.get("body") or "")) or None,
        float(a.get("timeout_ms") or 30000) / 1000.0,
    )
    return {"status": int(status), "body": base64.b64encode(data).decode()}


def _plan_exporter_names() -> list[str]:
    """The plan exporters the worker's extensions registered (story 54.34): a runner loads
    no extension, so it resolves these names itself (schedule.plan_inputs)."""
    from ..schedule.plan_inputs import plan_exporters

    return sorted(plan_exporters())


async def run_native(db: Any, job: Any, ctx: Any, *, connect: Any = None) -> StageResult:
    """One job of a first-party stage in its runner (``impl = 'plugin'``)."""
    stage = job.stage
    group = firstparty.runner_instance(stage)
    entry = firstparty.impl_entry(stage)
    if group is None or entry is None:
        raise StageFailure("plugin_failed", f"{stage} is not a first-party stage", retryable=False)
    minted = await _mint(int(job.id))
    handle = engine_handler(db, ctx, str(minted.get("plugin_id") or ""))
    try:
        opener = connect or (lambda: open_runner(group))
        try:
            r, w = await opener()
        except OSError as exc:
            raise JobDeferred(f"plugin_runner_unavailable: {exc}", 30) from None
        try:
            await write_frame(
                w,
                {
                    "type": "run",
                    "stage": stage,
                    "entry": entry,
                    "plugin_id": minted["plugin_id"],
                    "invocation_id": minted["invocation_id"],
                    "token": minted["token"],
                    "job": job_to_wire(job),
                    "write_mode": getattr(ctx, "write_mode", "auto"),
                    "plan_exporters": _plan_exporter_names(),
                    # story 54.35: the extensions' settings without secrets or a service's
                    # address, and which way the job's service calls go
                    **_service_frame(stage, ctx),
                    # story 62.10: the home's review state, for the commit's correction rules
                    **_review_frame(stage, ctx),
                    **_path_map_frame(getattr(ctx, "path_map", None)),
                },
            )
            while True:
                try:
                    msg = await read_frame(r)
                except (asyncio.IncompleteReadError, ConnectionError) as exc:
                    # the runner died mid-job: back to the queue, no attempt spent (§4.9)
                    raise JobDeferred(f"plugin_runner_lost: {exc}", 10) from None
                kind = msg.get("type")
                if kind == "engine":
                    try:
                        value = await handle(str(msg["op"]), msg.get("args") or {})
                        reply = {"type": "engine_reply", "id": msg["id"], "value": value}
                    except Exception as exc:  # noqa: BLE001 - the runner's code sees the error
                        reply = {"type": "engine_reply", "id": msg["id"], "error": str(exc)}
                    await write_frame(w, reply)
                    continue
                if kind == "result":
                    if msg.get("status") == "ok":
                        result = result_from_wire(msg["result"])
                        # the job's own writes are committed now: what it queued for a video
                        # it made (not yet visible to this worker then) is checked and queued
                        for held in getattr(ctx, "held_enqueues", ()):
                            await _relayed_enqueue(db, ctx, held, hold=False)
                        return result
                    raise_failure(msg)
                raise StageFailure("plugin_failed", f"runner sent {kind!r}", retryable=True)
        except asyncio.CancelledError:
            with contextlib.suppress(Exception):
                await write_frame(w, {"type": "cancel"})
            raise
        finally:
            w.close()
    finally:
        # the token ends on its own when the job is done; nothing waits for the answer
        _ENDING.add(t := asyncio.ensure_future(_end(str(minted["invocation_id"]))))
        t.add_done_callback(_ENDING.discard)


# --- fingerprints through the fp runner (story 54.23 §4) ---------------------------------

_FP_TOKENS: dict[str, tuple[float, str]] = {}
#: a fingerprint token is minted for hours; renewed well before it ends
FP_TOKEN_TTL = 3600.0


async def _fp_token(plugin_id: str) -> str:
    from .dispatch import _api

    hit = _FP_TOKENS.get(plugin_id)
    now = time.monotonic()
    if hit is not None and now - hit[0] < FP_TOKEN_TTL:
        return hit[1]
    status, body = await asyncio.to_thread(
        _api,
        "POST",
        "/internal/plugins/invocations",
        {"plugin_id": plugin_id, "purpose": "fingerprints"},
    )
    if status != 200:
        raise ConnectionError(f"fingerprint token: {body.get('code', status)}")
    _FP_TOKENS[plugin_id] = (now, str(body["token"]))
    return str(body["token"])


async def fingerprints(
    stage: str, kind: str, subjects: list[Any], *, group: str = "fp"
) -> list[str | None]:
    """The stage's input or output fingerprints of ``subjects``, in one batch, from the
    runner that serves fingerprints (read statements only). Raises ``ConnectionError``
    when it does not answer; the caller then computes them in-process."""
    p = firstparty.by_stage(stage)
    if p is None:
        raise KeyError(stage)
    token = await _fp_token(p.id)
    r, w = await open_runner(group)
    try:
        await write_frame(
            w,
            {
                "type": "fingerprints",
                "stage": stage,
                "kind": kind,
                "token": token,
                "plan_exporters": _plan_exporter_names(),
                "subjects": [
                    [s.kind, str(s.id), str(s.library_id) if s.library_id else None]
                    for s in subjects
                ],
            },
        )
        msg = await read_frame(r)
    finally:
        w.close()
    if msg.get("type") != "fingerprints":
        if msg.get("status") == "unregistered":
            raise Unregistered(str(msg.get("message") or ""))
        raise ConnectionError(str(msg.get("message") or "fingerprints refused"))
    return [None if h is None else str(h) for h in msg.get("hashes") or []]


def fingerprint_fn(stage: str, kind: str, inproc: Any) -> Any:
    """The input (or output) fingerprint function of a plugin stage: the fp runner's when it
    answers, else the in-process one (a machine without it, a refusal)."""
    if inproc is None:
        return None

    async def fn(db: Any, subject: Any) -> Any:
        try:
            (h,) = await fingerprints(stage, kind, [subject])
            return h
        except (
            OSError,
            ConnectionError,
            asyncio.IncompleteReadError,  # a runner that closed without an answer
            Unregistered,
            ValueError,
            KeyError,
        ) as exc:
            _log.info("plugin_fingerprint_inproc", stage=stage, why=str(exc)[:200])
            count_fallback(stage, "fingerprint_inproc")
            return await inproc(db, subject)

    return fn


# --- the runners' file areas (story 54.23 §3) --------------------------------------------

AREAS_FILE = "areas.json"


async def areas_doc(db: Any, path_map: Any = None) -> dict[str, str]:
    """This machine's folders of each ``[trusted]`` file area, as the worker sees them: the
    library roots through this machine's share-path mapping, and the data folders the
    stages' own settings name. A runner applies its sandbox from them."""
    from ..audio.extract import cache_path_for
    from ..engine.stages._review_pages import reviews_dir
    from ..thumbnail import small
    from ..thumbnail.generator import thumbnail_dir_for

    roots: set[str] = set()
    # story 59.03: the write grants resolve per library: a library read-only for Maktaba
    # (libraries.access ro or none) is in no write area (library.write, library.subtitles,
    # trash); a stage that writes it is refused before it runs (engine/library_access.py)
    writable: set[str] = set()
    try:
        rows = await db.fetch("SELECT roots, access FROM libraries")
    except Exception:  # noqa: BLE001 - an older schema: every library writable, as before
        try:
            rows = [
                {**dict(r), "access": None} for r in await db.fetch("SELECT roots FROM libraries")
            ]
        except Exception:  # noqa: BLE001 - a database without libraries: no library area
            rows = []
    for r in rows:
        raw = r["roots"]
        if isinstance(raw, str):
            try:
                raw = json.loads(raw)
            except ValueError:
                raw = [raw]
        for root in raw or ():
            local = path_map.to_local(str(root)) if path_map is not None else str(root)
            real = os.path.realpath(local) if os.path.isabs(local) else local
            roots.add(real)
            if r["access"] not in ("ro", "none"):
                writable.add(real)
    # the cache the thumbnail stages write (maktaba_pipeline.thumbnail.small.ROOT)
    thumbs = _own_folder(str(thumbnail_dir_for("x", root=small.ROOT).parent))
    lib = ";".join(sorted(roots))
    lib_write = ";".join(sorted(writable))
    # library.subtitles is the writable libraries' folders, written only by subtitle names
    return {
        "library": lib,
        "library.write": lib_write,
        "library.subtitles": lib_write,
        # each writable root's trash (library_mgmt.trash.TRASH_DIR)
        "trash": ";".join(f"{r}/.maktaba/trash" for r in sorted(writable)),
        "data.thumbnails": thumbs,
        "models": ";".join(sorted({*_model_folders(), *_pack_folders()})),
        # the packs are read, never written: a group that may write models could otherwise
        # change a program it may start (tool.tinyasr, story 54.55)
        "models.write": ";".join(_model_folders()),
        # the YouTube downloads' work folder (MAKTABA_YT_WORK, else ~/.maktaba/work/yt) and
        # the audio cache extract writes its WAV in (audio.extract.cache_path_for, story 54.36)
        "data.cache": ";".join(
            [
                _own_folder(os.environ.get("MAKTABA_YT_WORK") or "~/.maktaba/work/yt"),
                _own_folder(str(cache_path_for("x").parent)),
            ]
        ),
        # the reports folder (Reports: the channel plan's page, engine.plan_page)
        "data.review": _own_folder(str(reviews_dir())),
        # the channels' art: what an admin uploaded (<data dir>/channel-art, the API's
        # channels.ArtDirName) and the folders the planner's rules name (schedule.tv_channel)
        "data.channels": ";".join(await _channel_art_folders(db)),
    }


def _own_folder(path: str) -> str:
    """One of Maktaba's own data folders (under ``~/.maktaba``, the home folder the worker and
    its runners share, or the folder a setting names), made when missing, by its real path.

    A runner's sandbox grants only folders that exist when it starts: Landlock opens each
    one, and a missing one is no rule. On a fresh install (a container's empty volume, where
    ``HOME`` is the volume) nothing had made ``~/.maktaba/cache`` yet, so the first report or
    thumbnail a runner wrote was refused and the stage fell back to the worker. The worker
    makes the folder before it names it, so every runner's grant follows the folder the
    stages really write, wherever ``HOME`` puts it, on every system. Only Maktaba's own
    folders are made here; a library's folders are never created or written by this."""
    full = os.path.expanduser(path)
    with contextlib.suppress(OSError):  # a read-only home: the grant is for what exists
        os.makedirs(full, exist_ok=True)
    return os.path.realpath(full)


async def _channel_art_folders(db: Any) -> list[str]:
    from ..rules import read as read_rules

    out: set[str] = set()
    data = (os.environ.get("MAKTABA_DATA_DIR") or "").strip()
    if data:
        out.add(os.path.join(data, "channel-art"))
    try:
        cfg = (await read_rules(db, "planner"))[0]
    except Exception:  # noqa: BLE001 - no rules table yet: only the uploads
        cfg = None
    for key in ("dz_logo_dir", "dz_watermark_dir"):
        if folder := str(getattr(cfg, key, "") or "").strip():
            out.add(folder)
    if wm := str(getattr(cfg, "dz_watermark_file", "") or "").strip():
        out.add(os.path.dirname(wm))
    return sorted(os.path.realpath(os.path.expanduser(x)) for x in out if x)


def _pack_folders() -> list[str]:
    """The packs' folders under ``MAKTABA_COMPONENTS_DIR`` a runner reads: the language packs
    (``runtime.lang`` and each ``lang.*``: their dictionaries and data), which ``word_check``
    reads in tv.maktaba.review's runner (story 62.07), and the light Arabic listener
    (``tool.tinyasr``: its program and models), which ``transcribe`` and ``second_listen``
    run (story 54.55). Only
    those that exist, each with the version in use: a pack installed or updated later changes
    the areas, and the runner starts again on them."""
    from ..components import packs as component_packs

    root = component_packs.root()
    if root is None or not root.is_dir():
        return []
    out: list[str] = []
    for d in sorted(root.iterdir()):
        if d.is_dir() and (
            d.name in ("runtime.lang", "tool.tinyasr") or d.name.startswith("lang.")
        ):
            out.append(os.path.realpath(d))
            if (used := component_packs.pack_dir(d.name, root)) is not None:
                out.append(os.path.realpath(used))
    return out


def _packs_mark() -> str:
    """Which folders the packs in use are, beyond their paths: a pack removed and installed
    again at the same version has the same path, but a sandbox built before still holds the
    old folder and refuses the new program."""
    out: list[str] = []
    for d in _pack_folders():
        with contextlib.suppress(OSError):
            st = os.stat(d)
            out.append(f"{d}={st.st_ino}")
    return ";".join(out)


def _model_folders() -> list[str]:
    """Where this machine's models are kept and fetched to: the Hugging Face cache
    (``HF_HOME``, else its default), CAMeL Tools' data, the model cache root and the share's
    models folder. Not the packs (:func:`_pack_folders`), which only the installer writes."""
    env = os.environ
    hf = env.get("HF_HOME") or os.path.join(
        env.get("XDG_CACHE_HOME") or os.path.expanduser("~/.cache"), "huggingface"
    )
    out = {hf}
    for k in ("CAMELTOOLS_DATA", "MAKTABA_MODEL_CACHE_DIR", "MAKTABA_MODELS_DIR"):
        if (env.get(k) or "").strip():
            out.add(env[k].strip())
    return sorted(os.path.realpath(os.path.expanduser(x)) for x in out)


def areas_digest(doc: dict[str, str]) -> str:
    import hashlib

    return hashlib.sha256(json.dumps(doc, sort_keys=True).encode()).hexdigest()[:16]


_AREAS_WRITTEN: list[str] = []


async def write_areas(db: Any, path_map: Any = None) -> str:
    """Write the areas for the runners (``<runner dir>/areas.json``) when they changed; a
    runner that started with others restarts itself (story 54.23 §3). Answers the digest."""
    from maktaba_plugin_runner import runner_dir

    doc = await areas_doc(db, path_map)
    digest = areas_digest({**doc, "packs": _packs_mark()})
    if _AREAS_WRITTEN and _AREAS_WRITTEN[-1] == digest:
        return digest
    d = runner_dir()
    with contextlib.suppress(OSError):
        d.mkdir(parents=True, exist_ok=True)
        tmp = d / (AREAS_FILE + ".tmp")
        tmp.write_text(json.dumps({"digest": digest, "areas": doc}, sort_keys=True))
        os.replace(tmp, d / AREAS_FILE)
        _AREAS_WRITTEN.append(digest)
    return digest


#: the stages whose job is often the first of a library just made or whose folders just
#: changed: the scan. The areas are written afresh before one is placed (else only at the
#: worker's 30 s refresh), so a scan asked right after a library is added runs in the worker
#: while the runner restarts with the new root; it reached the runner first and walked
#: nothing (its sandbox had no grant for the root yet). One read of the libraries per scan.
AREAS_FIRST_STAGES = frozenset({"scan"})


async def _areas_now(db: Any) -> str:
    """The areas' digest from the libraries as they are now, written for the runners when
    it changed (``write_areas``); "" when they could not be read (the last written stands)."""
    from ..engine.paths import active_path_map

    try:
        return await write_areas(db, active_path_map())
    except Exception:  # noqa: BLE001 - the areas of the last refresh
        _log.warning("plugin_runner_areas_failed", exc_info=True)
        return ""


def files_stage(stage: str) -> bool:
    """Whether a first-party stage reads or writes files (its runner must have this
    machine's current areas to serve it)."""
    p = firstparty.by_stage(stage)
    files = (p.trusted.get("files") or {}) if p is not None else {}
    return bool(files.get("read") or files.get("write"))
