"""The claim loop reads the served set on every poll (design section 5)."""

from __future__ import annotations

import asyncio

import pytest

from maktaba_pipeline.db.jobs import Job
from maktaba_pipeline.engine import pace
from maktaba_pipeline.engine.enqueue import enqueue_job
from maktaba_pipeline.pipeline.runner import ClaimLoop, WorkerConfig, local_pool_size
from maktaba_pipeline.runtime import Database
from tests.engine.factory import make_library, make_video

#: every wait here ends within this: a claim or dispatch that never returns fails the test
#: with its traceback instead of holding the run until the job's limit (the Windows cluster
#: job sat 15 minutes in one of these with no output, PR #831)
BOUND_SEC = 30.0


@pytest.mark.asyncio
async def test_the_served_set_changes_between_polls(db: Database) -> None:
    lib = await make_library(db)
    for _ in range(2):
        v = await make_video(db, lib)
        await enqueue_job(db, subject_kind="video", subject_id=v, stage="probe")
    served: tuple[str, ...] = ()
    claimed: list[int] = []

    async def dispatch(job: Job) -> None:
        claimed.append(job.id)

    cfg = WorkerConfig(
        supported_stages=(),  # empty at start (for example draining): allowed when dynamic
        pool_mode=True,
        stage_pools={"probe": "nas_read", "tag": "cpu"},
        dynamic_stages=lambda: served,
    )
    loop = ClaimLoop(db, cfg, dispatch)
    in_flight: set[asyncio.Task[None]] = set()
    async with asyncio.timeout(BOUND_SEC):
        assert await loop._drain(in_flight) == 0
        served = ("tag",)
        assert await loop._drain(in_flight) == 0
        served = ("probe", "tag")
        assert await loop._drain(in_flight) == 2
        await asyncio.gather(*in_flight)
    assert len(claimed) == 2


@pytest.mark.asyncio
async def test_the_loop_passes_over_what_waits_until_nobody_is_watching(
    db: Database, monkeypatch: pytest.MonkeyPatch
) -> None:
    """Story 54.54: a held stage's jobs stay pending while another stage of the same pool
    goes on; once it is let go they run."""
    lib = await make_library(db)
    for stage in ("probe", "thumbnail"):
        v = await make_video(db, lib)
        await enqueue_job(db, subject_kind="video", subject_id=v, stage=stage)
    held = ["thumbnail"]

    async def answer(_db: object, _stages: object) -> list[str]:
        return list(held)

    monkeypatch.setattr(pace, "held_stages", answer)
    monkeypatch.setattr(pace, "FRESH_S", 0.0)
    claimed: list[str] = []

    async def dispatch(job: Job) -> None:
        claimed.append(str(job.stage))

    cfg = WorkerConfig(
        supported_stages=(),
        pool_mode=True,
        stage_pools={"probe": "nas_read", "thumbnail": "nas_read"},
        dynamic_stages=lambda: ("probe", "thumbnail"),
    )
    loop = ClaimLoop(db, cfg, dispatch)
    in_flight: set[asyncio.Task[None]] = set()
    async with asyncio.timeout(BOUND_SEC):
        assert await loop._drain(in_flight) == 1
        held.clear()
        assert await loop._drain(in_flight) == 1
        await asyncio.gather(*in_flight)
    assert claimed == ["probe", "thumbnail"]


@pytest.mark.asyncio
async def test_a_pool_whose_jobs_end_at_once_does_not_starve_the_next(db: Database) -> None:
    """Probes that end before the next claim kept a nas_read slot free at every claim:
    the loop stayed in that pool and never reached the next one (live, 2026-10-25:
    1094 probes and not one Plex, link or tag job)."""
    lib = await make_library(db)
    for _ in range(6):
        v = await make_video(db, lib)
        await enqueue_job(db, subject_kind="video", subject_id=v, stage="probe")
    other = await make_video(db, lib)
    await enqueue_job(db, subject_kind="video", subject_id=other, stage="link")
    claimed: list[str] = []

    async def dispatch(job: Job) -> None:
        # the job ends at once, freeing its slot before the next claim
        claimed.append(str(job.stage))
        await db.execute("UPDATE processing_jobs SET state = 'done' WHERE id = $1", job.id)

    cfg = WorkerConfig(
        supported_stages=("probe", "link"),
        pool_mode=True,
        stage_pools={"probe": "nas_read", "link": "cpu"},
    )
    loop = ClaimLoop(db, cfg, dispatch)
    in_flight: set[asyncio.Task[None]] = set()
    async with asyncio.timeout(BOUND_SEC):
        await loop._drain(in_flight)
        await asyncio.gather(*in_flight)
    # one pass: the link job ran, and nas_read gave up no more than its size
    assert "link" in claimed
    nas = await db.fetchval(
        "SELECT COALESCE(size, default_size) FROM worker_pools WHERE pool = 'nas_read'"
    )
    assert claimed.count("probe") <= nas


@pytest.mark.asyncio
async def test_a_gpu_node_takes_its_own_gpu_batch_not_the_cluster_pool(
    db: Database, monkeypatch: pytest.MonkeyPatch
) -> None:
    """The gpu pool is per worker, and the cluster's size was set for the home's GPU (2 on
    the live Mac): a Windows worker on an 8 GB RTX 2080 SUPER, whose supervisor sized a
    batch of 8 from that GPU (MAKTABA_POOL_GPU), takes 8 transcribe jobs at once, the
    batch its Whisper decodes together; without its own size, the cluster's."""
    lib = await make_library(db)
    for _ in range(10):
        v = await make_video(db, lib)
        await enqueue_job(db, subject_kind="video", subject_id=v, stage="transcribe")
    await db.execute("UPDATE worker_pools SET size = 2 WHERE pool = 'gpu'")
    release = asyncio.Event()

    async def dispatch(job: Job) -> None:
        await release.wait()  # a file in flight holds its slot

    def loop_for() -> ClaimLoop:
        cfg = WorkerConfig(
            supported_stages=("transcribe",), pool_mode=True, stage_pools={"transcribe": "gpu"}
        )
        return ClaimLoop(db, cfg, dispatch)

    monkeypatch.setenv("MAKTABA_POOL_GPU", "8")
    in_flight: set[asyncio.Task[None]] = set()
    async with asyncio.timeout(BOUND_SEC):
        assert await loop_for()._drain(in_flight) == 8
        release.set()
        await asyncio.gather(*in_flight)
    assert local_pool_size("gpu") == 8
    monkeypatch.setenv("MAKTABA_POOL_GPU", "0")  # not a size: the cluster's
    assert local_pool_size("gpu") is None
    monkeypatch.delenv("MAKTABA_POOL_GPU")
    assert local_pool_size("gpu") is None


@pytest.mark.asyncio
async def test_without_its_own_size_a_worker_takes_the_cluster_pool(db: Database) -> None:
    lib = await make_library(db)
    for _ in range(4):
        v = await make_video(db, lib)
        await enqueue_job(db, subject_kind="video", subject_id=v, stage="transcribe")
    await db.execute("UPDATE worker_pools SET size = 2 WHERE pool = 'gpu'")
    release = asyncio.Event()

    async def dispatch(job: Job) -> None:
        await release.wait()

    cfg = WorkerConfig(
        supported_stages=("transcribe",), pool_mode=True, stage_pools={"transcribe": "gpu"}
    )
    in_flight: set[asyncio.Task[None]] = set()
    async with asyncio.timeout(BOUND_SEC):
        assert await ClaimLoop(db, cfg, dispatch)._drain(in_flight) == 2
        release.set()
        await asyncio.gather(*in_flight)


def test_an_empty_static_set_is_still_refused() -> None:
    with pytest.raises(ValueError):
        WorkerConfig(supported_stages=())
