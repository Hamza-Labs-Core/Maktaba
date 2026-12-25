"""The upgrade that moves word_check into tv.maktaba.review (Epic 62 story 62.07, as 54.48):
a home where review.words is on, with word_check jobs queued while the stage was the core's.

The release's graph sync flips the stage to its plugin (the stage keeps its name, so its
queue rows carry over), the plugin is the review.words component's, and the very jobs that
were queued then run in the plugin's runner (the real plugin API, its statements and its
role), none in the worker. Nothing of the review data is touched."""

from __future__ import annotations

import os
import uuid
from pathlib import Path
from typing import Any

import pytest

from maktaba_pipeline.engine.enqueue import enqueue_job
from maktaba_pipeline.engine.sql import dumps
from maktaba_pipeline.runtime import Database
from tests.plugins.firstparty.harness import SameIds, parity

pytestmark = [pytest.mark.integration]

PG_URL = os.environ.get("MAKTABA_TEST_PG_URL", "")
QUEUED = 12
KNOWN = {"قال", "الشيخ", "في", "الدرس", "هذا", "كتاب", "مهم"}


def test_the_stage_and_its_component_are_the_plugins() -> None:
    from maktaba_pipeline.components import catalog
    from maktaba_pipeline.engine.stages.registry import CORE_MODULES
    from maktaba_pipeline.plugins import firstparty

    fp = firstparty.by_stage("word_check")
    assert fp is not None and fp.id == "tv.maktaba.review"
    assert fp.component == "review.words"
    assert "word_check" not in CORE_MODULES
    comp = catalog.default().by_stage("word_check")
    assert comp is not None and comp.id == "review.words"
    assert comp.plugin == "tv.maktaba.review"


@pytest.fixture
def packs(tmp_path: Path, monkeypatch: pytest.MonkeyPatch) -> Any:
    from maktaba_pipeline.components import packs as component_packs
    from maktaba_pipeline.language_packs import registry
    from maktaba_pipeline.language_packs.ar import morphology
    from tests.language_packs.fixtures import install

    root = install(tmp_path / "components", "lang.ar", "lang.en")
    monkeypatch.setenv(component_packs.ENV, str(root))
    monkeypatch.setattr(morphology, "available", lambda: True)
    monkeypatch.setattr(
        morphology, "analyse", lambda w: [(w, "noun", w, -1.0)] if w in KNOWN else []
    )
    registry.forget()
    yield
    registry.forget()


async def _queued(db: Any) -> list[str]:
    """A library of QUEUED transcribed talks, each with its word_check job waiting."""
    from maktaba_fp_transcription.stages import transcribe as tr

    from maktaba_pipeline.stt.settings import Word
    from maktaba_pipeline.stt.word_data import pack
    from tests.engine.factory import make_library, make_video

    lib = await make_library(db, "دروس")
    for n in range(QUEUED):
        v = await make_video(db, lib, title=f"درس {n + 1}", duration=60.0)
        await db.execute("INSERT INTO audio_tracks (video_id, track_index) VALUES ($1, 0)", str(v))
        tid = str(uuid.uuid4())
        await db.execute(
            "INSERT INTO transcripts (id, video_id, audio_track_id, language, backend, model,"
            " word_level, diarized, is_active, metadata)"
            " VALUES ($1, $2, $3, 'ar', 'mlx-batched', 'whisper-test', true, false, true, $4)",
            tid, str(v), await tr._first_audio_track(db, v), dumps({"audio_sec": 5.0}),
        )  # fmt: skip
        text = "قال الشيخ هذا كتاب مهم"
        probs = [0.9, 0.9, 0.9, 0.1 if n % 2 else 0.9, 0.9]
        words = [
            Word(round(i * 0.4, 3), round((i + 1) * 0.4, 3), t, probs[i], 0)
            for i, t in enumerate(text.split())
        ]
        await db.execute(
            "INSERT INTO transcript_segments (transcript_id, seq, start_sec, end_sec, text,"
            " confidence, metadata, word_data) VALUES ($1, 0, 0, 3.5, $2, 0.9, $3, $4)",
            tid, text, dumps({"no_speech": 0.01}), pack(text, words, 0.0).data,
        )  # fmt: skip
        await enqueue_job(db, subject_kind="video", subject_id=v, stage="word_check")
    rows = await db.fetch(
        "SELECT id FROM processing_jobs WHERE stage = 'word_check' AND state = 'pending'"
        " ORDER BY id"
    )
    return [str(r["id"]) for r in rows]


@pytest.mark.asyncio
async def test_the_upgrade_flips_the_stage_and_keeps_its_queue(db: Database) -> None:
    """The home before the upgrade ran word_check in the core (impl inproc, never set by
    hand): the release's graph sync flips it to its plugin and the queued jobs stay."""
    from maktaba_pipeline.engine.graph import bound_graph
    from maktaba_pipeline.engine.sync import sync_graph

    if db.dialect != "postgres":
        pytest.skip("first-party stages run in their plugin on Postgres only")
    await sync_graph(db, bound_graph())
    await db.execute(
        "UPDATE job_stages SET impl = 'inproc', impl_changed_at = NULL WHERE stage = 'word_check'"
    )
    before = await _queued(db)
    assert len(before) == QUEUED
    await sync_graph(db, bound_graph())
    assert await db.fetchval("SELECT impl FROM job_stages WHERE stage = 'word_check'") == "plugin"
    after = await db.fetch(
        "SELECT id, state FROM processing_jobs WHERE stage = 'word_check' ORDER BY id"
    )
    assert [str(r["id"]) for r in after] == before
    assert {r["state"] for r in after} == {"pending"}


@pytest.mark.asyncio
@pytest.mark.usefixtures("packs")
async def test_the_queued_jobs_run_in_the_plugins_runner(
    pg_template: str, monkeypatch: pytest.MonkeyPatch
) -> None:
    from maktaba_pipeline.plugins import firstparty

    if not PG_URL:
        pytest.skip("MAKTABA_TEST_PG_URL not set")
    queued: dict[str, list[str]] = {}

    async def seed(d: Any) -> None:
        with pytest.MonkeyPatch.context() as mp:
            mp.setattr(uuid, "uuid4", SameIds(6271))
            queued[str(id(d))] = await _queued(d)

    async with parity(
        PG_URL,
        pg_template,
        bundle=firstparty._raw(),
        stages=["word_check"],
        seed=seed,
        monkeypatch=monkeypatch,
    ) as p:
        jobs = queued[str(id(p.b.db))]
        assert len(jobs) == QUEUED
        await p.drain(p.b)
        assert p.fallbacks(["word_check"]) == []
        done = await p.b.db.fetch(
            "SELECT id FROM processing_jobs WHERE stage = 'word_check' AND state = 'done'"
            " ORDER BY id"
        )
        assert [str(r["id"]) for r in done] == jobs
        n = await p.b.db.fetchval(
            "SELECT count(DISTINCT job_id) FROM plugin_invocations"
            " WHERE plugin_id = 'tv.maktaba.review'"
        )
        assert n == QUEUED, f"{n} of the {QUEUED} jobs went through the plugin"
        flagged = await p.b.db.fetchval("SELECT count(*) FROM word_flags")
        assert flagged == QUEUED // 2
