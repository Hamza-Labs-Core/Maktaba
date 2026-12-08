"""The stage ``review_fix`` (Epic 62 story 62.09): the loop that drains a library's fix runs.

The pages are the API's Go host ops (``trusted/hostop``), so the stage is tested against a
fake transport that plays them: it takes the oldest run with work left, calls its pages
until one answers done, reports progress, checks for a cancel between pages, marks a run
the op refuses as failed and goes on, and retries a page that failed otherwise (failing
the run only on the job's last attempt). The ops themselves are tested in Go
(api/internal/plugins/hostops/review/fixruns_pg_test.go)."""

from __future__ import annotations

import uuid
from types import SimpleNamespace
from typing import Any

import pytest
from maktaba_fp_review.stages import review_fix
from maktaba_plugin_sdk.native.stmtdb import PluginRefused

from maktaba_pipeline.engine.context import JobCancelled, StageFailure

pytestmark = [pytest.mark.asyncio]

LIB = uuid.uuid4()


class Runs:
    """review_fix_runs of one library, and the host ops that move them."""

    def __init__(self, *runs: tuple[str, str, int]) -> None:
        # id -> [state, pages left]
        self.runs: dict[str, list[Any]] = {rid: [state, pages] for rid, state, pages in runs}
        self.order = [r[0] for r in runs]
        self.calls: list[tuple[str, str]] = []
        self.refuse: dict[str, int] = {}
        self.fail_once: set[str] = set()

    # the statement review_fix.next_run
    async def fetchrow(self, sql: str, library: Any) -> Any:
        assert "FROM review_fix_runs" in sql and library == LIB
        for rid in self.order:
            state = self.runs[rid][0]
            if state in review_fix.WAITING:
                return {"id": rid, "state": state}
        return None

    @property
    def transport(self) -> Runs:
        return self

    async def call(self, route: str, body: dict[str, Any]) -> dict[str, Any]:
        assert route == review_fix.HOSTOP
        op, rid = body["op"], body["input"]["run_id"]
        self.calls.append((op, rid))
        if rid in self.refuse:
            raise PluginRefused(self.refuse[rid], "plugin_action_library", "not the job's")
        if rid in self.fail_once:
            self.fail_once.discard(rid)
            raise RuntimeError("the API restarted mid-page")
        run = self.runs[rid]
        if op == "review.fix_fail":
            if run[0] in review_fix.WAITING:
                run[0] = "failed"
            return {"run_id": rid, "state": run[0], "done": True}
        undo = op == "review.undo_page"
        if (run[0] in review_fix.UNDOING) != undo:
            return {"run_id": rid, "state": run[0], "done": True}
        run[0] = "undoing" if undo else "running"
        run[1] -= 1
        done = run[1] <= 0
        if done:
            run[0] = "undone" if undo else "done"
        return {
            "run_id": rid,
            "state": run[0],
            "done": done,
            "listed": True,
            "videos_done": 10,
            "videos_total": 20,
            "undone": 3,
        }


class Ctx:
    def __init__(self, cancel_after: int | None = None) -> None:
        self.progress_calls: list[tuple[str, int, int, bool]] = []
        self.checks = 0
        self.cancel_after = cancel_after

    async def check_cancel(self) -> None:
        self.checks += 1
        if self.cancel_after is not None and self.checks > self.cancel_after:
            raise JobCancelled("cancelled")

    async def progress(self, step: str, done: int, total: int, *, force: bool = False) -> None:
        self.progress_calls.append((step, done, total, force))


def job(attempts: int = 1, max_attempts: int = 3) -> Any:
    return SimpleNamespace(
        subject=SimpleNamespace(id=LIB), attempts=attempts, max_attempts=max_attempts
    )


async def test_it_drains_the_librarys_runs_one_at_a_time_oldest_first() -> None:
    db = Runs(("a", "queued", 3), ("b", "queued", 1), ("c", "undo_queued", 2))
    ctx = Ctx()
    res = await review_fix.run(db, job(), ctx)  # type: ignore[arg-type]
    assert db.calls == [
        ("review.fix_page", "a"),
        ("review.fix_page", "a"),
        ("review.fix_page", "a"),
        ("review.fix_page", "b"),
        ("review.undo_page", "c"),
        ("review.undo_page", "c"),
    ]
    assert res.outcome == "changed"
    assert res.summary == {
        "runs": [
            {"id": "a", "state": "done"},
            {"id": "b", "state": "done"},
            {"id": "c", "state": "undone"},
        ]
    }
    # progress per page, the last of each run forced; a cancel is checked between pages
    assert [p[0] for p in ctx.progress_calls] == ["fix"] * 4 + ["undo"] * 2
    assert [p[3] for p in ctx.progress_calls] == [False, False, True, True, False, True]
    assert ctx.checks >= len(db.calls)


async def test_a_run_that_turns_to_undo_midway_is_undone_next() -> None:
    db = Runs(("a", "queued", 5))
    real = db.call

    async def call(route: str, body: dict[str, Any]) -> dict[str, Any]:
        if body["op"] == "review.fix_page" and len(db.calls) == 2:
            db.runs["a"][0] = "undo_queued"  # fix.undo_run, between pages
            db.runs["a"][1] = 1
        return await real(route, body)

    db.call = call  # type: ignore[method-assign]
    res = await review_fix.run(db, job(), Ctx())  # type: ignore[arg-type]
    assert [c[0] for c in db.calls] == ["review.fix_page"] * 3 + ["review.undo_page"]
    assert res.summary["runs"][-1] == {"id": "a", "state": "undone"}


async def test_nothing_to_do_is_unchanged() -> None:
    res = await review_fix.run(Runs(), job(), Ctx())  # type: ignore[arg-type]
    assert res.outcome == "unchanged" and res.summary == {"runs": []}


async def test_a_refused_run_is_failed_and_the_next_one_runs() -> None:
    db = Runs(("a", "queued", 2), ("b", "queued", 1))
    db.refuse["a"] = 403
    real = db.call

    async def call(route: str, body: dict[str, Any]) -> dict[str, Any]:
        if body["op"] == "review.fix_fail":
            db.refuse.pop(body["input"]["run_id"], None)
            assert body["input"]["error"].startswith("403 plugin_action_library")
        return await real(route, body)

    db.call = call  # type: ignore[method-assign]
    res = await review_fix.run(db, job(), Ctx())  # type: ignore[arg-type]
    assert db.runs["a"][0] == "failed" and db.runs["b"][0] == "done"
    assert res.summary["runs"] == [{"id": "a", "state": "failed"}, {"id": "b", "state": "done"}]


async def test_a_page_that_fails_is_retried_by_the_job_and_failed_on_its_last_attempt() -> None:
    db = Runs(("a", "queued", 2))
    db.fail_once.add("a")
    with pytest.raises(RuntimeError):
        await review_fix.run(db, job(attempts=1), Ctx())  # type: ignore[arg-type]
    assert db.runs["a"][0] == "queued"  # the run waits: the next attempt resumes it

    db.fail_once.add("a")
    res = await review_fix.run(db, job(attempts=3), Ctx())  # type: ignore[arg-type]
    assert db.runs["a"][0] == "failed"
    assert res.summary["runs"] == [{"id": "a", "state": "failed"}]


async def test_a_rate_limit_is_not_a_refusal() -> None:
    db = Runs(("a", "queued", 1))
    db.refuse["a"] = 429
    with pytest.raises(PluginRefused):
        await review_fix.run(db, job(attempts=1), Ctx())  # type: ignore[arg-type]
    assert db.runs["a"][0] == "queued"


async def test_a_cancelled_job_stops_between_pages() -> None:
    db = Runs(("a", "queued", 10))
    with pytest.raises(JobCancelled):
        await review_fix.run(db, job(), Ctx(cancel_after=3))  # type: ignore[arg-type]
    assert 0 < len(db.calls) < 10


async def test_a_run_whose_page_answers_done_but_still_waits_is_not_looped() -> None:
    db = Runs(("a", "queued", 1))
    real = db.call

    async def call(route: str, body: dict[str, Any]) -> dict[str, Any]:
        out = await real(route, body)
        db.runs["a"][0] = "queued"  # an op that never moves the run
        return out

    db.call = call  # type: ignore[method-assign]
    with pytest.raises(StageFailure) as e:
        await review_fix.run(db, job(), Ctx())  # type: ignore[arg-type]
    assert e.value.kind == "review_fix_stuck"


async def test_in_process_there_is_no_host_op_to_call() -> None:
    with pytest.raises(StageFailure) as e:
        await review_fix.run(SimpleNamespace(), job(), Ctx())  # type: ignore[arg-type]
    assert e.value.kind == "runner_only" and not e.value.retryable
