"""A machine whose storage check finds its libraries unreadable parks their jobs instead of
failing them (a dropped NFS mount once failed 54,979 thumbnails as item_permanent), and the
watchers release them once the check passes again."""

from __future__ import annotations

import uuid
from collections.abc import Callable
from datetime import timedelta
from typing import Any

import pytest

from maktaba_pipeline.db.jobs import DBConn, Job
from maktaba_pipeline.engine import failure_policy
from maktaba_pipeline.engine.context import StageContext, StageFailure
from maktaba_pipeline.engine.enqueue import enqueue_job
from maktaba_pipeline.engine.graph import StageResult
from maktaba_pipeline.engine.sql import dumps, is_pg, now
from maktaba_pipeline.engine.watchers import _storage_probes, watch_once
from maktaba_pipeline.runtime import Database
from tests.engine.factory import make_library, make_video
from tests.engine.toy import Recorder, drain, rows, setup

#: what the thumbnail stage raised on the live home while the mount was gone
MISSING = "thumbnail failed: [Errno 2] No such file or directory: '/Users/x/nas-nfs/a.mp4'"


def _report(read: str, libs: list[str] | None, *, age: timedelta = timedelta()) -> dict[str, Any]:
    rep: dict[str, Any] = {
        "read": read,
        "write": "skipped",
        "checked_at": (now() - age).isoformat().replace("+00:00", "Z"),
        "detail": "no sample of library x is readable here" if read == "error" else None,
    }
    if libs is not None:
        rep["unreadable"] = libs
    return rep


async def _set_home_report(db: Database, report: dict[str, Any]) -> None:
    await db.execute(
        "INSERT INTO instance_identity (id, instance_id, name) VALUES (1, $1, 'home')"
        " ON CONFLICT (id) DO NOTHING",
        str(uuid.uuid4()),
    )
    cast = "::jsonb" if is_pg(db) else ""
    await db.execute(f"UPDATE instance_identity SET storage = $1{cast} WHERE id = 1", dumps(report))


async def _fail(
    db: Database, report: Callable[[str], dict[str, Any]] | None = None
) -> tuple[Any, str]:
    """A video whose stage fails as the thumbnail did: its job row and its library.
    ``report(library)`` is this process's storage check, made before the job runs."""
    rec = Recorder()
    rt = await setup(db, rec)
    lib = await make_library(db)
    v = await make_video(db, lib)
    if report is not None:
        failure_policy.set_storage_report("home", report(str(lib)))

    async def boom(db_: DBConn, job: Job, ctx: StageContext) -> StageResult:
        raise StageFailure("file_missing", MISSING, retryable=False)

    rec.hooks["t_a"] = boom
    await enqueue_job(db, subject_kind="video", subject_id=v, stage="t_a")
    await drain(db, rt, max_jobs=1)
    return (await rows(db, "t_a"))[0], str(lib)


@pytest.fixture(autouse=True)
def _no_share_probe(monkeypatch: pytest.MonkeyPatch) -> None:
    """The share probe of the failure policy is the older rule: these tests are about the
    storage check alone."""
    monkeypatch.setattr(failure_policy, "_share_probes", False)


@pytest.mark.asyncio
async def test_unreadable_storage_parks_the_job_instead_of_failing_it(db: Database) -> None:
    row, _ = await _fail(db, lambda lib: _report("error", [lib]))
    assert row["state"] == "pending"
    assert row["parked_on"] == "dependency:storage:home"
    assert row["failure_class"] == "dependency:storage:home"
    assert row["attempts"] == 0


@pytest.mark.asyncio
async def test_a_home_worker_without_the_check_reads_the_homes_report(db: Database) -> None:
    """A home worker that leaves the share to the others has no check of its own: it reads
    the one the home reported (instance_identity.storage)."""
    lib = await make_library(db)
    await _set_home_report(db, _report("error", [str(lib)]))
    v = await make_video(db, lib)
    assert await failure_policy.storage_down(db, v) == "home"


@pytest.mark.asyncio
async def test_a_permission_denied_on_unreadable_storage_parks_too(db: Database) -> None:
    lib = await make_library(db)
    await _set_home_report(db, _report("error", None))  # a report without the list: whole home
    v = await make_video(db, lib)
    decision = await failure_policy.decide(
        db,
        stage="t_a",
        video_id=v,
        kind="error",
        message="[Errno 13] Permission denied: '/Users/x/nas-nfs/a.mp4'",
        retryable=True,
        attempts=1,
        max_attempts=3,
    )
    assert (decision.action, decision.parked_on) == ("park", "dependency:storage:home")


@pytest.mark.asyncio
@pytest.mark.parametrize(
    "report",
    [
        _report("ok", None),
        _report("error", ["another-library"]),
        _report("error", None, age=timedelta(hours=2)),  # an old report proves nothing
    ],
    ids=["readable", "another library", "old report"],
)
async def test_otherwise_a_missing_file_is_the_items(db: Database, report: dict[str, Any]) -> None:
    await _set_home_report(db, report)
    row, _ = await _fail(db)
    assert row["state"] == "failed" and row["failure_class"] == "item_permanent"


@pytest.mark.asyncio
async def test_a_node_before_its_first_check_never_reads_the_homes_tables(
    db: Database, monkeypatch: pytest.MonkeyPatch
) -> None:
    lib = await make_library(db)
    await _set_home_report(db, _report("error", None))
    v = await make_video(db, lib)
    failure_policy.set_storage_report("6d1f0c2e-0000-4000-8000-000000000001", None)
    assert await failure_policy.storage_down(db, v) is None
    # after its check, its own report decides
    failure_policy.set_storage_report(
        "6d1f0c2e-0000-4000-8000-000000000001", _report("error", [str(lib)])
    )
    assert await failure_policy.storage_down(db, v) == "6d1f0c2e-0000-4000-8000-000000000001"


@pytest.mark.asyncio
async def test_the_jobs_come_back_once_the_storage_reads_again(db: Database) -> None:
    lib = await make_library(db)
    await _set_home_report(db, _report("error", [str(lib)]))
    v = await make_video(db, lib)
    rec = Recorder()
    rt = await setup(db, rec)

    async def boom(db_: DBConn, job: Job, ctx: StageContext) -> StageResult:
        raise StageFailure("file_missing", MISSING, retryable=False)

    rec.hooks["t_a"] = boom
    await enqueue_job(db, subject_kind="video", subject_id=v, stage="t_a")
    await drain(db, rt, max_jobs=1)
    assert (await rows(db, "t_a"))[0]["parked_on"] == "dependency:storage:home"

    async def probes(db_: Any, *_: Any) -> dict[str, tuple[bool, str]]:
        return await _storage_probes(db_)

    # still unreadable: the round keeps them parked
    report = await watch_once(db, {}, probes=probes)
    assert report.health["dependency:storage:home"][0] is False
    assert report.released == {}
    # remounted: the next check passes and the round releases them
    await _set_home_report(db, _report("ok", None))
    report = await watch_once(db, {}, probes=probes)
    assert report.released == {"dependency:storage:home": 1}
    row = (await rows(db, "t_a"))[0]
    assert row["parked_on"] is None and row["state"] == "pending"
