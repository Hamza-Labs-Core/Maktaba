"""What only the engine writes, asked of the worker by a plugin's job (Epic 54 wave 5,
plugins/native.py): queuing a job, a duplicate group's merge, a restored video's state. The
worker checks each against the job; a request outside it is refused (plugin_scope)."""

from __future__ import annotations

import json
import os
import subprocess
import sys
import textwrap
import uuid
from pathlib import Path
from types import SimpleNamespace
from typing import Any

import pytest

from maktaba_pipeline.engine.graph import Subject, get_stage
from maktaba_pipeline.engine.sql import dumps, is_pg
from maktaba_pipeline.plugins import native
from maktaba_pipeline.runtime import Database
from maktaba_pipeline.thumbnail import small
from tests.engine.factory import make_library, make_video

pytestmark = pytest.mark.asyncio


def _ctx(stage: str, lib: Any, subject: Any = None, kind: str = "library") -> Any:
    job = SimpleNamespace(library_id=lib, subject=Subject(kind=kind, id=subject or lib))  # type: ignore[arg-type]
    return SimpleNamespace(job=job, stage=get_stage(stage))


async def test_a_plugin_queues_its_neighbour_for_a_video_of_its_library(db: Database) -> None:
    from maktaba_pipeline.engine.graph import bound_graph
    from maktaba_pipeline.engine.sync import sync_graph

    await sync_graph(db, bound_graph())
    lib = await make_library(db)
    v = await make_video(db, lib)
    got = await native._relayed_enqueue(
        db, _ctx("dedup_scan", lib), {"stage": "convert_mp4", "subject_kind": "video",
                                       "subject_id": str(v)},
    )  # fmt: skip
    assert got["job_id"] is not None


async def test_a_stage_it_may_not_queue_or_another_librarys_video_is_refused(db: Database) -> None:
    lib, other = await make_library(db), await make_library(db)
    v = await make_video(db, other)
    with pytest.raises(native.EnqueueRefused, match="plugin_scope"):
        await native._relayed_enqueue(
            db, _ctx("dedup_scan", lib), {"stage": "transcribe", "subject_kind": "video",
                                           "subject_id": str(v)},
        )  # fmt: skip
    with pytest.raises(native.EnqueueRefused, match="not of this job's library"):
        await native._relayed_enqueue(
            db, _ctx("dedup_scan", lib), {"stage": "dedup_scan", "subject_kind": "video",
                                           "subject_id": str(v)},
        )  # fmt: skip


async def test_a_merge_of_another_group_or_of_strangers_is_refused(db: Database) -> None:
    lib = await make_library(db)
    a, b = await make_video(db, lib), await make_video(db, lib)
    gid = "00000000-0000-4000-8000-000000000054"
    ctx = _ctx("dedup_apply", lib, subject=gid, kind="dup_group")
    with pytest.raises(native.EnqueueRefused, match="not this job's"):
        await native._relayed_dedup_commit(
            db, ctx, {"group_id": "00000000-0000-4000-8000-000000000055", "keeper": str(a),
                      "losers": [str(b)], "keeper_library": str(lib)},
        )  # fmt: skip
    with pytest.raises(native.EnqueueRefused, match="not the members"):
        await native._relayed_dedup_commit(
            db, ctx, {"group_id": gid, "keeper": str(a), "losers": [str(b)],
                      "keeper_library": str(lib)},
        )  # fmt: skip


async def test_a_merge_moves_rows_only_to_the_keepers_own_library(db: Database) -> None:
    """README §15.12: keeper_library is where the losers' rows go; another library (or the
    keeper's in another form of its id) is checked as a uuid."""
    lib, other = await make_library(db), await make_library(db)
    a, b = await make_video(db, lib), await make_video(db, lib)
    gid = "00000000-0000-4000-8000-000000000056"
    await db.execute(
        "INSERT INTO duplicate_groups (id, library_id, tier, members_key)"
        " VALUES ($1, $2, 'exact', 'k')",
        gid,
        str(lib),
    )
    for v in (a, b):
        await db.execute(
            "INSERT INTO duplicate_members (group_id, video_id, path) VALUES ($1, $2, '/p')",
            gid,
            str(v),
        )
    ctx = _ctx("dedup_apply", lib, subject=gid, kind="dup_group")
    with pytest.raises(native.EnqueueRefused, match="not the keeper's library"):
        await native._relayed_dedup_commit(
            db, ctx, {"group_id": gid, "keeper": str(a), "losers": [str(b)],
                      "keeper_library": str(other)},
        )  # fmt: skip
    assert native._same_id(str(lib).upper(), lib) and not native._same_id(str(other), lib)


def _job_ctx(lib: Any, video: Any) -> Any:
    job = SimpleNamespace(
        id=7,
        subject_kind="video",
        subject=Subject(kind="video", id=video),
        library_id=lib,
        stage="transcribe",
    )
    return SimpleNamespace(job=job, stage=get_stage("transcribe"))


async def test_a_job_event_is_only_of_the_plugins_own_job() -> None:
    """README §15.12: the worker writes job events for a plugin's job; one naming another
    job, subject, library or stage is refused, and the job's own values are written."""
    lib, video = "8f0e7c38-6c2e-4b8f-9d61-1a2b3c4d5e6f", "1b2c3d4e-5f60-4718-9a2b-3c4d5e6f7081"
    ctx = _job_ctx(lib, video)
    own = {
        "job_id": 7, "subject_kind": "video", "subject_id": video, "library_id": lib,
        "stage": "transcribe", "level": "info", "kind": "step", "message": "m",
    }  # fmt: skip
    got = native._own_job_event(ctx, {**own, "subject_id": video.upper()})
    assert got["subject_id"] == video and got["job_id"] == 7
    for k, v in (
        ("job_id", 8),
        ("subject_id", "2b2c3d4e-5f60-4718-9a2b-3c4d5e6f7081"),
        ("library_id", "9f0e7c38-6c2e-4b8f-9d61-1a2b3c4d5e6f"),
        ("library_id", None),
        ("subject_kind", "library"),
        ("stage", "second_listen"),
    ):
        with pytest.raises(native.EnqueueRefused, match="plugin_scope"):
            native._own_job_event(ctx, {**own, k: v})


async def test_a_job_ref_is_only_of_the_plugins_own_job() -> None:
    """README §15.12: ``job_ref`` reads a job's state, subject and library through the
    worker; a plugin's job reads its own only."""
    ctx = _job_ctx("8f0e7c38-6c2e-4b8f-9d61-1a2b3c4d5e6f", "1b2c3d4e-5f60-4718-9a2b-3c4d5e6f7081")
    assert native._own_job_id(ctx, 7) == 7
    assert native._own_job_id(ctx, "7") == 7
    for other in (8, "8", None, "seven", 0):
        with pytest.raises(native.EnqueueRefused, match="plugin_scope"):
            native._own_job_id(ctx, other)


async def test_the_job_ref_op_refuses_another_job() -> None:
    """The relay op itself: another job's id is refused before any read."""

    class NoDB:
        engine_relay = None

        async def fetchrow(self, *a: Any) -> Any:
            raise AssertionError("another job's row was read")

    ctx = _job_ctx("8f0e7c38-6c2e-4b8f-9d61-1a2b3c4d5e6f", "1b2c3d4e-5f60-4718-9a2b-3c4d5e6f7081")
    handle = native.engine_handler(NoDB(), ctx)
    with pytest.raises(native.EnqueueRefused, match="plugin_scope"):
        await handle("job_ref", {"job_id": 8})


async def test_only_a_superseded_video_of_the_library_comes_back(db: Database) -> None:
    lib = await make_library(db)
    v = await make_video(db, lib)
    with pytest.raises(native.EnqueueRefused, match="not a superseded video"):
        await native._relayed_unsupersede(
            db, _ctx("file_restore", lib), {"video_id": str(v), "state": "ready"}
        )


async def test_a_download_starts_its_new_videos_pipeline(db: Database) -> None:
    """youtube_fetch queues probe for a video it downloaded, as the scanner does."""
    from maktaba_pipeline.engine.graph import bound_graph
    from maktaba_pipeline.engine.sync import sync_graph

    await sync_graph(db, bound_graph())
    lib = await make_library(db)
    v = await make_video(db, lib)
    got = await native._relayed_enqueue(
        db, _ctx("youtube_fetch", lib), {"stage": "probe", "subject_kind": "video",
                                          "subject_id": str(v)},
    )  # fmt: skip
    assert got["job_id"] is not None


async def test_only_tv_swap_commits_and_only_its_own_change(db: Database) -> None:
    """The swap commit and the rollback (story 54.34) are the worker's: asked by another
    stage they are refused, and the change is always the job's own payload's."""
    ctx = SimpleNamespace(
        job=SimpleNamespace(id=7, stage="tv_stage", payload={"change_id": "x"}),
    )
    with pytest.raises(native.EnqueueRefused, match="tv_commit is tv_swap's"):
        await native._relayed_tv(db, ctx, "tv_commit")
    with pytest.raises(native.EnqueueRefused, match="tv_rollback is tv_rollback's"):
        await native._relayed_tv(db, ctx, "tv_rollback")
    # tv_swap for a change that is not swapping: the lookup comes back, nothing is written
    ctx.job.stage = "tv_swap"
    ctx.job.payload = {"change_id": "00000000-0000-4000-8000-000000000077"}
    got = await native._relayed_tv(db, ctx, "tv_commit")
    assert set(got) == {"lookup"}
    ctx.job.payload = {}
    assert await native._relayed_tv(db, ctx, "tv_commit") == {
        "lookup": "no change_id in the job's payload"
    }


async def test_the_areas_carry_the_reports_and_the_channels_art(
    db: Database, tmp_path: Any, monkeypatch: pytest.MonkeyPatch
) -> None:
    """tv.maktaba.livetv (story 54.34) writes the plan's page to the reports folder and reads
    the channels' art: what an admin uploaded and the folders the planner's rules name."""
    import os

    from maktaba_pipeline.engine.sql import dumps

    monkeypatch.setenv("MAKTABA_REVIEWS_ROOT", str(tmp_path / "reviews"))
    monkeypatch.setenv("MAKTABA_DATA_DIR", str(tmp_path / "data"))
    await db.execute(
        "INSERT INTO app_settings (key, value) VALUES ('rules.planner', $1)",
        dumps({"dz_logo_dir": str(tmp_path / "logos"),
               "dz_watermark_file": str(tmp_path / "marks" / "corner.png")}),
    )  # fmt: skip
    doc = await native.areas_doc(db)
    real = os.path.realpath
    assert doc["data.review"] == real(tmp_path / "reviews")
    assert doc["data.channels"].split(";") == sorted(
        real(tmp_path / p) for p in ("data/channel-art", "logos", "marks")
    )


def _video_job(stage: str, lib: Any, video: Any) -> Any:
    job = SimpleNamespace(
        stage=stage, library_id=lib, video_id=video, subject=Subject(kind="video", id=video)
    )
    return SimpleNamespace(job=job, stage=get_stage(stage))


def _lib_job(stage: str, lib: Any) -> Any:
    job = SimpleNamespace(stage=stage, library_id=lib, subject=Subject(kind="library", id=lib))
    return SimpleNamespace(job=job, stage=get_stage(stage))


async def test_probe_advances_only_its_own_video_by_its_own_trigger(db: Database) -> None:
    """Only the engine writes ``videos.state`` (story 54.36): the worker applies probe's
    transition for the job's video; another video, or another stage's trigger, is refused
    and the state stays as it was."""
    if db.dialect != "postgres":
        pytest.skip("the runners, and so the relayed advance, need Postgres")
    lib = await make_library(db)
    v, other = await make_video(db, lib), await make_video(db, lib)
    ctx = _video_job("probe", lib, v)
    with pytest.raises(native.EnqueueRefused, match="plugin_scope: video"):
        await native._relayed_advance(
            db, ctx, {"video_id": str(other), "trigger": "probe", "outcome": "ok"}
        )
    with pytest.raises(native.EnqueueRefused, match="may not advance a video by 'thumbnail'"):
        await native._relayed_advance(
            db, ctx, {"video_id": str(v), "trigger": "thumbnail", "outcome": "ok"}
        )
    with pytest.raises(native.EnqueueRefused, match="link may not advance"):
        await native._relayed_advance(
            db, _video_job("link", lib, v),
            {"video_id": str(v), "trigger": "probe", "outcome": "ok"},
        )  # fmt: skip
    states = await db.fetch("SELECT DISTINCT state FROM videos")
    assert [r["state"] for r in states] == ["discovered"]
    got = await native._relayed_advance(
        db, ctx, {"video_id": str(v), "trigger": "probe", "outcome": "ok"}
    )
    assert got == {"state": "probed"}
    assert await db.fetchval("SELECT state FROM videos WHERE id = $1", str(v)) == "probed"
    assert await db.fetchval("SELECT state FROM videos WHERE id = $1", str(other)) == "discovered"


async def test_a_failed_stage_is_queued_again_only_for_the_jobs_video_or_library(
    db: Database,
) -> None:
    """access_check queues its own video's failed stages again, scan a video of its library
    (a missing file found again); another library's video, or another stage, is refused."""
    from maktaba_pipeline.engine.graph import bound_graph
    from maktaba_pipeline.engine.sync import sync_graph

    await sync_graph(db, bound_graph())
    lib, far = await make_library(db), await make_library(db)
    v, stranger = await make_video(db, lib), await make_video(db, far)
    for vid in (v, stranger):
        await db.execute(
            "INSERT INTO processing_jobs (subject_kind, subject_id, video_id, stage, state)"
            " VALUES ('video', $1, $1, 'thumb_hash', 'failed')",
            str(vid),
        )
    with pytest.raises(native.EnqueueRefused, match="access_check may not queue"):
        await native._relayed_requeue_failed(
            db, _video_job("access_check", lib, v), {"video_id": str(stranger), "why": "x"}
        )
    with pytest.raises(native.EnqueueRefused, match="scan may not queue"):
        await native._relayed_requeue_failed(
            db, _lib_job("scan", lib), {"video_id": str(stranger), "why": "x"}
        )
    with pytest.raises(native.EnqueueRefused, match="link may not queue"):
        await native._relayed_requeue_failed(
            db, _video_job("link", lib, v), {"video_id": str(v), "why": "x"}
        )
    assert await db.fetchval("SELECT count(*) FROM processing_jobs WHERE state = 'pending'") == 0
    got = await native._relayed_requeue_failed(
        db, _video_job("access_check", lib, v), {"video_id": str(v), "why": "file_readable"}
    )
    assert got == ["thumb_hash"]
    # scan, for a video of its library: its latest thumb_hash is now the pending one, so
    # nothing is queued twice
    got = await native._relayed_requeue_failed(
        db, _lib_job("scan", lib), {"video_id": str(v), "why": "file_found_again"}
    )
    assert got == []
    pending = await db.fetch(
        "SELECT subject_id FROM processing_jobs WHERE state = 'pending' AND stage = 'thumb_hash'"
    )
    assert {str(r["subject_id"]) for r in pending} == {str(v)}


async def test_word_checks_plan_cancels_only_its_own_librarys_backfill(db: Database) -> None:
    """tv.maktaba.review (story 62.07): word_check's planning job cancels its library's
    waiting backfill jobs through the worker; another library's, a video job's or another
    stage's ask is refused, and a job that is not a backfill is left."""
    from maktaba_pipeline.engine.graph import bound_graph
    from maktaba_pipeline.engine.sync import sync_graph

    await sync_graph(db, bound_graph())
    lib, far = await make_library(db), await make_library(db)
    v, stranger = await make_video(db, lib), await make_video(db, far)
    for vid, owner in ((v, lib), (stranger, far)):
        await db.execute(
            "INSERT INTO processing_jobs (subject_kind, subject_id, video_id, library_id, stage,"
            " state, payload) VALUES ('video', $1, $1, $2, 'word_check', 'pending', $3)",
            str(vid), str(owner), dumps({"backfill": True}),
        )  # fmt: skip
    await db.execute(
        "INSERT INTO processing_jobs (subject_kind, subject_id, video_id, library_id, stage,"
        " state) VALUES ('library', $1, NULL, $1, 'word_check', 'pending')",
        str(lib),
    )
    with pytest.raises(native.EnqueueRefused, match="may not cancel"):
        await native._relayed_cancel_backfill(
            db, _lib_job("word_check", lib), {"library_id": str(far)}
        )
    with pytest.raises(native.EnqueueRefused, match="may not cancel"):
        await native._relayed_cancel_backfill(
            db, _video_job("word_check", lib, v), {"library_id": str(lib)}
        )
    with pytest.raises(native.EnqueueRefused, match="may not cancel"):
        await native._relayed_cancel_backfill(db, _lib_job("scan", lib), {"library_id": str(lib)})
    got = await native._relayed_cancel_backfill(
        db, _lib_job("word_check", lib), {"library_id": str(lib)}
    )
    assert got == 1
    rows = await db.fetch(
        "SELECT subject_kind, library_id, state FROM processing_jobs WHERE stage = 'word_check'"
        " ORDER BY subject_kind, state"
    )
    states = {(r["subject_kind"], str(r["library_id"])): r["state"] for r in rows}
    assert states == {
        ("library", str(lib)): "pending",
        ("video", str(lib)): "cancelled",
        ("video", str(far)): "pending",
    }


async def test_only_storage_canonicalizes_job_runs_the_path_conversion(db: Database) -> None:
    """The path conversion pauses stages and writes the share map: the worker runs it for
    storage_canonicalize's job only; with no conversion set up on this worker it skips."""
    from maktaba_pipeline.sharepath import auto

    ctx = SimpleNamespace(job=SimpleNamespace(stage="scan"))
    with pytest.raises(native.EnqueueRefused, match="storage_canonicalize is not scan's"):
        await native._relayed_storage_canonicalize(db, ctx)
    auto.set_stage_env(None)
    ctx.job.stage = "storage_canonicalize"
    got = await native._relayed_storage_canonicalize(db, ctx)
    assert got == {"phase": "skipped", "why": "not the home's own machine"}


# ------------------------------------------------------------------ the runners' own folders
# The runners' grants name Maktaba's own data folders as they really are (Epic 59).
#
# A runner's sandbox grants only folders that exist when it starts (Landlock opens each one;
# a missing one is no rule). In the server image ``HOME`` is the data volume, and on a fresh
# volume nothing had made ``~/.maktaba/cache`` yet: the first report a runner wrote
# (``review_pages``) was refused (``plugin_sandbox_refused``, ``/var/lib/maktaba/.maktaba/cache``)
# and the stage fell back to the worker. The worker now makes its own folders before it names
# them, by their real paths, wherever ``HOME`` puts them; a library's folders are never made.

OWN = ("data.thumbnails", "data.cache", "data.review")


@pytest.fixture
def fresh_home(tmp_path: Path, monkeypatch: pytest.MonkeyPatch) -> Path:
    """An empty home reached through a symlink (a NAS's ``/var/services/homes``), nothing of
    Maktaba's in it, and no setting naming another folder."""
    real = tmp_path / "volume" / "maktaba"
    real.mkdir(parents=True)
    home = tmp_path / "home"
    home.symlink_to(real)
    monkeypatch.setenv("HOME", str(home))
    for k in ("MAKTABA_REVIEWS_ROOT", "MAKTABA_CHROMA_DIR", "MAKTABA_YT_WORK"):
        monkeypatch.delenv(k, raising=False)
    monkeypatch.setattr(small, "ROOT", None)
    return home


async def test_a_fresh_home_gets_its_folders_before_they_are_granted(
    db: Database, fresh_home: Path, tmp_path: Path
) -> None:
    media = tmp_path / "Media" / "دروس"  # a library root that is not there (a share not up)
    roots = [str(media)]
    await db.execute(
        "INSERT INTO libraries (id, name, roots) VALUES ($1, 'مكتبة', $2)",
        str(uuid.uuid4()),
        roots if is_pg(db) else dumps(roots),
    )
    doc = await native.areas_doc(db)
    real = os.path.realpath(fresh_home)
    cache = os.path.join(real, ".maktaba", "cache")
    assert doc["data.thumbnails"] == os.path.join(cache, "thumbnails")
    assert doc["data.review"] == os.path.join(cache, "reviews")
    assert doc["data.cache"].split(";") == [
        os.path.join(real, ".maktaba", "work", "yt"),
        os.path.join(cache, "audio"),
    ]
    # Chroma is retired (story 43.5): no index folder is made or granted
    assert "data.index" not in doc and not os.path.exists(os.path.join(real, ".maktaba", "chroma"))
    for area in OWN:
        for folder in doc[area].split(";"):
            assert os.path.isdir(folder), (area, folder)
            assert folder.startswith(real + os.sep), (area, folder)  # the real path
    # a library's folders (and their trash) are named, never made
    assert not media.exists() and not (tmp_path / "Media").exists()
    assert doc["library"] == str(media)


async def test_a_setting_that_names_a_folder_is_granted_that_folder(
    db: Database, fresh_home: Path, tmp_path: Path, monkeypatch: pytest.MonkeyPatch
) -> None:
    monkeypatch.setenv("MAKTABA_REVIEWS_ROOT", str(tmp_path / "state" / "reports"))
    monkeypatch.setenv("MAKTABA_CHROMA_DIR", str(tmp_path / "state" / "chroma"))
    doc = await native.areas_doc(db)
    assert doc["data.review"] == os.path.realpath(tmp_path / "state" / "reports")
    assert "data.index" not in doc and not (tmp_path / "state" / "chroma").exists()
    assert (tmp_path / "state" / "reports").is_dir()


WRITE_REPORT = textwrap.dedent(
    """
    import json, os, sys
    from maktaba_plugin_runner import sandbox
    reports, run_dir = sys.argv[1], sys.argv[2]
    out = {}
    try:
        out["applied"] = sandbox.apply(sandbox.Policy(write=[reports], run_dir=run_dir)).level
    except sandbox.SandboxUnavailable as exc:
        out["applied"] = "unavailable:" + exc.step
    try:
        tmp = os.path.join(reports, "lib.part.html")
        with open(tmp, "w") as f:
            f.write("<p>تقرير</p>")
        os.replace(tmp, os.path.join(reports, "lib.html"))
        out["report"] = "allowed"
    except OSError as exc:
        out["report"] = "denied:" + type(exc).__name__
    print(json.dumps(out))
    """
)


@pytest.mark.skipif(
    not (sys.platform == "darwin" or sys.platform.startswith("linux")),
    reason="runners run on macOS and Linux (the stages run in the worker on Windows)",
)
async def test_a_runner_on_a_fresh_home_writes_its_report(
    db: Database, fresh_home: Path, tmp_path: Path
) -> None:
    """What the runner does with the areas: its sandbox from them, then a report written
    the way ``review_pages`` writes one."""
    doc = await native.areas_doc(db)
    run_dir = tmp_path / "run"
    run_dir.mkdir()
    out = subprocess.run(
        [sys.executable, "-c", WRITE_REPORT, doc["data.review"], str(run_dir.resolve())],
        capture_output=True, text=True, timeout=60,
    )  # fmt: skip
    assert out.returncode == 0, out.stderr
    got = json.loads(out.stdout.strip().splitlines()[-1])
    if str(got["applied"]).startswith("unavailable"):
        pytest.skip(f"this machine cannot apply the sandbox: {got['applied']}")
    if got["applied"] == "partial" and sys.platform.startswith("linux"):
        pytest.skip("no Landlock on this kernel: files are not limited")
    assert got["report"] == "allowed", got
    assert (Path(doc["data.review"]) / "lib.html").read_text() == "<p>تقرير</p>"
