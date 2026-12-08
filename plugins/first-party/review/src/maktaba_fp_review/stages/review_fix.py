"""``review_fix`` (Epic 62, story 62.09): Fix everywhere's runs, a library at a time.

A person corrects a line and presses Fix everywhere; ``fix.start`` (the Go host op
``review.fix_start``) writes one ``review_fix_runs`` row per library and enqueues this stage
for each, in the same transaction. The job carries no run: its subject is the library, and
it drains that library's waiting runs one at a time, oldest first. One live job per subject
and stage serialises the drainers, so no row lock is needed (and SQLite has no
``SKIP LOCKED``); a run started while this job runs makes the enqueue set
``rerun_requested``, and the engine runs one follow-up job when this one ends.

The search and the edits are Go (``FindSpans``, ``ApplyEdit``, ``UndoBatch``'s logic), so
each page is a host op the home's plugin API serves through ``trusted/hostop``:
``review.fix_page`` (first the listing of the run's videos, a batch a call, then 50 videos a
call) or ``review.undo_page`` (200 edits a call), each one transaction that moves the run's
cursor, so a job killed mid-run resumes where it stopped and no match is edited twice. The
loop writes the job's progress from the op's counts and checks for a cancel between pages.
A run the op refuses (gone, another library's) is marked failed (``review.fix_fail``) and the
next one is taken; on the job's last attempt, so is a run whose page keeps failing.
"""

from __future__ import annotations

from typing import Any

from maktaba_pipeline.db.jobs import Job
from maktaba_pipeline.engine.context import StageContext, StageFailure
from maktaba_pipeline.engine.graph import StageResult
from maktaba_pipeline.engine.hashing import canonical_hash
from maktaba_pipeline.engine.stages.registry import StageImpl

__all__ = ["HOSTOP", "IMPL", "next_run", "run"]

#: the plugin API route of a runner-marked host op (story 62.09)
HOSTOP = "trusted/hostop"
#: the states of a run this stage still has work for
WAITING = ("queued", "running", "undo_queued", "undoing")
#: the states whose pages undo
UNDOING = ("undo_queued", "undoing")
#: how many pages one run may take in one job, at most (a guard against an op that never
#: answers done; a real run of a million videos takes 20,000)
MAX_PAGES = 1_000_000


async def next_run(db: Any, library_id: Any) -> Any:
    """The library's oldest run with work left (queued, running, or being undone)."""
    return await db.fetchrow(
        "SELECT id::text AS id, state FROM review_fix_runs WHERE library_id = $1"
        " AND state IN ('queued', 'running', 'undo_queued', 'undoing')"
        " ORDER BY created_at, id LIMIT 1",
        library_id,
    )


def _transport(db: Any) -> Any:
    t = getattr(db, "transport", None)
    if t is None or not hasattr(t, "call"):
        # in-process (the role could not be made): no plugin API to ask, and the Go ops are
        # the API's alone
        raise StageFailure(
            "runner_only",
            "review_fix runs only in tv.maktaba.review's runner on the home (trusted/hostop)",
            retryable=False,
        )
    return t


async def _call(transport: Any, op: str, payload: dict[str, Any]) -> dict[str, Any]:
    got = await transport.call(HOSTOP, {"op": op, "input": payload})
    return dict(got or {})


def _refused(exc: Exception) -> bool:
    """A refusal of the op (4xx but a rate limit): the run cannot go on, whichever attempt
    this is."""
    status = getattr(exc, "status", None)
    return isinstance(status, int) and 400 <= status < 500 and status != 429


async def _drain(
    transport: Any, job: Job, ctx: StageContext, run_id: str, state: str
) -> dict[str, Any]:
    op = "review.undo_page" if state in UNDOING else "review.fix_page"
    got: dict[str, Any] = {}
    for _ in range(MAX_PAGES):
        await ctx.check_cancel()
        got = await _call(transport, op, {"run_id": run_id})
        done = (
            int(got.get("undone") or 0)
            if op == "review.undo_page"
            else int(got.get("videos_done") or 0)
        )
        total = int(got.get("videos_total") or 0)
        step = "undo" if op == "review.undo_page" else ("fix" if got.get("listed") else "list")
        await ctx.progress(step, done, total, force=bool(got.get("done")))
        if got.get("done"):
            return got
    raise StageFailure("review_fix_pages", f"run {run_id}: no end after {MAX_PAGES} pages")


async def run(db: Any, job: Job, ctx: StageContext) -> StageResult:
    transport = _transport(db)
    library = job.subject.id
    runs: list[dict[str, Any]] = []
    while True:
        await ctx.check_cancel()
        row = await next_run(db, library)
        if row is None:
            break
        run_id, state = str(row["id"]), str(row["state"])
        if (run_id, state) in {(r["id"], r["from"]) for r in runs}:
            # the op answered done and the run still waits in the same state: never loop
            raise StageFailure("review_fix_stuck", f"run {run_id} is still {state}")
        try:
            got = await _drain(transport, job, ctx, run_id, state)
        except Exception as exc:
            last = job.attempts >= job.max_attempts
            if not (_refused(exc) or last):
                raise
            await _call(transport, "review.fix_fail", {"run_id": run_id, "error": str(exc)[:500]})
            got = {"state": "failed"}
        runs.append({"id": run_id, "from": state, "state": str(got.get("state") or "")})
    summary = {"runs": [{"id": r["id"], "state": r["state"]} for r in runs]}
    return StageResult(
        output_hash=canonical_hash(summary),
        outcome="changed" if runs else "unchanged",
        summary=summary,
    )


IMPL = StageImpl(run=run)
