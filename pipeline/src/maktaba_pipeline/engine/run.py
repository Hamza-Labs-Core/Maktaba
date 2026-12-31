"""Running one job through the engine (plan 06-11 section 6.1)."""

from __future__ import annotations

import asyncio
import traceback
from collections.abc import Mapping
from typing import Any

from ..cluster.agent import jobs as job_events
from ..db import claim_owner
from ..db.jobs import Job
from ..db.jobs_state import (
    USER_PAUSED,
    StageError,
    mark_cancelled,
    mark_failed_or_retry,
    mark_paused,
)
from ..log import get_logger
from . import library_access
from .context import JobCancelled, JobDeferred, JobPaused, StageContext, StageFailure
from .events import job_ref, log_event, publish
from .graph import GraphViolation, StageDef, StageResult
from .propagate import finalize_success, last_success
from .quiet import QUIET_REASON, QuietHours
from .quiet import hold_seconds as quiet_hold_seconds
from .sql import now, to_ts
from .stages.registry import get_impl

__all__ = ["execute"]

_log = get_logger()


async def _mark_running(db: Any, job: Job) -> bool:
    row = await db.fetchrow(
        "UPDATE processing_jobs SET state = 'running', started_at = $2"
        " WHERE id = $1 AND state IN ('claimed', 'resuming') RETURNING id",
        job.id,
        to_ts(db, now()),
    )
    return row is not None


async def execute(
    db: Any,
    job: Job,
    *,
    stage: StageDef,
    graph: Mapping[str, StageDef],
    ctx: StageContext,
) -> None:
    """Skip check, handler, then propagation. Failures go through ``mark_failed_or_retry``.

    Every step of the job's life is also reported to the cluster agent (``job`` events,
    design-agent.md section 3); a job that ends without a result (the worker stopped,
    the database went away) is reported as such."""
    try:
        await _execute(db, job, stage=stage, graph=graph, ctx=ctx)
    except asyncio.CancelledError:
        job_events.finished(
            job.id,
            "paused",
            outcome=job_events.failure("interrupted", "worker stopping", retryable=True),
        )
        raise
    finally:
        job_events.finished(
            job.id, "failed", outcome=job_events.failure("interrupted", "no result", retryable=True)
        )


async def _execute(
    db: Any,
    job: Job,
    *,
    stage: StageDef,
    graph: Mapping[str, StageDef],
    ctx: StageContext,
) -> None:
    impl = get_impl(stage.name)
    native = await _native_impl(db, stage.name, impl)
    if native is not None:
        impl = native
    if impl is None or impl.run is None:
        job_events.claimed(job)
        await mark_failed_or_retry(
            db,
            job_id=job.id,
            error=StageError(
                kind="dispatch_unknown_stage",
                message=f"no handler registered for stage {stage.name}",
                retryable=False,
            ),
        )
        job_events.finished(
            job.id,
            "failed",
            outcome=job_events.failure("dispatch_unknown_stage", stage.name, retryable=False),
        )
        return
    if not await _mark_running(db, job):
        return  # cancelled or reaped between claim and start
    job_events.claimed(job)

    try:
        # story 59.03: a stage that writes the library does not run on a read-only one, and
        # no scan runs on a library whose folders cannot be listed
        why = await library_access.refusal(
            db, stage=stage.name, subject_kind=job.subject_kind, subject_id=job.subject.id
        )
        if why is not None:
            raise StageFailure(why[0], why[1], retryable=False)
        # Epic 59 story 59.02: heavy work this machine claims outside its quiet hours is
        # given back until the window opens (engine/quiet.py)
        wait = await quiet_hold_seconds(db, job)
        if wait > 0:
            window = QuietHours.from_env()
            start = window.start_text if window is not None else ""
            raise JobDeferred(f"{QUIET_REASON}:{start}", wait)
        input_hash: str | None = None
        if impl.input_fingerprint is not None:
            input_hash = await impl.input_fingerprint(db, job.subject)
            if input_hash is not None and not (job.force or job.force_cascade):
                prev = await last_success(db, job)
                if (
                    prev is not None
                    and prev["stage_version"] == stage.version
                    and prev["input_hash"] is not None
                    and (
                        impl.still_current(job, str(prev["input_hash"]), input_hash)
                        if impl.still_current is not None
                        else prev["input_hash"] == input_hash
                    )
                ):
                    await finalize_success(
                        db,
                        job,
                        stage,
                        graph,
                        output_hash=str(prev["output_hash"]),
                        outcome=None,
                        # what the result answers stays recorded (a transcript without
                        # its second listen stays one)
                        input_hash=str(prev["input_hash"]),
                        skipped_from=prev,
                    )
                    job_events.finished(job.id, "skipped")
                    return

        ref = await job_ref(db, job.id)
        if ref is not None:
            job_events.tracker().set_title(job.id, ref.get("subject_label"))
        await publish(db, "job.started", {"job": ref})
        await log_event(
            db,
            job_id=job.id,
            subject_kind=job.subject_kind,
            subject_id=job.subject.id,
            library_id=job.library_id,
            stage=stage.name,
            level="debug",
            kind="claimed",
            message=f"started by {job.claimed_by or 'worker'}",
        )
        await _review_gate(db, stage.name, ctx)
        result: StageResult = await impl.run(db, job, ctx)
        for level, message, data in result.log:
            await ctx.log(level, message, data)
        await finalize_success(
            db,
            job,
            stage,
            graph,
            output_hash=result.output_hash,
            outcome=result.outcome,
            input_hash=result.input_hash or input_hash,
            changed_subjects=result.changed_subjects,
            requests=result.requests,
            summary=(
                {**(result.summary or {}), "review_digests": ctx.review_digests}
                if ctx.review_digests
                else result.summary
            ),
        )
        job_events.finished(job.id, "done", output=result.summary)
        refused = (result.summary or {}).get("write_refused")
        if refused:
            # a write the stage worked around (subtitles kept in the database): recorded when
            # the library was thought writable, so the household sees which folder
            await _write_refused(db, job, str(refused), expected=False)
    except JobCancelled:
        await mark_cancelled(db, job_id=job.id)
        job_events.finished(
            job.id, "failed", outcome=job_events.failure("cancelled", None, retryable=False)
        )
    except JobPaused:
        await _pause(db, job)
    except JobDeferred as exc:
        await _defer(db, job, stage, exc)
        job_events.finished(
            job.id, "deferred", outcome=job_events.failure("deferred", exc.reason, retryable=True)
        )
    except StageFailure as exc:
        _log.warning(
            "stage_failed",
            job_id=job.id,
            stage=stage.name,
            subject_id=job.subject.id,
            kind=exc.kind,
            retryable=exc.retryable,
            error=exc.message,
        )
        if exc.kind == "nas_readonly":
            await _write_refused(db, job, exc.message.split(": ", 1)[0], expected=True)
        await _fail(
            db,
            job,
            stage,
            StageError(
                kind=exc.kind,
                message=exc.message,
                traceback=traceback.format_exc(),
                retryable=exc.retryable,
            ),
        )
        job_events.finished(
            job.id,
            "failed",
            outcome=job_events.failure(exc.kind, exc.message, retryable=exc.retryable),
        )
    except GraphViolation as exc:
        _log.warning(
            "stage_failed",
            job_id=job.id,
            stage=stage.name,
            subject_id=job.subject.id,
            kind="graph_violation",
            retryable=False,
            error=str(exc),
        )
        await _fail(
            db, job, stage, StageError(kind="graph_violation", message=str(exc), retryable=False)
        )
        job_events.finished(
            job.id,
            "failed",
            outcome=job_events.failure("graph_violation", str(exc), retryable=False),
        )
    except Exception as exc:  # noqa: BLE001 - every handler failure becomes a classified job failure
        _log.exception("stage_handler_failed", job_id=job.id, stage=stage.name)
        if isinstance(exc, PermissionError):
            await _write_refused(db, job, str(exc.filename or ""), expected=True)
        await _fail(
            db,
            job,
            stage,
            StageError(
                kind=type(exc).__name__,
                message=str(exc),
                traceback=traceback.format_exc(),
                retryable=True,
            ),
        )
        job_events.finished(
            job.id,
            "failed",
            outcome=job_events.failure(type(exc).__name__, str(exc), retryable=True),
        )


async def _review_gate(db: Any, stage: str, ctx: StageContext) -> None:
    """The home's switches a stage follows: review's, for a stage whose commit applies the
    correction rules (Epic 62 story 62.10), and the light Arabic listener's for
    ``transcribe`` and ``second_listen`` (Epic 54 story 54.55): read here, by the worker, and
    carried in the job's frame to the plugin runner (only the frame reaches it, no
    process-wide state)."""
    from ..components.stages import (
        LIGHT_LISTENER_STAGES,
        REVIEW_GATED_STAGES,
        review_on,
        tinyasr_on,
    )

    if stage in REVIEW_GATED_STAGES:
        ctx.review_on = await review_on(db)
    if stage in LIGHT_LISTENER_STAGES:
        ctx.tinyasr_on = await tinyasr_on(db)


async def _write_refused(db: Any, job: Job, path: str, *, expected: bool) -> None:
    """Record a write refused with a permission error against the job's library (story
    59.03). ``expected`` False: only when the library was thought writable (a read-only
    library's refusals are what its access already says)."""
    kind, sid = job.subject_kind, job.subject.id
    if not expected:
        access = await library_access.access_of(db, subject_kind=kind, subject_id=sid)
        if access in library_access.READ_ONLY:
            return
    lib = job.library_id or await library_access.library_of(db, subject_kind=kind, subject_id=sid)
    await library_access.record_write_failure(db, library_id=lib, path=path)


async def _native_impl(db: Any, name: str, inproc: Any) -> Any:
    """The plugin runner's implementation of a first-party stage whose ``job_stages.impl``
    is ``plugin`` and whose runner serves on this machine (Epic 54, story 54.25 §3); None:
    in-process. A statement the plugin did not register, or a file the runner's sandbox
    refused, runs that job in-process."""
    from ..plugins import firstparty

    if firstparty.by_stage(name) is None:
        return None
    from dataclasses import replace

    from ..plugins import native

    choice = await native.choose(db, name)
    if choice.impl != "plugin":
        if choice.why == "sqlite":
            native.count_fallback(name, choice.why)  # every job of a SQLite home: no parity
        elif choice.why:
            native.note_fallback(name, choice.why)
        return None

    async def run(db: Any, job: Job, ctx: StageContext) -> StageResult:
        try:
            return await native.run_native(db, job, ctx)
        except (native.Unregistered, native.SandboxRefused) as exc:
            native.note_fallback(
                name, "unregistered" if isinstance(exc, native.Unregistered) else "sandbox_refused"
            )
            if isinstance(exc, native.Unregistered):
                _log.error(
                    "plugin_statement_unregistered", job_id=job.id, stage=name, error=str(exc)
                )
            else:
                _log.warning("plugin_sandbox_refused", job_id=job.id, stage=name, error=str(exc))
            if inproc is None or inproc.run is None:
                raise
            result: StageResult = await inproc.run(db, job, ctx)
            return result

    if inproc is None:
        return None
    fp_ok, _ = await native.serving_group("fp", name)
    return replace(
        inproc,
        run=run,
        input_fingerprint=(
            native.fingerprint_fn(name, "input", inproc.input_fingerprint)
            if fp_ok
            else inproc.input_fingerprint
        ),
    )


async def _fail(db: Any, job: Job, stage: StageDef, error: StageError) -> None:
    """``mark_failed_or_retry``, then one line saying what became of the job: retried
    (``pending``), parked, failed for good, or ``noop`` (the row had already left the
    live states: force-paused, cancelled, reaped)."""
    outcome = await mark_failed_or_retry(db, job_id=job.id, error=error)
    if outcome.state == "noop":
        _log.info("stage_failure_noop", job_id=job.id, stage=stage.name, kind=error.kind)
        return
    _log.warning(
        "stage_failure_outcome",
        job_id=job.id,
        stage=stage.name,
        kind=error.kind,
        state=outcome.state,
        outcome=(
            "parked" if outcome.parked_on else "retry" if outcome.state == "pending" else "terminal"
        ),
        not_before=outcome.not_before.isoformat() if outcome.not_before else None,
        failure_class=outcome.failure_class,
        parked_on=outcome.parked_on,
    )


async def _pause(db: Any, job: Job) -> None:
    """The stage stopped where it was asked to: ``paused``, for the reason whoever asked
    left on the row (the operator, a worker stopping, its component turned off)."""
    row = await db.fetchrow(
        "SELECT paused_reason, last_segment_end_sec FROM processing_jobs WHERE id = $1", job.id
    )
    reason = str((row["paused_reason"] if row is not None else None) or "shutdown")
    at_sec = float((row["last_segment_end_sec"] if row is not None else None) or 0.0)
    await mark_paused(db, job_id=job.id, at_sec=at_sec, reason=reason)
    job_events.finished(
        job.id, "paused", outcome=job_events.failure("paused", reason, retryable=True)
    )


async def _defer(db: Any, job: Job, stage: StageDef, exc: JobDeferred) -> None:
    """Back to ``paused`` (claiming it again is no new attempt), not before the retry time.
    An operator's pause already on the row stays theirs."""
    from datetime import timedelta

    at = now()
    await db.execute(
        "UPDATE processing_jobs SET state = 'paused', paused_at = $2,"
        f" paused_reason = CASE WHEN {USER_PAUSED} THEN paused_reason ELSE $3 END,"
        f" pause_requested = {USER_PAUSED},"
        " claimed_by = NULL, not_before = $4"
        " WHERE id = $1 AND state IN ('claimed', 'running', 'resuming')"
        f" AND {claim_owner.guard(db, 5)}",
        job.id,
        to_ts(db, at),
        exc.reason,
        to_ts(db, at + timedelta(seconds=exc.retry_after_sec)),
        claim_owner.current(),
    )
    await log_event(
        db,
        job_id=job.id,
        subject_kind=job.subject_kind,
        subject_id=job.subject.id,
        library_id=job.library_id,
        stage=stage.name,
        level="warn",
        kind="paused",
        message=f"given back for {round(exc.retry_after_sec)} s: {exc.reason}",
    )
