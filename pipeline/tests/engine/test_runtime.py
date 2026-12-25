"""Worker start-up: graph sync, served stages, worker registry (notes N2/N3)."""

from __future__ import annotations

import asyncio
import contextlib
import dataclasses
import threading
from dataclasses import replace
from pathlib import Path
from typing import Any, ClassVar

import pytest

from maktaba_pipeline.db.jobs import DBConn, Job, Stage
from maktaba_pipeline.engine.dispatch import EngineRuntime
from maktaba_pipeline.engine.graph import GRAPH
from maktaba_pipeline.engine.stages.registry import get_impl
from maktaba_pipeline.engine.workers import live_workers, stages_without_worker
from maktaba_pipeline.runtime import (
    Database,
    RuntimeConfig,
    StageHandler,
    _served_stages,
    _start_engine,
)
from maktaba_pipeline.stt.placement import TranscriptionConfig

LEGACY_HANDLERS = {"scan", "probe", "extract", "transcribe", "subtitle_gen", "index", "thumbnail"}


def _unavailable(stage: str) -> bool:
    """True when the stage's implementation says this worker cannot run it."""
    impl = get_impl(stage)
    return bool(impl and impl.unavailable and impl.unavailable())


async def _noop_handler(db: DBConn, job: Job) -> None:
    """Stand-in legacy handler; the booted engine never runs a job here."""


async def _boot(db: Database, **kw: Any) -> tuple[EngineRuntime, tuple[str, ...], dict[str, str]]:
    cfg = RuntimeConfig(database_url="x", stages=(), **kw)
    stop = asyncio.Event()
    overrides: dict[Stage | str, StageHandler] = dict.fromkeys(LEGACY_HANDLERS, _noop_handler)
    started = await _start_engine(db, cfg, "pc/1", cfg.host or "PC", stop, overrides)
    stop.set()
    for t in started.tasks:
        t.cancel()
    for t in started.tasks:
        with contextlib.suppress(asyncio.CancelledError, Exception):
            await t
    return started.runtime, started.served, started.stage_pools


@pytest.mark.asyncio
async def test_default_worker_serves_every_stage_it_has_a_handler_for(db: Database) -> None:
    rt, stages, pools = await _boot(db, host="PC")
    core_engine = {
        "thumb_hash", "link", "fingerprint", "style_sample", "youtube_sync", "detect",
        "fp_gate", "tag", "rate_style", "plan_channels", "write_channels",
    }  # fmt: skip
    served = set(stages)
    # the transcript analysis stages are engine stages now
    analysis = {"chapter_infer", "topic_assign", "topic_recluster"}
    # a stage whose optional extra this machine lacks is not served: transcribing needs a
    # speech model (a CI runner has none), index and chapter_infer the search extra,
    # topic_recluster numpy
    cannot = {s for s in LEGACY_HANDLERS | analysis if _unavailable(s)}
    assert served >= (LEGACY_HANDLERS | analysis) - cannot
    assert not (served & cannot)
    # legacy stages with no handler anywhere are not claimed (they would fail non-retryably)
    assert "categorize" not in served
    # engine stages are served once their implementation exists
    assert (served & core_engine) <= core_engine
    assert pools["probe"] == "nas_read"
    assert "transcribe" in cannot or pools["transcribe"] == "gpu"
    row = (await live_workers(db))[0]
    assert row["host"] == "PC" and set(row["stages"]) == served
    assert set(rt.graph) >= {s.name for s in GRAPH}


@pytest.mark.asyncio
async def test_the_audio_chain_can_be_left_to_another_host(db: Database) -> None:
    _, stages, _ = await _boot(
        db, host="PC", exclude_stages=("extract", "transcribe", "subtitle_gen", "index")
    )
    assert "probe" in stages and "scan" in stages
    assert not {"extract", "transcribe", "subtitle_gen", "index"} & set(stages)
    # nobody serves transcribe: the registry says so
    assert "transcribe" in await stages_without_worker(db)
    assert "probe" not in await stages_without_worker(db)


def test_explicit_stage_list_and_version_ahead() -> None:
    cfg = RuntimeConfig(database_url="x", stages=("probe", "scan", "detect"))
    served = _served_stages(cfg, GRAPH, {"probe", "scan"}, {"scan": 9})
    assert "probe" in served and "scan" not in served  # db version is ahead of this worker
    assert "extract" not in served  # not requested


def test_a_stage_this_worker_cannot_run_is_never_claimed(monkeypatch: pytest.MonkeyPatch) -> None:
    from maktaba_fp_semantic_search.stages import index
    from maktaba_fp_transcription.stages import transcribe

    monkeypatch.setattr(transcribe, "unavailable", lambda: "MLX-Whisper needs Apple Silicon")
    monkeypatch.setattr(
        transcribe, "IMPL", replace(transcribe.IMPL, unavailable=transcribe.unavailable)
    )
    monkeypatch.setattr(index, "IMPL", replace(index.IMPL, unavailable=lambda: "no search extra"))
    from maktaba_pipeline.engine.stages import registry

    registry.reset_registry()
    try:
        served = _served_stages(RuntimeConfig(database_url="x", stages=()), GRAPH, set(), {})
        asked = _served_stages(
            RuntimeConfig(database_url="x", stages=("transcribe",)), GRAPH, set(), {}
        )
    finally:
        registry.reset_registry()
    assert "transcribe" not in served and "index" not in served
    assert "subtitle_gen" in served  # needs neither
    assert asked == []  # even when asked for by name


def test_the_transcribe_stage_imports_without_numpy() -> None:
    """A worker without the stt extra imports it to enqueue transcribe jobs."""
    import subprocess
    import sys

    code = (
        "import sys; sys.modules['numpy'] = None; sys.modules['mlx'] = None\n"
        "from maktaba_fp_transcription.stages import transcribe as t\n"
        "assert t.IMPL.input_fingerprint is not None\n"
        "assert t.settings_from_env().language == 'ar'\n"
    )
    subprocess.run([sys.executable, "-c", code], check=True)


async def _boot_tasks(db: Database, **kw: Any) -> list[str]:
    """The background tasks a worker starts with (their names), and the loops its
    component runner starts (Epic 51: a switchable component's loops are declared there;
    one an environment variable keeps off is not counted)."""
    cfg = RuntimeConfig(database_url="x", stages=(), host="PC", **kw)
    stop = asyncio.Event()
    overrides: dict[Stage | str, StageHandler] = dict.fromkeys(LEGACY_HANDLERS, _noop_handler)
    started = await _start_engine(db, cfg, "pc/1", "PC", stop, overrides)
    stop.set()
    names = [t.get_name() for t in started.tasks]
    assert started.components is not None
    names += [n for n, lp in started.components.loops.items() if not lp.env_off]
    for t in started.tasks:
        t.cancel()
    for t in started.tasks:
        with contextlib.suppress(asyncio.CancelledError, Exception):
            await t
    return names


@pytest.mark.asyncio
async def test_the_home_starts_the_file_check(db: Database) -> None:
    """Story 24.7's check of the video files once had no caller: the home starts it."""
    assert "file-check" in await _boot_tasks(db)


@pytest.mark.asyncio
async def test_a_worker_without_the_share_never_checks_it(
    db: Database, monkeypatch: pytest.MonkeyPatch
) -> None:
    """The index worker (share=False): no storage check, no path conversion, no share
    probes. A stalled share must not hold its threads, nor get it killed mid-write."""
    from maktaba_pipeline.cluster.node import WorkerAgent
    from maktaba_pipeline.engine import failure_policy

    monkeypatch.setattr(failure_policy, "_share_probes", True)  # restored after the test
    homes: list[bool] = []

    async def start_home(self: WorkerAgent) -> None:
        homes.append(True)

    monkeypatch.setattr(WorkerAgent, "start_home", start_home)
    assert "queue-health" in await _boot_tasks(db)
    assert homes == [True]
    homes.clear()
    names = await _boot_tasks(db, share=False)
    assert "file-check" not in names
    assert homes == [], "a worker without the share must not run the storage check"
    assert "queue-health" not in names
    assert failure_policy._share_probes is False
    assert {"worker-hb", "stage-selection", "reconciler"} <= set(names)


@dataclasses.dataclass(frozen=True, slots=True)
class _TranscriptionV2(TranscriptionConfig):
    """TranscriptionConfig at 2.0 (1.0 called relisten_tries ``tries``)."""

    SCHEMA_VERSION: ClassVar[tuple[int, int]] = (2, 0)


@pytest.mark.asyncio
async def test_the_home_moves_the_settings_before_any_stage_runs(
    db: Database, monkeypatch: pytest.MonkeyPatch
) -> None:
    """Story 51.13: the home's worker runs the settings pass at start (here a 1.0 value of
    a section now at 2.0) and keeps watching the failed sections."""
    from maktaba_pipeline import rules, settings

    monkeypatch.setattr(settings, "_MIGRATIONS", {})
    monkeypatch.setitem(rules.SECTIONS, "transcription", (_TranscriptionV2, "T", "t"))
    settings.register_migration(_TranscriptionV2, 1, lambda old: {"relisten_tries": old["tries"]})
    cast = "::jsonb" if db.dialect == "postgres" else ""
    await db.execute(
        f"INSERT INTO app_settings (key, value) VALUES ('rules.transcription', $1{cast})",
        '{"tries": 2}',
    )
    names = await _boot_tasks(db)
    assert "settings-watch" in names
    cfg, _, _ = await rules.read(db, "transcription")
    assert cfg.relisten_tries == 2
    assert (
        rules.parse_version(
            await db.fetchval(
                "SELECT value FROM app_settings WHERE key = 'rules_version.transcription'"
            )
        ).major
        == 2
    )


@pytest.mark.asyncio
@pytest.mark.parametrize("closed", [False, True], ids=["open", "closed"])
async def test_a_transaction_cancelled_in_its_begin_leaves_none_open(
    tmp_path: Path, closed: bool
) -> None:
    """SQLite: aiosqlite runs a queued BEGIN even when its caller is cancelled. The
    transaction is rolled back before the cancel goes on, and the cancel stays a cancel
    when the connection was closed meanwhile (a loop that catches errors would otherwise
    never stop)."""
    db = await Database.connect(f"sqlite:///{tmp_path / 'c.db'}")
    try:

        async def tx() -> None:
            async with db.transaction():
                raise AssertionError("never reached: cancelled in the BEGIN")

        task = asyncio.create_task(tx())
        await asyncio.sleep(0)  # the BEGIN is queued, the task waits for it
        task.cancel()
        if closed:  # the shutdown race: the connection closes behind the queued BEGIN
            await db._conn.close()  # noqa: SLF001
        await asyncio.wait({task}, timeout=10.0)
        assert task.cancelled()
        if not closed:
            assert not db._conn.in_transaction  # noqa: SLF001
            await db.execute("CREATE TABLE t (x INTEGER)")  # autocommit works again
            assert await db.fetchval("SELECT count(*) FROM t") == 0
    finally:
        await db.close()


@pytest.mark.asyncio
async def test_a_transaction_cancelled_in_its_commit_ends_before_it_returns(
    tmp_path: Path,
) -> None:
    """SQLite: a cancel that lands while the COMMIT waits in aiosqlite's thread must not
    let ``transaction()`` return (and release the lock) before the COMMIT has run: the
    connection would still be inside the transaction while other tasks go on."""
    db = await Database.connect(f"sqlite:///{tmp_path / 'c.db'}")
    gate = threading.Event()
    try:
        await db.execute("CREATE TABLE t (x INTEGER)")
        await db._conn.create_function("hold", 0, lambda: int(gate.wait(10.0)))  # noqa: SLF001
        queued = asyncio.Event()
        hold: asyncio.Future[Any] | None = None

        async def tx() -> None:
            nonlocal hold
            async with db.transaction():
                await db.execute("INSERT INTO t VALUES (1)")
                # busy aiosqlite's thread, so the COMMIT waits in its queue behind this
                hold = asyncio.ensure_future(db._conn.execute("SELECT hold()"))  # noqa: SLF001
                await asyncio.sleep(0)
                queued.set()

        task = asyncio.create_task(tx())
        await queued.wait()
        await asyncio.sleep(0)  # the task now waits for its COMMIT
        task.cancel()
        for _ in range(5):
            await asyncio.sleep(0)
        assert not task.done()  # still waiting for the COMMIT, under the lock
        gate.set()
        await asyncio.wait({task}, timeout=10.0)
        assert task.cancelled()
        assert not db._conn.in_transaction  # noqa: SLF001
        assert await db.fetchval("SELECT count(*) FROM t") == 1  # committed
        assert hold is not None
        await hold
    finally:
        gate.set()
        await db.close()


@pytest.mark.asyncio
async def test_the_postgres_pool_is_capped_and_lets_idle_connections_go(
    monkeypatch: pytest.MonkeyPatch,
) -> None:
    """Every program's pools share the home's max_connections: this worker's has a cap
    and closes a connection unused for PG_POOL_IDLE_SEC."""
    import maktaba_pipeline.runtime as runtime_mod

    seen: dict[str, Any] = {}

    class _Asyncpg:
        @staticmethod
        async def create_pool(dsn: str, **kw: Any) -> object:
            seen.update(kw, dsn=dsn)
            return object()

    monkeypatch.setattr(runtime_mod, "_import_asyncpg", lambda: _Asyncpg)
    db = await Database.connect("postgresql://maktaba@127.0.0.1:1/maktaba?sslmode=disable")
    assert db.dialect == "postgres"
    assert seen["max_size"] == runtime_mod.PG_POOL_MAX
    assert seen["max_inactive_connection_lifetime"] == runtime_mod.PG_POOL_IDLE_SEC
    assert 0 < seen["min_size"] <= seen["max_size"]


def test_a_closed_sqlite_database_leaves_no_thread(
    monkeypatch: pytest.MonkeyPatch, tmp_path: Path
) -> None:
    # aiosqlite's worker thread, slow to end after its close said it stops (a loaded
    # runner): Database.close waits for it, so the worker's exit never counts it
    import time

    import aiosqlite.core

    real = aiosqlite.core._connection_worker_thread

    def slow_to_end(tx: Any) -> None:
        real(tx)
        time.sleep(0.3)

    monkeypatch.setattr(aiosqlite.core, "_connection_worker_thread", slow_to_end)

    async def go() -> threading.Thread:
        db = await Database.connect(f"sqlite:///{tmp_path / 'w.db'}")
        thread: threading.Thread = db._conn._thread
        await db.close()
        return thread

    thread = asyncio.run(go())
    assert not thread.is_alive()


@pytest.mark.asyncio
async def test_sqlite_stores_datetimes_as_before_without_the_deprecated_adapter(
    tmp_path: Path,
) -> None:
    """SQLite: a datetime or date parameter is stored as the text Python's default adapters
    gave it (``isoformat(" ")``, ``isoformat()``), through adapters the runtime registers:
    the defaults are deprecated since Python 3.12 and warned on every statement (some
    40,000 warnings in the integration tier, a third of the tvrelease tests' time)."""
    import datetime as dt
    import warnings

    db = await Database.connect(f"sqlite:///{tmp_path / 'c.db'}")
    try:
        await db.execute("CREATE TABLE t (at TEXT, day TEXT)")
        aware = dt.datetime(2026, 11, 14, 10, 5, 7, 123456, tzinfo=dt.UTC)
        naive = dt.datetime(2026, 11, 14, 10, 5, 7)
        with warnings.catch_warnings():
            warnings.simplefilter("error", DeprecationWarning)
            await db.execute("INSERT INTO t VALUES ($1, $2)", aware, dt.date(2026, 11, 14))
            await db.execute("INSERT INTO t VALUES ($1, $2)", naive, dt.date(2026, 1, 2))
        rows = await db.fetch("SELECT at, day FROM t ORDER BY rowid")
        assert [tuple(r) for r in rows] == [
            ("2026-11-14 10:05:07.123456+00:00", "2026-11-14"),
            ("2026-11-14 10:05:07", "2026-01-02"),
        ]
    finally:
        await db.close()
