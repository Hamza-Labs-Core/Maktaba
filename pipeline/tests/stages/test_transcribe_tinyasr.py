"""transcribe with the light Arabic listener (Epic 54 story 54.55): off until an admin turns
its component on, then in Whisper's place for Arabic only, and never a reason to transcribe a
video again."""

from __future__ import annotations

import json
import math
from dataclasses import replace
from pathlib import Path
from typing import Any

import numpy as np
import pytest
from maktaba_fp_transcription.stages import transcribe as tr

from maktaba_pipeline.engine.enqueue import enqueue_job
from maktaba_pipeline.engine.graph import Subject
from maktaba_pipeline.engine.sql import is_pg
from maktaba_pipeline.runtime import Database
from maktaba_pipeline.stt import tinyasr
from maktaba_pipeline.stt.settings import Transcript, Word
from tests.components._helpers import set_want
from tests.stages.test_transcribe import FakeTranscriber, _one_video
from tests.stages.test_transcribe import fake as fake
from tests.stages.world import core_runtime, drain_core

WORDS = [Word(0.5, 1.0, "السلام"), Word(1.0, 1.5, "عليكم.")]


class Light:
    """The engine's ``transcribe``: the calls it got, and what it answers."""

    def __init__(self) -> None:
        self.calls = 0
        self.raises: Exception | None = None

    async def __call__(
        self, audio: np.ndarray, *, n_threads: int = 1, tick: Any = None, every: float = 5.0
    ) -> Transcript:
        self.calls += 1
        await tick(1.0)
        if self.raises is not None:
            raise self.raises
        return Transcript(
            sentences=tinyasr.sentences(WORDS), audio_sec=audio.size / 16000, language="ar",
            model=tinyasr.MODEL, gpu_sec=0.1, detected_language="ar", backend=tinyasr.BACKEND,
            backend_version="tinyasr-10",
        )  # fmt: skip


@pytest.fixture
def light(monkeypatch: pytest.MonkeyPatch) -> Light:
    f = Light()
    monkeypatch.setattr(tinyasr, "transcribe", f)
    monkeypatch.setattr(tinyasr, "unavailable", lambda: None)
    monkeypatch.setenv("MAKTABA_STT_MODEL", "small")
    monkeypatch.setenv("MAKTABA_STT_LANGUAGE", "ar")
    return f


async def _rule(db: Database, use: str) -> None:
    await db.execute(
        "INSERT INTO app_settings (key, value) VALUES ('rules.tinyasr', $1"
        + ("::jsonb" if is_pg(db) else "")
        + ") ON CONFLICT (key) DO UPDATE SET value = excluded.value",
        json.dumps({"use": use}),
    )


async def _run(db: Database, vid: Any, **kw: Any) -> dict[str, Any]:
    rt = await core_runtime(db)
    await enqueue_job(db, subject_kind="video", subject_id=vid, stage="transcribe", **kw)
    await drain_core(db, rt, only={"transcribe"})
    row = await db.fetchrow(
        "SELECT id, backend, model, language FROM transcripts WHERE video_id = $1 AND is_active",
        str(vid),
    )
    assert row is not None
    return dict(row)


@pytest.mark.asyncio
@pytest.mark.parametrize("want", [None, "installed"], ids=["never_chosen", "off"])
async def test_it_is_off_until_an_admin_turns_it_on(
    db: Database,
    tmp_path: Path,
    fake: FakeTranscriber,
    light: Light,
    want: str | None,
) -> None:
    if want is not None:
        await set_want(db, tinyasr.COMPONENT, want)
    vid, _ = await _one_video(db, tmp_path)
    t = await _run(db, vid)
    assert (light.calls, fake.calls) == (0, 1)
    assert t["model"] == "fake-whisper"


@pytest.mark.asyncio
async def test_on_it_writes_arabic_in_whispers_place(
    db: Database,
    tmp_path: Path,
    fake: FakeTranscriber,
    light: Light,
) -> None:
    await set_want(db, tinyasr.COMPONENT, "enabled")
    vid, _ = await _one_video(db, tmp_path)
    t = await _run(db, vid)
    assert (light.calls, fake.calls) == (1, 0)
    # who made it is on the transcript
    assert (t["backend"], t["model"], t["language"]) == ("tinyasr", tinyasr.MODEL, "ar")
    segs = await db.fetch(
        "SELECT text, confidence FROM transcript_segments WHERE transcript_id = $1", t["id"]
    )
    # no confidence rather than a made-up one
    assert [(s["text"], s["confidence"]) for s in segs] == [("السلام عليكم.", None)]
    summary = await db.fetchval(
        "SELECT output_summary FROM processing_jobs WHERE stage = 'transcribe'"
        " ORDER BY id DESC LIMIT 1"
    )
    assert '"backend"' in str(summary) or "'backend'" in str(summary)


@pytest.mark.asyncio
async def test_turning_it_on_transcribes_nothing_again(
    db: Database,
    tmp_path: Path,
    fake: FakeTranscriber,
    light: Light,
) -> None:
    vid, _ = await _one_video(db, tmp_path)
    before = await _run(db, vid)
    subject = Subject(kind="video", id=vid)
    print_before = await tr.input_fingerprint(db, subject)
    await set_want(db, tinyasr.COMPONENT, "enabled")
    await _rule(db, "all")
    assert await tr.input_fingerprint(db, subject) == print_before
    after = await _run(db, vid)  # a scan's plain job: its input is unchanged, so it is skipped
    assert after["id"] == before["id"]
    assert (light.calls, fake.calls) == (0, 1)
    # and off again, after a file it did hear
    forced = await _run(db, vid, force=True)
    assert forced["backend"] == "tinyasr"
    await set_want(db, tinyasr.COMPONENT, "installed")
    assert (await _run(db, vid))["id"] == forced["id"]
    assert (light.calls, fake.calls) == (1, 1)


@pytest.mark.asyncio
@pytest.mark.parametrize(
    "why",
    [
        tinyasr.NotArabic("en"),
        tinyasr.NotArabic(None),
        tinyasr.EngineFailed("it ended (1): a fault of its own"),
    ],
    ids=["another_language", "not_sure", "it_failed"],
)
async def test_what_it_does_not_write_whisper_does(
    db: Database,
    tmp_path: Path,
    fake: FakeTranscriber,
    light: Light,
    why: Exception,
) -> None:
    await set_want(db, tinyasr.COMPONENT, "enabled")
    light.raises = why
    vid, _ = await _one_video(db, tmp_path)
    t = await _run(db, vid)
    assert (light.calls, fake.calls) == (1, 1)
    assert t["model"] == "fake-whisper"
    # Whisper heard the whole file, not what was left of it
    assert fake.audio[0].size == 16000 * 6
    summary = await db.fetchval(
        "SELECT output_summary FROM processing_jobs WHERE stage = 'transcribe'"
        " ORDER BY id DESC LIMIT 1"
    )
    assert "tinyasr" in str(summary)  # and the job says why


@pytest.mark.asyncio
async def test_which_files_it_is_given(
    db: Database, tmp_path: Path, monkeypatch: pytest.MonkeyPatch, light: Light
) -> None:
    from types import SimpleNamespace

    from maktaba_pipeline.stt.settings import WhisperSettings

    vid, _ = await _one_video(db, tmp_path)

    async def given(
        *,
        on: bool = True,
        model: str = "small",
        language: str | None = "ar",
        tag: str | None = None,
    ) -> bool:
        track = None
        if tag is not None:
            track = await db.fetchval(
                "INSERT INTO audio_tracks (video_id, track_index, language, codec)"
                " VALUES ($1, (SELECT count(*) FROM audio_tracks WHERE video_id = $1), $2, 'aac')"
                " RETURNING id",
                str(vid),
                tag,
            )
        ctx: Any = SimpleNamespace(tinyasr_on=on)
        settings = WhisperSettings(model=model, language=language)  # type: ignore[arg-type]
        return await tr.light_listener(db, ctx, settings, track)

    assert await given()
    assert not await given(on=False)
    # small, the default: where Whisper is no better than small
    for name in ("tiny", "Systran/faster-whisper-base", "mlx-community/whisper-small-mlx"):
        assert await given(model=name), name
    for name in (
        "large-v3-turbo", "medium", "mlx-community/whisper-large-v3-turbo",
        # an operator's own model is what the operator wants
        "someone/whisper-small-arabic", "/models/whisper-small",
    ):  # fmt: skip
        assert not await given(model=name), name
    await _rule(db, "all")
    assert await given(model="large-v3-turbo")
    # Arabic only: the language the home set, and the one the file says it is in
    assert not await given(language="en") and not await given(language="fa")
    assert await given(tag="ara") and await given(tag="und")
    assert not await given(tag="eng")
    # not installed on this machine
    monkeypatch.setattr(tinyasr, "unavailable", lambda: "tool.tinyasr is not installed")
    assert not await given()


@pytest.mark.asyncio
async def test_a_cancelled_job_is_not_given_to_whisper(monkeypatch: pytest.MonkeyPatch) -> None:
    from maktaba_pipeline.stt.settings import WhisperSettings

    class Stop(Exception):
        pass

    async def asked(ctx: Any) -> Exception | None:
        return Stop()

    async def heard(audio: Any, *, tick: Any, **kw: Any) -> Transcript:
        await tick(1.0)
        raise AssertionError("it went on")

    monkeypatch.setattr(tr, "_asked_to_stop", asked)
    monkeypatch.setattr(tinyasr, "transcribe", heard)
    ctx: Any = object()
    with pytest.raises(Stop):
        await tr._hear_light(ctx, np.zeros(16000, np.float32), WhisperSettings())


def test_an_unknown_confidence_is_stored_as_none() -> None:
    (unknown,) = tinyasr.sentences(WORDS)
    known = replace(unknown, avg_logprob=math.log(0.5))
    # the second listen reads a stored None back as this, and stores the sentence again
    passed = replace(unknown, avg_logprob=-10.0)
    rows, any_words = tr.segment_rows([unknown, known, passed])
    assert [r[4] for r in rows] == [None, 0.5, None] and any_words
