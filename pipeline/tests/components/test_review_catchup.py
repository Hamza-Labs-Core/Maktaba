"""``component_catchup`` for ``review.words`` (Epic 62 story 62.11): the stage ``review_fix``
has no graph edge, so the catch-up runs the plugin's ``catchup`` statement
(``review.fix_catchup_libraries``) and queues the stage for each library with a run still to
do, whatever opened the component again: its switch, a released hold, or ``runtime.lang``
back on. A library whose job survived the switch gets no second job, and a component with no
``catchup`` key is caught up as before."""

from __future__ import annotations

import uuid
from typing import Any

import pytest

from maktaba_pipeline.cluster import stages as cluster_stages
from maktaba_pipeline.cluster.stages import StageSelector
from maktaba_pipeline.components import store
from maktaba_pipeline.components.runner import ComponentRunner
from maktaba_pipeline.engine.enqueue import enqueue_job
from maktaba_pipeline.engine.graph import GRAPH
from maktaba_pipeline.engine.sql import loads
from maktaba_pipeline.engine.stages import component_catchup
from maktaba_pipeline.engine.stages.component_catchup import (
    catch_up,
    catchup_statement,
    entries_of,
)
from maktaba_pipeline.engine.sync import sync_graph
from maktaba_pipeline.runtime import Database
from tests.components._helpers import set_stage, set_want
from tests.engine.factory import make_library

STAGES = {s.name: s for s in GRAPH}
REVIEW = "review.words"


@pytest.fixture(autouse=True)
def _every_stage_can_run(monkeypatch: pytest.MonkeyPatch) -> None:
    monkeypatch.setattr(cluster_stages, "_cannot_run", lambda _st, _h: None)


async def _run(db: Database, library: str, state: str) -> str:
    rid = str(uuid.uuid4())
    await db.execute(
        "INSERT INTO review_fix_runs (id, group_id, library_id, language, before_text,"
        " after_text, match_mode, batch_id, state, created_by)"
        " VALUES ($1, $2, $3, 'ar', 'الصلوة', 'الصلاة', 'exact', $4, $5, $6)",
        rid,
        str(uuid.uuid4()),
        library,
        str(uuid.uuid4()),
        state,
        str(uuid.uuid4()),
    )
    return rid


async def _fix_jobs(db: Database) -> dict[str, int]:
    """library -> how many review_fix jobs it has."""
    rows = await db.fetch(
        "SELECT subject_id, count(*) AS n FROM processing_jobs WHERE stage = 'review_fix'"
        " GROUP BY subject_id"
    )
    return {str(r["subject_id"]): int(r["n"]) for r in rows}


async def _libraries(db: Database) -> dict[str, str]:
    """A library per run state, and one with only finished runs."""
    libs: dict[str, str] = {}
    for state in ("queued", "running", "undo_queued", "undoing"):
        lib = str(await make_library(db))
        await _run(db, lib, state)
        await _run(db, lib, "done")
        libs[state] = lib
    finished = str(await make_library(db))
    for state in ("done", "failed", "cancelled", "undone"):
        await _run(db, finished, state)
    libs["finished"] = finished
    return libs


def test_review_fix_names_its_statement_and_a_core_stage_none() -> None:
    found = catchup_statement("review_fix")
    assert found is not None
    plugin, text = found
    assert plugin == "tv.maktaba.review"
    assert "review_fix_runs" in text and "subject_id" in text
    # word_check is reached by its edge from second_listen: no statement
    assert catchup_statement("word_check") is None
    assert catchup_statement("thumbnail") is None


@pytest.mark.asyncio
async def test_each_library_with_an_unfinished_run_is_queued_once(db: Database) -> None:
    await sync_graph(db, GRAPH, gates={})
    libs = await _libraries(db)
    got = await catch_up(db, STAGES, {REVIEW: None})  # type: ignore[arg-type]
    jobs = await _fix_jobs(db)
    want = {libs[s] for s in ("queued", "running", "undo_queued", "undoing")}
    assert set(jobs) == want
    assert all(n == 1 for n in jobs.values())
    assert got[REVIEW]["queued"] == 4
    # a second catch-up adds nothing: the jobs are live, so the enqueue coalesces
    again = await catch_up(db, STAGES, {REVIEW: None})  # type: ignore[arg-type]
    assert await _fix_jobs(db) == jobs
    assert again[REVIEW]["queued"] == 0 and again[REVIEW]["coalesced"] == 4


@pytest.mark.asyncio
async def test_a_library_whose_pending_job_survived_gets_no_second_job(db: Database) -> None:
    await sync_graph(db, GRAPH, gates={})
    lib = str(await make_library(db))
    await _run(db, lib, "queued")
    kept = await enqueue_job(db, subject_kind="library", subject_id=lib, stage="review_fix")
    assert kept.outcome == "inserted"
    got = await catch_up(db, STAGES, {REVIEW: None})  # type: ignore[arg-type]
    assert await _fix_jobs(db) == {lib: 1}
    assert got[REVIEW]["queued"] == 0 and got[REVIEW]["coalesced"] == 1
    state = await db.fetchval("SELECT state FROM processing_jobs WHERE id = $1", kept.job_id)
    assert state == "pending"


@pytest.mark.asyncio
async def test_a_component_with_no_catchup_key_is_caught_up_as_before(
    db: Database, monkeypatch: pytest.MonkeyPatch
) -> None:
    await sync_graph(db, GRAPH, gates={})
    lib = str(await make_library(db))
    await _run(db, lib, "queued")
    asked: list[str] = []
    real = component_catchup.catchup_statement

    def spy(stage: str) -> Any:
        asked.append(stage)
        return real(stage)

    monkeypatch.setattr(component_catchup, "catchup_statement", spy)
    got = await catch_up(db, STAGES, {"media.thumbnails": None})  # type: ignore[arg-type]
    assert got["media.thumbnails"] == {"queued": 0, "coalesced": 0, "upstream": 0, "skipped": 0}
    assert await _fix_jobs(db) == {}
    assert all(catchup_statement(s) is None for s in asked)


@pytest.mark.asyncio
async def test_a_stage_off_again_stops_the_statement_catchup(db: Database) -> None:
    await sync_graph(db, GRAPH, gates={})
    lib = str(await make_library(db))
    await _run(db, lib, "queued")
    await set_stage(db, "review_fix", False, "component_off")
    got = await catch_up(db, STAGES, {REVIEW: None})  # type: ignore[arg-type]
    assert got[REVIEW]["skipped"] == 1
    assert await _fix_jobs(db) == {}


def _runner(db: Any) -> ComponentRunner:
    sel = StageSelector(graph=GRAPH)
    sel.compute()
    return ComponentRunner(
        db, graph=GRAPH, selector=sel, worker_id="w-test", reconcile=True, drain_poll_s=0.02
    )


async def _pass(r: ComponentRunner) -> None:
    desired, rev = await store.desired(r.db)
    await r.apply(desired, rev)
    await r.wait_drains()
    await r._report()


async def _catchup_job(db: Database) -> Any:
    rows = await db.fetch(
        "SELECT * FROM processing_jobs WHERE stage = 'component_catchup' AND state = 'pending'"
    )
    assert len(rows) == 1, rows
    return rows[0]


async def _open_again(db: Database, how: str) -> None:
    if how == "switch":
        await set_want(db, REVIEW, "enabled")
    elif how == "hold":
        await set_want(db, REVIEW, "enabled", hold=True)
    else:
        await set_want(db, "runtime.lang", "installed")


async def _close(db: Database, how: str) -> None:
    if how == "runtime.lang":
        # an asset is on while installed: removed, what requires it is dependency_off
        await set_want(db, "runtime.lang", "absent")
    else:
        await set_want(db, REVIEW, "installed")


@pytest.mark.asyncio
@pytest.mark.parametrize("how", ["switch", "hold", "runtime.lang"])
async def test_opened_again_however_queues_the_libraries_runs(db: Database, how: str) -> None:
    """Off (its switch, or runtime.lang off under it): an enqueue made no job. Opened again
    by its switch, by a switch on behind a hold (the hold's jobs queue and wait), or by
    runtime.lang back on: the leader queues the catch-up, whose job queues review_fix for
    the library."""
    await sync_graph(db, GRAPH, gates={})
    r = _runner(db)
    await r.prime()
    await _pass(r)
    lib = str(await make_library(db))

    await _close(db, how)
    await _pass(r)
    await _run(db, lib, "queued")
    lost = await enqueue_job(db, subject_kind="library", subject_id=lib, stage="review_fix")
    assert lost.outcome == "skipped_component_off"

    await _open_again(db, how)
    await _pass(r)
    row = await _catchup_job(db)
    entries = entries_of(
        loads(row["payload"]) if isinstance(row["payload"], str) else row["payload"]
    )
    assert REVIEW in entries
    got = await catch_up(db, STAGES, entries)  # type: ignore[arg-type]
    assert got[REVIEW]["queued"] == 1
    assert await _fix_jobs(db) == {lib: 1}
    if how == "hold":
        # held: the job waits until the hold is released
        await set_want(db, REVIEW, "enabled")
        await _pass(r)
        assert await _fix_jobs(db) == {lib: 1}
    await r.close()
