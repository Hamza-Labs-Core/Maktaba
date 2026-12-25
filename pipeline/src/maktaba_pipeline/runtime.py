"""Pipeline daemon runtime.

Glues together the connection wrapper, claim loop, heartbeat, reaper,
and per-stage dispatch. ``python -m maktaba_pipeline run`` lands here
via :mod:`maktaba_pipeline.__main__`.

The connection wrapper is a thin facade satisfying
:class:`maktaba_pipeline.db.jobs.DBConn` for both Postgres
(``asyncpg``) and SQLite (``aiosqlite``). The full Story 1.5 wrapper
adds connection pooling, automatic reconnect, and a typed
transaction context manager; this module ships the minimum the
worker loop actually needs.

The stage dispatch table maps a :class:`~maktaba_pipeline.db.jobs.Stage`
to an awaitable handler ``(db, job) -> None``. Each handler is
responsible for: (a) doing the real work via the underlying Epic 1–6
modules, (b) committing its DB writes inside a transaction, and (c)
flipping the job to ``done`` / ``failed`` via the
:mod:`maktaba_pipeline.db.jobs_state` helpers. The built-in handlers
ship as no-op shims that log the dispatch and mark the job ``done`` —
the real per-stage business logic plugs in by importing the relevant
module (Epic 2's ``audio.probe.commit_probe``, Epic 3's STT registry,
Epic 4's ``subtitle.generator``, etc.) and registering a richer
handler before :func:`run` is called.
"""

from __future__ import annotations

import asyncio
import contextlib
import contextvars
import os
import re
import threading
from collections.abc import AsyncIterator, Awaitable, Callable, Coroutine, Mapping, Sequence
from dataclasses import dataclass, field
from typing import Any
from uuid import UUID

from . import __version__
from .audio.extract import run_audio_cache_sweep
from .channels.pass_ import run_topup_loop
from .cluster import exitcodes
from .cluster.agent import enabled as cluster_agent_enabled
from .cluster.capabilities import capabilities
from .cluster.node import WorkerAgent, home_unreachable, stop_jobs_after
from .cluster.stages import StageSelector, refresh_stages, select_stages
from .components.runner import ComponentRunner, instance_part
from .components.store import HOME
from .db.jobs import DBConn, Job, Stage
from .db.jobs_state import StageError, mark_done, mark_failed_or_retry
from .db.pgtls import connect_args
from .engine.dispatch import EngineRuntime, dispatch_job
from .engine.graph import StageDef
from .engine.health import run_network_probes
from .engine.loader import build_full_graph, register_extension_impls
from .engine.paths import PathMap, set_active_path_map
from .engine.prune import run_pruner
from .engine.reconcile import run_reconciler
from .engine.sync import stages_ahead, sync_graph
from .engine.workers import (
    deregister_worker,
    heartbeat_worker,
    register_worker,
    stable_hostname,
)
from .extensions import discover
from .extensions.store import ExtensionState, ensure_rows, load_state
from .log import get_logger
from .log.liveness import Progress, clear_progress, stale_from_env, watch_progress
from .log.tasks import watch as watch_task
from .pipeline.heartbeat import DEFAULT_HEARTBEAT_SEC, heartbeat_for
from .pipeline.reaper import Reaper
from .pipeline.runner import ClaimLoop, WorkerConfig, default_worker_id, install_signal_handlers
from .pipeline.watchdog import Watchdog, database_watch
from .plugins.loader import load_installed as load_plugins

__all__ = [
    "Database",
    "RuntimeConfig",
    "StageHandler",
    "build_default_dispatch",
    "connect",
    "run",
]


_log = get_logger()


StageHandler = Callable[[DBConn, Job], Awaitable[None]]
#: a background writer's loop: runs until the event it is given is set
WriterLoop = Callable[[asyncio.Event], Coroutine[Any, Any, None]]


@dataclass(slots=True)
class RuntimeConfig:
    """Worker daemon configuration.

    Everything is sourced from environment variables or CLI flags by
    the caller; this dataclass is the single in-process source of
    truth once the args are parsed.
    """

    database_url: str
    stages: tuple[Stage | str, ...]
    worker_id: str | None = None
    #: this host's name in the worker registry (default: the machine's hostname)
    host: str | None = None
    #: this host's own path map, ``db_prefix=local_prefix;...`` (see engine/paths.py)
    path_map: str = ""
    #: stages this worker must not serve (for example the audio chain on a host without a GPU)
    exclude_stages: tuple[str, ...] = ()
    #: run through the queue-graph engine (pools, change-driven propagation, extensions)
    engine: bool = True
    #: False (``--no-share``): this worker never touches the media share: no storage
    #: check or path conversion (``start_home``), no foreign-thumbnail repair, no queue
    #: health probes, its cluster files on this machine. The supervisor's index worker
    #: runs so, its stages read only the database and the search index
    share: bool = True
    heartbeat_sec: float = DEFAULT_HEARTBEAT_SEC
    stale_claim_sec: float = 90.0
    reaper_interval_sec: float = 30.0
    claim_poll_sec: float = 1.0
    claim_poll_max_sec: float = 30.0
    #: on shutdown, how long the jobs in flight may take before they are cancelled
    #: (``WorkerConfig.shutdown_drain_sec``; the index worker's is longer)
    shutdown_drain_sec: float = 15.0
    #: Deprecated: per-stage caps were never wired (F10). Concurrency now comes from
    #: ``worker_pools``; kept so existing callers still construct the config.
    stage_concurrency: dict[Stage, int] = field(default_factory=dict)
    #: ``home`` (the home's own workers) or ``node`` (a machine that joined it, Epic 31):
    #: a node never syncs the stage registry, claims no home-only stage and follows its
    #: ``cluster_nodes`` row (revoked, drain, stage switches, path map)
    role: str = "home"
    #: the joined machine's id (role ``node``)
    node_id: str | None = None
    #: how often the served stages are re-evaluated (design section 5)
    stage_refresh_sec: float = 30.0
    #: this process's supervisor instance (``stt-1``, ``index``; "" for the main worker):
    #: its component status rows are part ``pipeline/<instance>`` (Epic 51). Default: from
    #: ``MAKTABA_PIPELINE_INSTANCE``, else ``MAKTABA_STT_SLOT``, else ``index`` for a worker
    #: that leaves the share to the others
    instance: str | None = None


_TX_CONN: contextvars.ContextVar[Any] = contextvars.ContextVar("maktaba_tx_conn", default=None)


#: each worker's pool on the home's Postgres: every program's pools share its
#: max_connections (``MaxConnections`` in cmd/maktaba-server/internal/pgbundle)
PG_POOL_MAX = 10
#: an unused pooled connection closes after this long (asyncpg keeps one for 300 s)
PG_POOL_IDLE_SEC = 60.0
#: how long a statement waits for a pool connection (a free slot, and a new connection
#: when the server ended the old one). Without a bound a pool whose slots never come
#: back made every loop of the worker wait for good, in silence
PG_ACQUIRE_TIMEOUT_SEC = 60.0
#: how long giving a connection back may take (asyncpg resets it, and first waits for the
#: server to acknowledge a statement the caller was cancelled in). Past it the connection
#: is terminated: the server ends its session, and the slot is free
PG_RELEASE_TIMEOUT_SEC = 10.0
#: how long a ROLLBACK may take before the connection is terminated instead
PG_ROLLBACK_TIMEOUT_SEC = 10.0
#: how long a closed SQLite database waits for aiosqlite's worker thread to end
_SQLITE_THREAD_END_SEC = 5.0


class Database:
    """Minimal :class:`DBConn`-compatible facade over asyncpg / aiosqlite.

    Postgres uses an :class:`asyncpg.Pool` so the reaper, claim loop,
    and dispatch can run concurrently without contending on a single
    connection's `_stmt_exclusive_section`. SQLite uses a single
    aiosqlite connection (the driver serializes its own work through
    an executor thread, and aiosqlite doesn't expose a pool primitive).

    Transactions are task-scoped: inside ``async with db.transaction()``
    every ``fetchrow`` / ``fetch`` / ``execute`` of the same task runs on
    the transaction's connection (Postgres) or under the transaction's lock
    (SQLite), and a nested ``transaction()`` opens a savepoint on both
    Postgres and SQLite. Other tasks wait for the SQLite connection, so
    concurrent tasks cannot interleave statements into someone else's
    transaction. SQLite runs in autocommit mode (``isolation_level=None``):
    a statement outside a transaction commits on its own.

    The dialect is inferred from the URL scheme:

    - ``postgres://`` / ``postgresql://`` → asyncpg pool
    - ``sqlite://`` / ``file:`` / ``:memory:`` → aiosqlite (single conn)
    """

    dialect: str
    #: lets ``db/jobs_state`` call into ``engine/hooks`` (error_cause, job_events, follow-ups)
    engine_hooks = True

    def __init__(
        self, *, dialect: str, conn: Any = None, pool: Any = None, dsn: str = "", tls: Any = None
    ) -> None:
        self.dialect = dialect
        self._conn = conn  # sqlite path only
        self._pool = pool  # postgres path only
        self._dsn = dsn  # only used by acquire_listener (postgres only)
        self._tls = tls  # the DSN's TLS (db/pgtls.py), for acquire_listener's connection
        self._lock: asyncio.Lock | None = None  # sqlite only, created lazily on the loop
        self._sp_seq: int = 0  # sqlite only, unique savepoint names for nested transactions

    @classmethod
    async def connect(cls, url: str) -> Database:
        if url.startswith(("postgres://", "postgresql://")):
            asyncpg = _import_asyncpg()
            # TLS as the DSN asks it, never a plain retry when it asks for TLS
            dsn, tls = connect_args(url)
            # min_size=1 keeps a warm connection so the first reaper
            # tick doesn't pay the TCP+TLS+auth round-trip; PG_POOL_MAX
            # is generous for a single pipeline daemon (reaper + claim
            # loop + per-job dispatch peaks at single-digit concurrency).
            pool = await asyncpg.create_pool(
                dsn,
                min_size=1,
                max_size=PG_POOL_MAX,
                max_inactive_connection_lifetime=PG_POOL_IDLE_SEC,
                ssl=tls,
            )
            return cls(dialect="postgres", pool=pool, dsn=dsn, tls=tls)

        aiosqlite = _import_aiosqlite()
        path = _sqlite_path_from_url(url)
        conn = await aiosqlite.connect(path, isolation_level=None)
        conn.row_factory = aiosqlite.Row
        await conn.execute("PRAGMA foreign_keys = ON")
        # other worker processes hold the write lock briefly (a claim is BEGIN IMMEDIATE):
        # wait for it rather than fail with "database is locked" after the 5 s default
        await conn.execute("PRAGMA busy_timeout = 30000")
        return cls(dialect="sqlite", conn=conn)

    def _sqlite_lock(self) -> asyncio.Lock:
        if self._lock is None:
            self._lock = asyncio.Lock()
        return self._lock

    @contextlib.asynccontextmanager
    async def connection(self) -> AsyncIterator[Any]:
        """A pool connection for the block (Postgres), taken and given back within a
        bound.

        asyncpg's own ``async with pool.acquire()`` waits without limit on both ends: for
        a slot, and at the release for the server to acknowledge a statement the caller
        was cancelled in (a timeout, a stopped job). A database that stops answering and
        then drops the connection never sends that acknowledgement, so the task never
        left the block (2026-11-13: the worker's loops ended up waiting there for hours,
        alive and silent). Here the wait for a slot ends in ``TimeoutError`` and a release
        that cannot finish terminates the connection, which frees the slot."""
        conn = await self._pool.acquire(timeout=PG_ACQUIRE_TIMEOUT_SEC)
        try:
            yield conn
        finally:
            await self._give_back(conn)

    async def _give_back(self, conn: Any) -> None:
        try:
            await self._pool.release(conn, timeout=PG_RELEASE_TIMEOUT_SEC)
        except Exception as exc:  # noqa: BLE001 - the block's own outcome stands
            # asyncpg terminated the connection it could not reset (its slot is free);
            # the work done on it was committed or failed on its own account before this
            _terminate(conn)
            _log.warning("pg_connection_dropped_at_release", error=f"{type(exc).__name__}: {exc}")

    @contextlib.asynccontextmanager
    async def transaction(self) -> AsyncIterator[Any]:
        outer = _TX_CONN.get()
        if self.dialect == "postgres":
            if outer is not None:
                async with _pg_transaction(outer):  # savepoint
                    yield outer
                return
            async with self.connection() as conn, _pg_transaction(conn):
                token = _TX_CONN.set(conn)
                try:
                    yield conn
                finally:
                    _TX_CONN.reset(token)
            return
        if outer is not None:
            self._sp_seq += 1
            sp = f"sp_{self._sp_seq}"
            await self._sqlite_savepoint_begin(sp)
            try:
                yield self._conn
            except BaseException:
                await self._sqlite_savepoint_rollback(sp)
                raise
            else:
                await self._sqlite_end(f"RELEASE SAVEPOINT {sp}")
            return
        async with self._sqlite_lock():
            await self._sqlite_begin()
            token = _TX_CONN.set(self._conn)
            try:
                yield self._conn
            except BaseException:
                await self._sqlite_end("ROLLBACK")
                raise
            else:
                await self._sqlite_end("COMMIT")
            finally:
                _TX_CONN.reset(token)

    async def _sqlite_begin(self) -> None:
        """``BEGIN IMMEDIATE``, never leaving the shared connection inside a transaction
        when the caller is cancelled: aiosqlite has already handed the statement to its
        thread, which runs it anyway, and nothing would ever end that transaction (every
        other task's statements would then run inside it, uncommitted). So on a cancel
        wait for the BEGIN and roll it back before the cancel goes on (still under the
        lock: no other statement can get in between)."""
        begin = asyncio.ensure_future(self._conn.execute("BEGIN IMMEDIATE"))
        try:
            await asyncio.shield(begin)
        except asyncio.CancelledError:
            # the BEGIN failed (nothing began) or the connection is closed (nothing is
            # left): nothing to undo, and an error here must never replace the cancel
            # (a loop that catches errors would then never stop)
            with contextlib.suppress(Exception):
                await begin
                if self._conn.in_transaction:
                    await self._conn.execute("ROLLBACK")
            raise

    async def _sqlite_savepoint_begin(self, sp: str) -> None:
        """``SAVEPOINT sp`` inside an active SQLite transaction, cleaning up if cancelled."""
        stmt = asyncio.ensure_future(self._conn.execute(f"SAVEPOINT {sp}"))
        try:
            await asyncio.shield(stmt)
        except asyncio.CancelledError:
            with contextlib.suppress(Exception):
                await stmt
                if self._conn.in_transaction:
                    await self._conn.execute(f"ROLLBACK TO SAVEPOINT {sp}")
                    await self._conn.execute(f"RELEASE SAVEPOINT {sp}")
            raise

    async def _sqlite_savepoint_rollback(self, sp: str) -> None:
        """Roll back and release ``sp`` to completion even when cancelled."""

        async def _run() -> None:
            if not self._conn.in_transaction:
                return
            await self._conn.execute(f"ROLLBACK TO SAVEPOINT {sp}")
            if self._conn.in_transaction:
                await self._conn.execute(f"RELEASE SAVEPOINT {sp}")

        end = asyncio.ensure_future(_run())
        try:
            await asyncio.shield(end)
        except asyncio.CancelledError:
            with contextlib.suppress(Exception):
                await end
            raise

    async def _sqlite_end(self, sql: str) -> None:
        """``COMMIT`` or ``ROLLBACK``, run to its end before the lock is let go even when
        the caller is cancelled meanwhile: a cancelled await would release the lock while
        the statement still waits in aiosqlite's thread, so the transaction would end
        some time after ``transaction()`` returned. The cancel goes on once it has."""
        end = asyncio.ensure_future(self._conn.execute(sql))
        try:
            await asyncio.shield(end)
        except asyncio.CancelledError:
            # the statement's own error, or a connection closed meanwhile, must never
            # replace the cancel (a loop that catches errors would then never stop)
            with contextlib.suppress(Exception):
                await end
            raise

    @contextlib.asynccontextmanager
    async def _pg_conn(self) -> AsyncIterator[Any]:
        tx = _TX_CONN.get()
        if tx is not None:
            yield tx
            return
        async with self.connection() as conn:
            yield conn

    @contextlib.asynccontextmanager
    async def _sqlite_guard(self) -> AsyncIterator[None]:
        if _TX_CONN.get() is not None:
            yield
            return
        async with self._sqlite_lock():
            yield

    async def fetchrow(self, sql: str, *args: Any) -> Any:
        if self.dialect == "postgres":
            async with self._pg_conn() as conn:
                return await conn.fetchrow(sql, *args)
        sql_q, params = _rewrite_for_sqlite(sql, args)
        async with self._sqlite_guard(), self._conn.execute(sql_q, params) as cursor:
            return await cursor.fetchone()

    async def fetch(self, sql: str, *args: Any) -> list[Any]:
        if self.dialect == "postgres":
            async with self._pg_conn() as conn:
                return list(await conn.fetch(sql, *args))
        sql_q, params = _rewrite_for_sqlite(sql, args)
        async with self._sqlite_guard(), self._conn.execute(sql_q, params) as cursor:
            return list(await cursor.fetchall())

    async def fetchval(self, sql: str, *args: Any) -> Any:
        row = await self.fetchrow(sql, *args)
        return None if row is None else row[0]

    async def execute(self, sql: str, *args: Any) -> Any:
        if self.dialect == "postgres":
            async with self._pg_conn() as conn:
                return await conn.execute(sql, *args)
        sql_q, params = _rewrite_for_sqlite(sql, args)
        async with self._sqlite_guard():
            await self._conn.execute(sql_q, params)
        return None

    async def executemany(self, sql: str, rows: Sequence[Sequence[Any]]) -> None:
        """One statement for many parameter rows, in one round trip per batch (bulk
        imports: a row-by-row ``execute`` pays a round trip per row)."""
        if not rows:
            return
        if self.dialect == "postgres":
            async with self._pg_conn() as conn:
                await conn.executemany(sql, rows)
            return
        sql_q, _ = _rewrite_for_sqlite(sql, tuple(rows[0]))
        params = [_rewrite_for_sqlite(sql, tuple(r))[1] for r in rows]
        async with self._sqlite_guard():
            await self._conn.executemany(sql_q, params)

    async def acquire_listener(self) -> Any:
        # LISTEN/NOTIFY needs a dedicated, long-lived connection.
        # `pool.acquire()` returns a context manager whose lifetime is
        # tied to a `with` block; the listener wants the connection
        # past that scope. Open a fresh connection outside the pool
        # so the listener's LISTEN state never blocks pool acquires.
        # The caller closes it (one of the home's connection slots).
        if self.dialect != "postgres":
            raise RuntimeError("acquire_listener is Postgres-only")
        asyncpg = _import_asyncpg()
        return await asyncpg.connect(self._dsn, ssl=self._tls)

    async def close(self) -> None:
        with contextlib.suppress(Exception):
            if self.dialect == "postgres" and self._pool is not None:
                await self._pool.close()
            elif self._conn is not None:
                await self._conn.close()
        # aiosqlite's close returns once its worker thread said it stops, a moment before
        # the thread has ended: the worker's exit counted it as still running and left with
        # os._exit (issue #862). Its end is waited for here, off the loop.
        thread = getattr(self._conn, "_thread", None)
        if isinstance(thread, threading.Thread) and thread.is_alive():
            await asyncio.to_thread(thread.join, _SQLITE_THREAD_END_SEC)


def _terminate(conn: Any) -> None:
    """End a Postgres connection without a word to the server (its session, and what it
    left open, end there); a connection the pool already took back is left alone."""
    with contextlib.suppress(Exception):
        conn.terminate()


def _usable(conn: Any) -> bool:
    try:
        return not conn.is_closed()
    except Exception:  # noqa: BLE001 - detached: the pool took it back
        return False


@contextlib.asynccontextmanager
async def _pg_transaction(conn: Any) -> AsyncIterator[None]:
    """A transaction (a savepoint inside one) on ``conn`` whose end never waits on a
    connection that cannot answer.

    asyncpg's ``async with conn.transaction()`` sends ROLLBACK whatever ended the block.
    After a cancel that statement first waits for the server to acknowledge the cancelled
    one, with no limit, and a server that dropped the connection never does: the task
    stayed in the block for good. So a cancelled block (and one whose connection is
    closed) is not rolled back by statement: the connection is terminated, and the server
    rolls back what the session left open. Any other failure rolls back within
    ``PG_ROLLBACK_TIMEOUT_SEC``, else terminates the same way. The block's own exception
    is the one raised (asyncpg replaced it with "the underlying connection is closed")."""
    tx = conn.transaction()
    await tx.start()
    try:
        yield
    except asyncio.CancelledError:
        _terminate(conn)
        raise
    except BaseException:
        if _usable(conn):
            try:
                await asyncio.wait_for(tx.rollback(), PG_ROLLBACK_TIMEOUT_SEC)
            except Exception:  # noqa: BLE001 - the block's failure is the one to report
                _terminate(conn)
        raise
    else:
        await tx.commit()


def connect(url: str) -> Awaitable[Database]:
    """Module-level shortcut used by the entry point and tests."""

    return Database.connect(url)


def build_default_dispatch(
    overrides: Mapping[Stage | str, StageHandler] | None = None,
    *,
    engine: EngineRuntime | None = None,
) -> StageHandler:
    """Return a dispatch callable that routes by ``job.stage``.

    Each built-in handler is a placeholder that logs the dispatch and
    marks the job ``done``. Real handlers plug in via ``overrides``;
    the daemon entry point passes the registered handlers in from the
    runtime config, and tests can install fakes for behavioural
    assertions.

    With ``engine`` the routing goes through :func:`engine.dispatch.dispatch_job`:
    legacy stages run their handler and then the engine bookkeeping
    (output hash, propagation); every other stage runs through the engine
    (skip check, handler, change propagation).
    """

    table: dict[str, StageHandler] = {
        Stage.SCAN.value: _placeholder_handler("scan"),
        Stage.PROBE.value: _placeholder_handler("probe"),
        Stage.EXTRACT.value: _placeholder_handler("extract"),
        Stage.TRANSCRIBE.value: _placeholder_handler("transcribe"),
        Stage.SUBTITLE_GEN.value: _placeholder_handler("subtitle_gen"),
        Stage.INDEX.value: _placeholder_handler("index"),
        Stage.THUMBNAIL.value: _placeholder_handler("thumbnail"),
    }
    if overrides:
        table.update({str(k): v for k, v in overrides.items()})

    async def dispatch(db: DBConn, job: Job) -> None:
        if engine is not None:
            await dispatch_job(db, job, runtime=engine, legacy_handlers=table)
            return
        handler = table.get(str(job.stage))
        if handler is None:
            err = StageError(
                kind="dispatch_unknown_stage",
                message=f"no handler registered for stage {job.stage}",
                retryable=False,
            )
            await mark_failed_or_retry(db, job_id=job.id, error=err)
            return
        async with heartbeat_for(db, job_id=job.id):
            await handler(db, job)

    # The ClaimLoop's dispatch protocol is ``Callable[[Job], Awaitable[None]]``;
    # bind ``db`` here so we can hand it the closure-bound callable.
    return dispatch


def _placeholder_handler(stage_name: str) -> StageHandler:
    """Default stage handler — log + mark done.

    Real per-stage implementations live in Epic 1-6 modules; until
    those are wired in via the dispatch override map, the worker
    still drains the queue rather than parking jobs forever.
    """

    async def _run(db: DBConn, job: Job) -> None:
        _log.info(
            "stage_handler_placeholder",
            stage=stage_name,
            job_id=job.id,
            video_id=str(job.video_id) if job.video_id is not None else None,
        )
        await mark_done(db, job_id=job.id)

    return _run


async def run(
    cfg: RuntimeConfig,
    *,
    dispatch_overrides: Mapping[Stage | str, StageHandler] | None = None,
    db: Database | None = None,
) -> int:
    """Run the worker daemon until SIGTERM/SIGINT.

    Returns the process exit code. Tests can pre-build a ``db`` and
    pass an :func:`build_default_dispatch`-compatible override map; the
    CLI builds both from environment + flags before calling this.

    With ``cfg.engine`` the daemon also: discovers the extensions and builds
    the full stage graph, syncs it into ``job_stages``, registers this worker
    (host, served stages, path map) and heartbeats, claims per resource pool,
    samples health, and runs the reconciler and the retention job.

    A worker that cannot work ends with 75 (:mod:`.pipeline.watchdog`): one of its core
    loops ended, the claim loop stopped passing, or (a home's worker) the database
    stopped answering for longer than a bound.
    """

    owned_db = db is None
    database = db or await Database.connect(cfg.database_url)
    worker_id = cfg.worker_id or default_worker_id()
    shutdown = asyncio.Event()
    install_signal_handlers(shutdown)
    background: list[asyncio.Task[None]] = [
        asyncio.create_task(_close_index_on_shutdown(shutdown), name="index-close")
    ]
    engine_rt: EngineRuntime | None = None
    stage_names: tuple[str, ...] = tuple(str(s) for s in cfg.stages)
    stage_pools: dict[str, str] = {}
    host = cfg.host or stable_hostname()
    selector: StageSelector | None = None
    agent: WorkerAgent | None = None
    components: ComponentRunner | None = None

    if cfg.engine:
        started = await _start_engine(database, cfg, worker_id, host, shutdown, dispatch_overrides)
        engine_rt = started.runtime
        background.extend(started.tasks)
        selector = started.selector
        agent = started.agent
        components = started.components
        stage_names = started.served
        # every graph stage: the served set changes while the worker runs
        stage_pools = {name: st.pool for name, st in engine_rt.graph.items()}
    else:
        # the engine runs it as one of its writers (a node's only while the schema fits)
        background.append(
            asyncio.create_task(run_audio_cache_sweep(database, shutdown), name="audio-cache-sweep")
        )
    for task in background:
        # a loop that dies says so when it does, not never (log/tasks.py)
        watch_task(task)
    # a forced exit only once the graceful one had its time: the jobs' drain, then the
    # search index's close (__main__)
    watchdog = Watchdog(shutdown, hard_exit_sec=cfg.shutdown_drain_sec + 60.0)
    for task in background:
        if task.get_name() in _CORE_LOOPS:
            watchdog.guard(task)

    _log.info(
        "pipeline_runtime_starting",
        dialect=database.dialect,
        worker_id=worker_id,
        host=host,
        stages=list(stage_names),
        engine=cfg.engine,
        role=cfg.role,
        node_id=cfg.node_id,
    )
    if not stage_names:
        _log.warning("pipeline_no_stages_to_serve")

    worker_cfg = WorkerConfig(
        supported_stages=stage_names,
        claim_poll_sec=cfg.claim_poll_sec,
        claim_poll_max_sec=cfg.claim_poll_max_sec,
        shutdown_drain_sec=cfg.shutdown_drain_sec,
        worker_id=worker_id,
        pool_mode=cfg.engine,
        stage_pools=stage_pools,
        dynamic_stages=selector.current if selector is not None else None,
    )

    dispatch_for_db = build_default_dispatch(dispatch_overrides, engine=engine_rt)

    async def _loop_dispatch(job: Job) -> None:
        await dispatch_for_db(database, job)

    claims = bool(stage_names) or selector is not None
    # what must keep moving for jobs to run: /healthz answers for it (the supervisor
    # restarts a worker that says it is stuck), and past a grace the watchdog ends it
    passes = Progress(
        "dispatch",
        "no pass of the claim loop",
        # a quiet queue is looked at every claim_poll_max_sec: never stale for that
        max(stale_from_env("MAKTABA_PIPELINE_DISPATCH_STALE"), 4 * cfg.claim_poll_max_sec),
    )
    claim_loop = ClaimLoop(
        database,
        worker_cfg,
        _loop_dispatch,
        semaphores=(None if cfg.engine else {s: asyncio.Semaphore(1) for s in cfg.stages}),
        shutdown_event=shutdown,
        on_pass=passes.mark,
    )
    if claims:
        watch_progress(watchdog.watch(passes))
    if cfg.role == "home":
        # a joined machine's home may be off for hours: its beat pauses it and brings it
        # back (cluster/node.py), and that is never a reason to stop
        answers = watch_progress(
            watchdog.watch(
                Progress(
                    "database",
                    "no answer from the database",
                    stale_from_env("MAKTABA_PIPELINE_DB_STALE"),
                )
            )
        )
        background.append(
            watchdog.guard(
                watch_task(
                    asyncio.create_task(
                        database_watch(database, answers, shutdown), name="database-watch"
                    )
                )
            )
        )
    background.append(watch_task(asyncio.create_task(watchdog.run(), name="watchdog")))
    if components is not None:
        # a component's drain cancels its stages' jobs still running at its deadline
        components.claims = claim_loop
    if agent is not None:
        # a node that loses the home stops these jobs before their claim lease lapses
        agent.claims = claim_loop
        agent.stop_jobs_after_sec = stop_jobs_after(cfg.stale_claim_sec, cfg.heartbeat_sec)

    def node_paused() -> bool:
        return agent is not None and agent.paused

    reaper = Reaper(
        database,
        interval_sec=cfg.reaper_interval_sec,
        stale_claim_sec=cfg.stale_claim_sec,
        heartbeat_sec=cfg.heartbeat_sec,
        # a paused node (its code needs migrations the home lacks) writes nothing
        paused=node_paused if agent is not None and agent.is_node else None,
    )
    reaper.start()
    if reaper.task is not None:
        watchdog.guard(reaper.task)

    try:
        if claims:
            try:
                await claim_loop.run()
            except Exception as exc:
                if shutdown.is_set():
                    raise
                _log.exception("claim_loop_died")
                watchdog.fail(f"the claim loop died: {type(exc).__name__}: {exc}")
            else:
                # it returns at shutdown only
                watchdog.fail("the claim loop returned")
        else:
            await shutdown.wait()
    finally:
        shutdown.set()
        clear_progress()
        from .search import gate

        gate.close()  # as _close_index_on_shutdown, should the loop end on its own
        await reaper.stop()
        for task in background:
            task.cancel()
        for task in background:
            with contextlib.suppress(asyncio.CancelledError, Exception):
                await task
        if agent is not None:
            # the fallbacks counted since the last refresh (story 54.43)
            with contextlib.suppress(Exception):
                await agent.write_fallbacks()
        if cfg.engine:
            with contextlib.suppress(Exception):
                await deregister_worker(database, worker_id)
        if owned_db:
            await database.close()
        _log.info("pipeline_runtime_stopped")
    # 77 when the home refused this machine for good (revoked): services stop restarting;
    # 75 when the watchdog ended a worker that could not work: start it again
    return exitcodes.exit_code(watchdog.exit_code)


#: the loops a worker cannot do without: one that ends before shutdown ends the worker
#: (the reaper, the database watch and the claim loop are guarded where they start)
_CORE_LOOPS = frozenset({"worker-hb", "stage-selection", "components"})


async def _close_index_on_shutdown(shutdown: asyncio.Event) -> None:
    """The moment the worker stops, no search index write starts (search/gate.py): the
    jobs waiting for one end at once, the one writing finishes its write."""
    from .search import gate

    await shutdown.wait()
    gate.close()


@dataclass(slots=True)
class EngineStart:
    """What :func:`_start_engine` hands to :func:`run`."""

    runtime: EngineRuntime
    selector: StageSelector
    agent: WorkerAgent
    tasks: list[asyncio.Task[None]]
    #: Epic 51: the stage groups' and loops' runner
    components: ComponentRunner | None = None

    @property
    def served(self) -> tuple[str, ...]:
        return self.selector.served

    @property
    def stage_pools(self) -> dict[str, str]:
        return {s: self.runtime.graph[s].pool for s in self.selector.served}


async def _start_engine(
    database: Database,
    cfg: RuntimeConfig,
    worker_id: str,
    host: str,
    shutdown: asyncio.Event,
    overrides: Mapping[Stage | str, StageHandler] | None,
) -> EngineStart:
    """Extension discovery, graph sync, worker registration and background tasks.

    A node (``cfg.role == "node"``) never writes the stage registry or the extension
    rows: the home's workers own them, and a node running older code would roll them
    back. It still refuses stages whose database version is ahead of its code.
    """
    is_node = cfg.role == "node"
    if is_node and not cfg.node_id:
        raise ValueError("a node worker needs its node id")
    extensions = discover()
    if not is_node:
        await ensure_rows(database, extensions)
    states = {e.manifest.name: await load_state(database, e) for e in extensions}
    # Epic 54 (story 54.06): installed plugins' stages, from their manifests only (no
    # plugin code is ever imported here); on and off is the components runner's gate
    plugin_exts: list[Any] = [] if is_node else list(await load_plugins(database))
    for p in plugin_exts:
        states[p.manifest.name] = ExtensionState(p.manifest.name, True, {}, True)
    extensions = [*extensions, *plugin_exts]
    graph = build_full_graph(extensions)
    register_extension_impls(extensions, states)

    async def extension_states() -> dict[str, Any]:
        # read again at each pass of the components' leader (an extension switched since)
        return {
            e.manifest.name: states[e.manifest.name]
            if e in plugin_exts
            else await load_state(database, e)
            for e in extensions
        }

    # Epic 51: the components' gates, read before the sync and the first selection, so a
    # restarted worker never claims (nor the sync turns back on) a stage that is off
    # Epic 54 (story 54.37 §2): the catalog with the installed plugins' entries, so each
    # plugin's stages are its component's (plugin.<id>) and gated by it
    from .components import catalog as comp_catalog

    plugin_catalog, skipped = comp_catalog.with_plugins(
        comp_catalog.default(), [comp_catalog.plugin_entry_of(p.doc) for p in plugin_exts]
    )
    for why in skipped:
        _log.warning("plugin_left_out_of_the_catalog", detail=why)
    components = ComponentRunner(
        database,
        machine=cfg.node_id if is_node and cfg.node_id else HOME,
        part=instance_part(_instance(cfg)),
        role=cfg.role,
        graph=graph,
        worker_id=worker_id,
        version=__version__,
        extension_states=extension_states,
        catalog=plugin_catalog,
    )
    home_gates = await components.prime()
    if is_node:
        _log.info("node_leaves_the_stage_registry_to_the_home", node_id=cfg.node_id)
    else:
        report = await sync_graph(database, graph, states, gates=home_gates)
        if report.version_changes:
            _log.info("graph_versions_changed", changes=dict(report.version_changes))
        # Epic 51 (story 51.13): every rules section moved to this release's shape, once,
        # before any stage runs; one that cannot be moved keeps its component Failed
        try:
            from .components import settings_migrate

            await settings_migrate.run_pass(database)
        except Exception:  # noqa: BLE001 - the stages refuse a failed section themselves
            _log.exception("settings_migrate_pass_failed")
    ahead = await stages_ahead(database, graph)
    for name, db_version in ahead.items():
        _log.warning("graph_version_ahead", stage=name, db_version=db_version)

    path_map = PathMap.parse(cfg.path_map)
    set_active_path_map(path_map)
    runtime = EngineRuntime(
        graph={s.name: s for s in graph},
        extension_states=states,
        path_map=path_map,
    )
    handlers = frozenset(str(k) for k in (overrides or {}))
    selector = StageSelector(
        graph=graph,
        requested=frozenset(str(s) for s in cfg.stages) if cfg.stages else None,
        excluded=frozenset(cfg.exclude_stages),
        handlers=handlers,
        role=cfg.role,
        ahead=dict(ahead),
    )
    agent = WorkerAgent(
        db=database,
        worker_id=worker_id,
        selector=selector,
        graph=graph,
        shutdown=shutdown,
        node_id=cfg.node_id if is_node else None,
        explicit_path_map=bool(cfg.path_map.strip()),
        path_map=path_map,
        explicit=path_map,
        runtime=runtime,
    )
    components.selector = selector
    components._apply_selection = agent.apply
    components._paused = lambda: agent.paused
    if components.reconcile:
        selector.components = components.machine_reasons()
    caps = await asyncio.to_thread(capabilities)
    if is_node:
        await agent.start_node(caps)
    elif not cfg.share:
        # the other workers check the storage and convert the paths; a stalled share
        # must not reach this one (the storage check's threads would wait on it), nor
        # the failure policy's look at a library root
        from .engine.failure_policy import set_share_probes

        set_share_probes(False)
        _log.info("worker_leaves_the_share_to_the_others", worker_id=worker_id)
    else:
        try:
            # story 31.3: canonical share paths resolve through this machine's mounts
            await agent.start_home()
        except Exception:  # noqa: BLE001 - the legacy map keeps working
            _log.exception("home_storage_start_failed")
        try:
            # Epic 47: file swaps a crash cut short are finished or undone (the share's
            # paths resolve through the map start_home set); a row whose job still runs
            # elsewhere is left to it
            from .library_mgmt.swap import recover

            recovered = await recover(database)
            if recovered.touched:
                _log.info(
                    "file_actions_recovered",
                    finished=len(recovered.finished),
                    rolled_back=len(recovered.rolled_back),
                    failed=len(recovered.failed),
                )
        except Exception:  # noqa: BLE001 - a repair, never a reason not to start
            _log.exception("file_actions_recovery_failed")
        if not cfg.path_map.strip():
            # posters a node's thumbnail stage recorded in its own cache: cleared, made
            # again here (the stage is home-only now; idempotent). Only on the home's
            # own machine: a worker elsewhere (it has a path map) has another cache
            try:
                from .thumbnail.repair import clear_foreign_thumbnails

                await clear_foreign_thumbnails(database)
            except Exception:  # noqa: BLE001 - a repair, never a reason not to start
                _log.exception("thumbnail_foreign_repair_failed")
    await refresh_stages(database, graph, ())
    selector.compute()

    collector = runtime.nas.collector
    for ext in extensions:
        probes = getattr(ext, "health_probes", None)
        state = states.get(ext.manifest.name)
        if callable(probes) and state is not None and state.enabled and state.configured:
            collector.probes.update(probes(state.settings))

    async def register() -> None:
        await register_worker(
            database,
            worker_id=worker_id,
            host=host,
            stages=selector.served,
            pools=selector.pools,
            path_map=agent.path_map.as_json(),
            version=__version__,
            node_id=agent.node_id,
            role=cfg.role,
            capabilities=caps,
            stages_off=selector.stages_off,
        )

    await register()

    def writer(name: str, loop: WriterLoop) -> asyncio.Task[None]:
        # on a node the writers run only while the home's schema fits this code
        body = _while_unpaused(agent, shutdown, loop, name) if is_node else loop(shutdown)
        return asyncio.create_task(body, name=name)

    def switched(name: str, loop: WriterLoop) -> WriterLoop:
        # a loop of a switchable component: the runner starts it with a stop event of its
        # own (set when the component goes off, or at shutdown)
        if not is_node:
            return loop

        async def body(stop: asyncio.Event) -> None:
            await _while_unpaused(agent, stop, loop, name)

        return body

    after_topup = tuple(s.name for s in graph if s.after_topup)
    tasks = [
        asyncio.create_task(
            _worker_heartbeat(database, worker_id, shutdown, host, register, agent.beat),
            name="worker-hb",
        ),
        asyncio.create_task(agent.run_refresher(cfg.stage_refresh_sec), name="stage-selection"),
        writer("reconciler", lambda stop: run_reconciler(database, runtime.graph, stop)),
        writer("pruner", lambda stop: run_pruner(database, stop)),
        # the WAVs nothing will read: this machine's cache, and rows no job needs
        writer("audio-cache-sweep", lambda stop: run_audio_cache_sweep(database, stop)),
    ]
    components.declare(
        "channel-topup",
        switched(
            "channel-topup", lambda stop: run_topup_loop(database, stop, listeners=after_topup)
        ),
    )
    if is_node:
        # a node stops its jobs before their claim lease lapses, however its beats hang
        tasks.append(asyncio.create_task(agent.run_lease_watch(), name="claim-lease"))
    else:
        # story 51.13: a section saved in full again takes its component out of Failed
        from .components import settings_migrate

        tasks.append(writer("settings-watch", lambda stop: settings_migrate.watch(database, stop)))
    if not is_node and cfg.share:
        # Epic 40: the dependency watchers release jobs parked on the model, a share or
        # disk space; the home's mounts are the ones that matter (one worker probes)
        from .engine.watchers import run_watchers

        components.declare(
            "queue-health",
            switched("queue-health", lambda stop: run_watchers(database, runtime.graph, stop)),
        )
        # story 24.7: each video's file read about once a week, on the home's mounts
        from .integrity.sweep import run_file_check

        tasks.append(writer("file-check", lambda stop: run_file_check(database, stop)))
    # the live channel to the home (design-agent.md): metrics (the health numbers among
    # them: workers never write health_samples), logs, job events, LLM.
    # MAKTABA_CLUSTER_AGENT=0 keeps both off on this machine (env_override)
    agent_on = cluster_agent_enabled()

    async def network_probes(stop: asyncio.Event) -> None:
        await run_network_probes(collector, stop)

    async def cluster_agent(stop: asyncio.Event) -> None:
        from .cluster.agent.service import run_for_worker

        await run_for_worker(
            database,
            worker_id=worker_id,
            host=host,
            shutdown=stop,
            worker=agent,
            health=collector,
            on_share=cfg.share,
            refused=shutdown,
        )

    components.declare("health", network_probes, env_off=not agent_on)
    components.declare("cluster-agent", cluster_agent, env_off=not agent_on)
    # the loops start now, as before (the runner's passes stop and start them later);
    # the worker's shutdown also stops these with the other tasks
    tasks.extend(components.start_loops())
    tasks.append(asyncio.create_task(components.run(shutdown), name="components"))
    return EngineStart(
        runtime=runtime, selector=selector, agent=agent, tasks=tasks, components=components
    )


def _instance(cfg: RuntimeConfig) -> str:
    """This process's supervisor instance (see :attr:`RuntimeConfig.instance`)."""
    if cfg.instance is not None:
        return cfg.instance
    named = os.environ.get("MAKTABA_PIPELINE_INSTANCE") or os.environ.get("MAKTABA_STT_SLOT")
    if named:
        return named
    return "" if cfg.share else "index"


def _served_stages(
    cfg: RuntimeConfig,
    graph: Sequence[StageDef],
    handlers: set[str],
    ahead: Mapping[str, int],
) -> list[str]:
    """Stages this worker claims (the static part of :func:`cluster.stages.select_stages`).

    Default: every graph stage that has a handler here (legacy stages need an
    entry in the dispatch override map; engine stages need an implementation).
    ``cfg.stages`` narrows it; stages whose database version is ahead of this
    worker's graph are never claimed; a node claims no home-only stage.
    """
    served, _ = select_stages(
        graph,
        requested={str(s) for s in cfg.stages} if cfg.stages else None,
        excluded=set(cfg.exclude_stages),
        handlers=handlers,
        ahead=ahead,
        role=cfg.role,
    )
    return served


async def _while_unpaused(
    agent: WorkerAgent,
    shutdown: asyncio.Event,
    loop: WriterLoop,
    name: str,
    *,
    poll_sec: float = 5.0,
) -> None:
    """Run ``loop(stop)`` while ``agent`` is not paused (cluster/schema.py): a pause sets
    the loop's own stop event, a resume starts it again; ``shutdown`` ends both."""
    while not shutdown.is_set():
        if agent.paused:
            with contextlib.suppress(TimeoutError, asyncio.TimeoutError):  # noqa: UP041
                await asyncio.wait_for(shutdown.wait(), timeout=poll_sec)
            continue
        stop = asyncio.Event()
        task = asyncio.ensure_future(loop(stop))
        while not shutdown.is_set() and not agent.paused and not task.done():
            with contextlib.suppress(TimeoutError, asyncio.TimeoutError):  # noqa: UP041
                await asyncio.wait_for(shutdown.wait(), timeout=poll_sec)
        stop.set()
        if agent.paused and not shutdown.is_set():
            _log.info("node_writer_paused", writer=name)
        try:
            await asyncio.wait_for(task, timeout=30.0)
        except (TimeoutError, asyncio.TimeoutError):  # noqa: UP041
            task.cancel()
            with contextlib.suppress(asyncio.CancelledError, Exception):
                await task
        except Exception:  # noqa: BLE001 - the loops log their own failures
            _log.exception("node_writer_failed", writer=name)
        if task.done() and not shutdown.is_set() and not agent.paused:
            # the loop ended on its own: do not spin
            return


async def _worker_heartbeat(
    database: Database,
    worker_id: str,
    stop: asyncio.Event,
    host: str | None = None,
    register: Callable[[], Awaitable[None]] | None = None,
    node_beat: Callable[[], Awaitable[None]] | None = None,
) -> None:
    lost = False
    while not stop.is_set():
        try:
            # bounded: a powered-off home leaves the call hanging, and the node beat below
            # is what notices the home gone
            alive = await asyncio.wait_for(heartbeat_worker(database, worker_id, host), timeout=8.0)
            if lost:
                lost = False
                _log.info("worker_heartbeat_recovered")
            if not alive and register is not None:
                _log.warning("worker_registered_again", worker_id=worker_id)
                await register()
        except Exception as exc:  # noqa: BLE001 - the registry heartbeat must not kill the worker
            if not home_unreachable(exc):
                _log.exception("worker_heartbeat_failed")
            elif not lost:
                # the database gone: one line, not a traceback each round (the node beat
                # says the rest)
                lost = True
                _log.warning("worker_heartbeat_failed", error=f"{type(exc).__name__}: {exc}")
        if node_beat is not None:
            try:
                await node_beat()
            except Exception:  # noqa: BLE001
                _log.exception("cluster_node_beat_failed")
        with contextlib.suppress(TimeoutError, asyncio.TimeoutError):  # noqa: UP041
            await asyncio.wait_for(stop.wait(), timeout=10.0)


# --- helpers -----------------------------------------------------------------


_PG_PLACEHOLDER_RE = re.compile(r"\$(\d+)")


def _rewrite_for_sqlite(sql: str, args: tuple[Any, ...]) -> tuple[str, tuple[Any, ...]]:
    """Convert ``$N`` placeholders to ``?`` and re-order args.

    Postgres allows the same placeholder to repeat (``$1`` used twice)
    whereas SQLite needs one ``?`` per slot. The rewrite duplicates
    args as needed so callers can stay dialect-agnostic.
    """

    if not _PG_PLACEHOLDER_RE.search(sql):
        # already uses ``?`` placeholders (the SQLite twins of jobs_state)
        return sql, tuple(_sqlite_value(a) for a in args)

    new_args: list[Any] = []

    def _sub(match: re.Match[str]) -> str:
        idx = int(match.group(1)) - 1
        new_args.append(_sqlite_value(args[idx]))
        return "?"

    new_sql = _PG_PLACEHOLDER_RE.sub(_sub, sql)
    return new_sql, tuple(new_args)


def _sqlite_value(v: Any) -> Any:
    """A parameter SQLite can bind: a UUID as its text (the scheduler's repo binds UUIDs
    as Postgres takes them; SQLite stores ids as TEXT)."""
    return str(v) if isinstance(v, UUID) else v


def _sqlite_path_from_url(url: str) -> str:
    if url.startswith("sqlite:///"):
        return url[len("sqlite:///") :] or ":memory:"
    if url.startswith("sqlite://"):
        return url[len("sqlite://") :] or ":memory:"
    if url.startswith("file:"):
        return url
    if url == ":memory:":
        return url
    return url


def _import_asyncpg() -> Any:
    try:
        import asyncpg  # type: ignore[import-untyped]  # noqa: PLC0415

        return asyncpg
    except ImportError as exc:  # pragma: no cover — covered by pyproject
        raise RuntimeError(
            "asyncpg is required to connect to Postgres; install the "
            "pipeline package or `pip install asyncpg`"
        ) from exc


def _register_sqlite_date_adapters() -> None:
    """Store datetimes and dates in SQLite as Python's default adapters did
    (``isoformat(" ")`` and ``isoformat()``), through explicit adapters: the defaults are
    deprecated since Python 3.12 and warn on every statement that binds one."""
    import datetime as dt  # noqa: PLC0415
    import sqlite3  # noqa: PLC0415

    sqlite3.register_adapter(dt.datetime, lambda v: v.isoformat(" "))
    sqlite3.register_adapter(dt.date, lambda v: v.isoformat())


def _import_aiosqlite() -> Any:
    try:
        import aiosqlite  # noqa: PLC0415

        _register_sqlite_date_adapters()
        return aiosqlite
    except ImportError as exc:  # pragma: no cover — covered by pyproject
        raise RuntimeError(
            "aiosqlite is required to connect to SQLite; install the "
            "pipeline package or `pip install aiosqlite`"
        ) from exc


def env_or_default(name: str, default: str) -> str:
    """Read ``name`` from the environment or fall back to ``default``."""

    return os.environ.get(name, default)
