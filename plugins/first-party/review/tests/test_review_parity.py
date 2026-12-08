"""tv.maktaba.review does exactly what word_check did in-process (Epic 54 story 54.26, Epic 62
story 62.07): two libraries' transcripts checked on two copies of one database, the stage
in-process on one and through the plugin (the light runner, the real plugin API, its
statements and its role) on the other; then every word flag, job and log line compared.

The world covers each path of the stage: new flags (low confidence, a word the dictionary
lacks, a name of the library), a flag a person resolved (kept), an open flag the check no
longer finds (deleted) and one the vocabulary now knows (accepted), the library's backfill
plan (a transcript never checked queued at the backfill's priority, and run) and a library
with its backfill off (the plan cancels its waiting backfill job: the relayed
cancel_backfill)."""

from __future__ import annotations

import os
import uuid
from collections.abc import Iterator
from pathlib import Path
from typing import Any

import pytest
from maktaba_plugin_sdk.parity import ParityConfig

from maktaba_pipeline.engine.enqueue import enqueue_job
from maktaba_pipeline.engine.sql import dumps
from tests.plugins.firstparty.harness import SameIds, parity

pytestmark = [pytest.mark.integration]

PG_URL = os.environ.get("MAKTABA_TEST_PG_URL", "")
HERE = Path(__file__).parent
#: the stage story 62.07 moved into tv.maktaba.review
STAGES = ["word_check"]
KEYS = {"word_flags": ("transcript_id", "segment_seq", "char_start")}
#: what the fake analyser knows (undiacritised): any other word is not in the dictionary
KNOWN = {"قال", "الشيخ", "في", "الدرس", "هذا", "كتاب", "مهم", "ذهب", "الطالب", "إلى",
         "المدرسة", "اليوم", "الحمد", "لله", "رب", "العالمين"}  # fmt: skip
#: each episode's sentences: (text, each word's probability)
LESSONS = [
    [("قال الشيخ في الدرس هذا كتاب مهم", [0.9, 0.9, 0.9, 0.9, 0.9, 0.1, 0.9])],
    [("ذهب الطالب إلى المدرسة اليوم", [0.9, 0.9, 0.9, 0.9, 0.9]),
     ("الحمد لله رب العالمين زيدون", [0.9, 0.9, 0.9, 0.9, 0.4])],
    [("قال الشيخ في الدرس كلمةغريبة", [0.9, 0.9, 0.9, 0.9, 0.9])],
    # never checked: the backfill plan queues it
    [("هذا كتاب مهم اليوم", [0.9, 0.2, 0.9, 0.9])],
]  # fmt: skip


def selected() -> list[str]:
    want = [s for s in os.environ.get("MAKTABA_PARITY_STAGES", "").split(",") if s]
    return [s for s in STAGES if not want or s in want]


@pytest.fixture
def template(pg_template: str) -> str:
    if not PG_URL:
        pytest.skip("MAKTABA_TEST_PG_URL not set")
    if not selected():
        pytest.skip("no stage of tv.maktaba.review selected")
    return pg_template


@pytest.fixture
def packs(tmp_path: Path, monkeypatch: pytest.MonkeyPatch) -> Iterator[None]:
    """The language packs on this machine (both sides read the same folder: the runner runs
    in this test's process), and an analyser that knows only :data:`KNOWN`."""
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


async def _transcript(db: Any, vid: Any, sentences: list[tuple[str, list[float]]]) -> str:
    from maktaba_fp_transcription.stages import transcribe as tr

    from maktaba_pipeline.stt.settings import Word
    from maktaba_pipeline.stt.word_data import pack

    tid = str(uuid.uuid4())
    track = await tr._first_audio_track(db, vid)
    await db.execute(
        "INSERT INTO transcripts (id, video_id, audio_track_id, language, backend, model,"
        " word_level, diarized, is_active, metadata)"
        " VALUES ($1, $2, $5, $3, 'mlx-batched', 'whisper-test', true, false, true, $4)",
        tid, str(vid), "ar", dumps({"audio_sec": 4.0 * len(sentences) + 1}), track,
    )  # fmt: skip
    for seq, (text, probs) in enumerate(sentences):
        start = seq * 4.0
        words = [
            Word(round(start + i * 0.4, 3), round(start + (i + 1) * 0.4, 3), t, probs[i], 0)
            for i, t in enumerate(text.split())
        ]
        await db.execute(
            "INSERT INTO transcript_segments (transcript_id, seq, start_sec, end_sec, text,"
            " confidence, metadata, word_data) VALUES ($1, $2, $3, $4, $5, 0.9, $6, $7)",
            tid, seq, start, start + 3.5, text, dumps({"no_speech": 0.01}),
            pack(text, words, start).data,
        )  # fmt: skip
    return tid


async def _flag(db: Any, tid: str, vid: Any, lib: Any, seq: int, at: int, word: str,
                **cols: Any) -> None:  # fmt: skip
    """A flag stored by an earlier check (or resolved by a person)."""
    await db.execute(
        "INSERT INTO word_flags (id, transcript_id, video_id, library_id, segment_seq,"
        " char_start, char_len, original, language, key, status, resolved_by, reasons)"
        " VALUES ($1, $2, $3, $4, $5, $6, $7, $8, 'ar', $8, $9, $10, $11)",
        str(uuid.uuid4()), tid, str(vid), str(lib), seq, at, len(word), word,
        cols.get("status", "open"), cols.get("resolved_by"),
        cols.get("reasons", ["not_in_dictionary"]),
    )  # fmt: skip


async def seed(db: Any) -> None:
    from tests.engine.factory import make_library, make_video
    from tests.stages.world import make_show

    with pytest.MonkeyPatch.context() as mp:
        mp.setattr(uuid, "uuid4", SameIds(6207))
        w = await make_show(db, episodes=len(LESSONS), loose=0, name="دروس الشيخ زيدون")
        lib = w.library
        tids = [
            await _transcript(db, vid, lines)
            for vid, lines in zip(w.episodes, LESSONS, strict=True)
        ]
        # episode 1: a person kept the word as it is (resolved: the check leaves it)
        admin = str(uuid.uuid4())
        await _flag(db, tids[0], w.episodes[0], lib, 0, 0, "قال",
                    status="accepted", resolved_by=admin)  # fmt: skip
        # episode 2: an open flag the check no longer finds (deleted), and one on a word
        # the library's vocabulary now knows (accepted, from the vocabulary)
        await _flag(db, tids[1], w.episodes[1], lib, 0, 4, "الطالب")
        await _flag(db, tids[1], w.episodes[1], lib, 1, 10, "رب")
        await db.execute(
            "INSERT INTO vocabulary (id, scope, library_id, language, term, key, kind)"
            " VALUES ($1, 'library', $2, 'ar', 'رب', 'رب', 'word')",
            str(uuid.uuid4()), str(lib),
        )  # fmt: skip
        for vid in w.episodes[:3]:
            await enqueue_job(db, subject_kind="video", subject_id=vid, stage="word_check")
        # the backfill plan: episode 4 was never checked
        await enqueue_job(db, subject_kind="library", subject_id=lib, stage="word_check")
        # a library whose backfill is off: its plan cancels the backfill job still waiting
        off = await make_library(db, "مكتبة بلا فحص قديم")
        await db.execute(
            "UPDATE libraries SET settings = $2 WHERE id = $1",
            str(off), dumps({"word_review": {"backfill": False}}),
        )  # fmt: skip
        v = await make_video(db, off, title="درس قديم", duration=60.0)
        await db.execute("INSERT INTO audio_tracks (video_id, track_index) VALUES ($1, 0)", str(v))
        await _transcript(db, v, [("هذا كتاب مهم", [0.9, 0.1, 0.9])])
        await enqueue_job(
            db, subject_kind="video", subject_id=v, stage="word_check", priority=900,
            reason={"why": "word_review_backfill", "by": "system"}, payload={"backfill": True},
        )  # fmt: skip
        await enqueue_job(db, subject_kind="library", subject_id=off, stage="word_check")


@pytest.mark.asyncio
@pytest.mark.usefixtures("packs")
async def test_review_word_check_is_identical(
    template: str, monkeypatch: pytest.MonkeyPatch
) -> None:
    from maktaba_pipeline.plugins import firstparty

    cfg = ParityConfig.load(HERE.parent / "parity.toml")
    async with parity(
        PG_URL,
        template,
        bundle=firstparty._raw(),
        stages=selected(),
        seed=seed,
        monkeypatch=monkeypatch,
    ) as p:
        await p.run()
        assert p.a.ran == p.b.ran, "the two sides ran different jobs"
        assert p.b.ran.count("word_check") >= 6, p.b.ran
        assert p.fallbacks(selected()) == []
        n = await p.b.db.fetchval(
            "SELECT count(*) FROM plugin_invocations WHERE plugin_id = 'tv.maktaba.review'"
        )
        assert n >= 6, f"only {n} jobs went through the plugin"
        for side in (p.a, p.b):
            # every path ran: new flags, the resolved one kept, the gone one deleted, the
            # one the vocabulary knows accepted, the backfill planned, the off one cancelled
            st = {
                r["original"]: r["status"]
                for r in await side.db.fetch("SELECT original, status FROM word_flags")
            }
            assert st.get("قال") == "accepted" and st.get("رب") == "accepted", st
            assert "الطالب" not in st and st.get("كتاب") == "open", st
            cancelled = await side.db.fetchval(
                "SELECT count(*) FROM processing_jobs WHERE stage = 'word_check'"
                " AND state = 'cancelled'"
            )
            assert cancelled == 1
            backfilled = await side.db.fetchval(
                "SELECT count(*) FROM processing_jobs WHERE stage = 'word_check'"
                " AND state = 'done' AND priority = 900"
            )
            assert backfilled == 1
        tables = [(t, KEYS[t]) for t in cfg.tables]
        ignore = {k: list(v) for k, v in cfg.ignore.items()}
        rows = await p.compare(tables, ignore=ignore, perf=False)
        assert rows == [], "\n".join(rows[:30])
        problems = await p.compare_n16(tables, ignore=ignore, stages=selected(), perf=cfg.perf)
        slowest = p.report("tv.maktaba.review")
    assert problems == [], "\n".join(problems[:20]) + "\nslowest plugin jobs:\n" + slowest
