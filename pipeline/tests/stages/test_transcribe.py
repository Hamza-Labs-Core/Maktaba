"""transcribe -> subtitle_gen on the engine: the transcript, and the files beside the video."""

from __future__ import annotations

import asyncio
import os
from pathlib import Path
from typing import Any

import numpy as np
import pytest
from maktaba_fp_transcription.stages import transcribe as tr

from maktaba_pipeline.engine.enqueue import enqueue_job
from maktaba_pipeline.engine.graph import Subject
from maktaba_pipeline.engine.sql import is_pg
from maktaba_pipeline.runtime import Database
from maktaba_pipeline.stt.batched import Sentence, Transcript
from tests.audio._two_tracks import (
    ARABIC_HZ,
    ENGLISH_HZ,
    dominant_hz,
    needs_ffmpeg,
    two_track_file,
)
from tests.stages.world import core_runtime, drain_core, make_show

SEG = {"start": 0.5, "end": 1.5, "text": "بسم الله", "avg_logprob": -0.1, "no_speech_prob": 0.0}
LINES = [(0.5, 2.25, "السلام عليكم ورحمة الله"), (2.5, 5.0, "اليوم نتكلم عن السيرة النبوية")]


class FakeTranscriber:
    def __init__(self) -> None:
        self.calls = 0
        self.detected: str | None = None
        self.resumed: Any = None
        self.slow = 0.0
        self.prompts: list[str | None] = []
        self.audio: list[np.ndarray] = []

    async def transcribe(
        self,
        audio: np.ndarray,
        *,
        resume: Any = None,
        progress: Any = None,
        scale: float = 1.0,
        prompt: str | None = None,
    ) -> Transcript:
        self.calls += 1
        self.audio.append(audio)
        self.resumed = resume
        self.prompts.append(prompt)
        if progress is not None and self.slow:
            progress.publish(150, 1.5, "ar", [dict(SEG)])
            await asyncio.sleep(self.slow)
        return Transcript(
            sentences=[Sentence(a, b, t, -0.1, 0.0) for a, b, t in LINES],
            audio_sec=len(audio) / 16000,
            language="ar",
            model="fake-whisper",
            gpu_sec=1.0,
            detected_language=self.detected,
        )


@pytest.fixture
def fake(monkeypatch: pytest.MonkeyPatch) -> FakeTranscriber:
    f = FakeTranscriber()

    async def decode(path: str, timeout: float = 0, *, stream: int = 0) -> np.ndarray:
        return np.zeros(16000 * 6, np.float32)

    monkeypatch.setattr(tr, "decode_audio", decode)
    monkeypatch.setattr(tr, "get_transcriber", lambda settings: f)
    monkeypatch.setattr(tr, "use_vad", lambda: False)  # the fake audio is silence
    # the second listen passes the transcript on (tests/stages/test_second_listen.py: on)
    monkeypatch.setenv("MAKTABA_STT_REFINE", "0")
    return f


async def _one_video(db: Database, tmp_path: Path) -> tuple[Any, Path]:
    w = await make_show(db, episodes=1, loose=0)
    vid = w.episodes[0]
    media = tmp_path / "درس السيرة 01.mp4"
    media.write_bytes(b"\x00" * 64)
    await db.execute("UPDATE videos SET path = $2 WHERE id = $1", str(vid), str(media))
    return vid, media


@pytest.mark.asyncio
async def test_a_transcript_and_its_subtitle_files(
    db: Database, tmp_path: Path, fake: FakeTranscriber
) -> None:
    rt = await core_runtime(db)
    vid, media = await _one_video(db, tmp_path)
    await enqueue_job(db, subject_kind="video", subject_id=vid, stage="transcribe")
    ran = await drain_core(db, rt, only={"transcribe", "second_listen", "subtitle_gen"})
    assert ran == ["transcribe", "second_listen", "subtitle_gen"]

    t = await db.fetchrow(
        "SELECT id, language, backend, model FROM transcripts WHERE video_id = $1 AND is_active",
        str(vid),
    )
    assert t is not None and t["language"] == "ar" and t["backend"] == "mlx-batched"
    segs = await db.fetch(
        "SELECT seq, start_sec, end_sec, text FROM transcript_segments"
        " WHERE transcript_id = $1 ORDER BY seq",
        t["id"],
    )
    assert [(r["seq"], float(r["start_sec"]), float(r["end_sec"]), r["text"]) for r in segs] == [
        (i, a, b, txt) for i, (a, b, txt) in enumerate(LINES)
    ]

    srt = media.with_name("درس السيرة 01.ar.srt")
    vtt = media.with_name("درس السيرة 01.ar.vtt")
    assert "00:00:00,500 --> 00:00:02,250" in srt.read_text(encoding="utf-8")
    assert vtt.read_text(encoding="utf-8").startswith("WEBVTT")
    rows = await db.fetch(
        "SELECT format, source, path FROM subtitle_files WHERE video_id = $1"
        " AND deleted_at IS NULL ORDER BY format",
        str(vid),
    )
    got = [(r["format"], r["source"]) for r in rows]
    assert got == [("srt", "generated"), ("vtt", "generated")]

    # unchanged input: skipped, the model is not run again
    await enqueue_job(db, subject_kind="video", subject_id=vid, stage="transcribe")
    await drain_core(db, rt, only={"transcribe", "second_listen", "subtitle_gen"})
    assert fake.calls == 1


@pytest.mark.asyncio
async def test_the_library_s_initial_prompt_reaches_whisper(
    db: Database, tmp_path: Path, fake: FakeTranscriber
) -> None:
    """``stt.initial_prompt``: Whisper decodes with the library's prompt, and a new
    prompt is a new input (transcribed again)."""
    from maktaba_pipeline.engine.sql import dumps

    rt = await core_runtime(db)
    vid, _ = await _one_video(db, tmp_path)
    await enqueue_job(db, subject_kind="video", subject_id=vid, stage="transcribe")
    await drain_core(db, rt, only={"transcribe"})
    assert fake.prompts == [None]  # no prompt set: none given, as before
    before = await tr.input_fingerprint(db, Subject(kind="video", id=vid))

    lib = await db.fetchval("SELECT library_id FROM videos WHERE id = $1", str(vid))
    settings = dumps({"stt": {"initial_prompt": "  الشيخ نبيل العوضي، السيرة النبوية "}})
    await db.execute(
        "UPDATE libraries SET settings = $2" + ("::jsonb" if is_pg(db) else "") + " WHERE id = $1",
        lib,
        settings,
    )
    assert await tr.input_fingerprint(db, Subject(kind="video", id=vid)) != before
    await enqueue_job(db, subject_kind="video", subject_id=vid, stage="transcribe")
    await drain_core(db, rt, only={"transcribe"})
    assert fake.prompts == [None, "الشيخ نبيل العوضي، السيرة النبوية"]


@pytest.mark.asyncio
async def test_a_subtitle_file_maktaba_did_not_write_is_left_alone(
    db: Database, tmp_path: Path, fake: FakeTranscriber
) -> None:
    rt = await core_runtime(db)
    vid, media = await _one_video(db, tmp_path)
    mine = media.with_name("درس السيرة 01.ar.srt")
    mine.write_text("1\n00:00:00,000 --> 00:00:01,000\nhand made\n", encoding="utf-8")
    await enqueue_job(db, subject_kind="video", subject_id=vid, stage="transcribe")
    await drain_core(db, rt, only={"transcribe", "second_listen", "subtitle_gen"})
    assert "hand made" in mine.read_text(encoding="utf-8")  # untouched
    assert media.with_name("درس السيرة 01.ar.vtt").exists()  # the other one is written
    summary = await db.fetchval(
        "SELECT output_summary FROM processing_jobs WHERE stage = 'subtitle_gen'"
        " ORDER BY id DESC LIMIT 1"
    )
    assert "درس السيرة 01.ar.srt" in str(summary)


@pytest.mark.asyncio
async def test_a_new_transcript_replaces_the_active_one(
    db: Database, tmp_path: Path, fake: FakeTranscriber
) -> None:
    rt = await core_runtime(db)
    vid, _ = await _one_video(db, tmp_path)
    for _ in range(2):
        await enqueue_job(db, subject_kind="video", subject_id=vid, stage="transcribe", force=True)
        await drain_core(db, rt, only={"transcribe"})
    assert fake.calls == 2
    n_active = await db.fetchval(
        "SELECT count(*) FROM transcripts WHERE video_id = $1 AND is_active", str(vid)
    )
    n_all = await db.fetchval("SELECT count(*) FROM transcripts WHERE video_id = $1", str(vid))
    assert (n_active, n_all) == (1, 2)


@pytest.mark.asyncio
async def test_a_missing_file_fails_for_good(
    db: Database, tmp_path: Path, fake: FakeTranscriber
) -> None:
    rt = await core_runtime(db)
    vid, media = await _one_video(db, tmp_path)
    media.unlink()
    await enqueue_job(db, subject_kind="video", subject_id=vid, stage="transcribe")
    await drain_core(db, rt, only={"transcribe"})
    row = await db.fetchrow(
        "SELECT state, error FROM processing_jobs WHERE stage = 'transcribe' ORDER BY id DESC"
    )
    assert row["state"] == "failed" and "file_missing" in str(row["error"])
    assert fake.calls == 0


@pytest.mark.asyncio
async def test_the_language_recorded_is_the_one_heard_not_the_one_forced(
    db: Database, tmp_path: Path, fake: FakeTranscriber
) -> None:
    rt = await core_runtime(db)
    vid, _ = await _one_video(db, tmp_path)
    await enqueue_job(db, subject_kind="video", subject_id=vid, stage="transcribe")
    await drain_core(db, rt, only={"transcribe"})
    row = await db.fetchrow(
        "SELECT t.language, t.detected_language, v.detected_language AS video_lang"
        " FROM transcripts t JOIN videos v ON v.id = t.video_id WHERE t.video_id = $1",
        str(vid),
    )
    assert (row["language"], row["detected_language"], row["video_lang"]) == ("ar", None, None)

    fake.detected = "en"
    await enqueue_job(db, subject_kind="video", subject_id=vid, stage="transcribe", force=True)
    await drain_core(db, rt, only={"transcribe"})
    row = await db.fetchrow(
        "SELECT t.detected_language, v.detected_language AS video_lang FROM transcripts t"
        " JOIN videos v ON v.id = t.video_id WHERE t.video_id = $1 AND t.is_active",
        str(vid),
    )
    assert (row["detected_language"], row["video_lang"]) == ("en", "en")


@pytest.mark.asyncio
async def test_a_subtitle_file_identical_to_ours_is_ours_even_unrecorded(
    db: Database, tmp_path: Path, fake: FakeTranscriber
) -> None:
    """A worker stopped between writing the file and recording it."""
    from maktaba_fp_subtitles.stages.subtitle_gen import srt

    rt = await core_runtime(db)
    vid, media = await _one_video(db, tmp_path)
    media.with_name("درس السيرة 01.ar.srt").write_text(srt(LINES), encoding="utf-8")
    await enqueue_job(db, subject_kind="video", subject_id=vid, stage="transcribe")
    await drain_core(db, rt, only={"transcribe", "second_listen", "subtitle_gen"})
    rows = await db.fetch(
        "SELECT format FROM subtitle_files WHERE video_id = $1 AND deleted_at IS NULL"
        " ORDER BY format",
        str(vid),
    )
    assert [r["format"] for r in rows] == ["srt", "vtt"]  # recorded, not kept as foreign
    assert not list(tmp_path.glob("*.maktaba-tmp"))


@pytest.mark.asyncio
async def test_the_probe_s_default_audio_track_stands(
    db: Database, tmp_path: Path, fake: FakeTranscriber
) -> None:
    rt = await core_runtime(db)
    vid, _ = await _one_video(db, tmp_path)
    yes: Any = True if is_pg(db) else 1
    await db.execute(
        "INSERT INTO audio_tracks (video_id, track_index, is_default) VALUES ($1, 1, $2)",
        str(vid),
        yes,
    )
    await enqueue_job(db, subject_kind="video", subject_id=vid, stage="transcribe")
    await drain_core(db, rt, only={"transcribe"})
    rows = await db.fetch(
        "SELECT track_index, is_default FROM audio_tracks WHERE video_id = $1 ORDER BY track_index",
        str(vid),
    )
    assert [(r["track_index"], bool(r["is_default"])) for r in rows] == [(0, False), (1, True)]


FFPROBE = {
    "format": {"format_name": "matroska,webm"},
    "streams": [
        {"codec_type": "video", "codec_name": "h264"},
        {
            "codec_type": "audio",
            "codec_name": "opus",
            "channels": 2,
            "sample_rate": "48000",
            "tags": {"language": "ara", "title": "Arabic"},
            "disposition": {"default": 1},
        },
    ],
}


async def _track(db: Database, vid: Any) -> Any:
    rows = await db.fetch(
        "SELECT id, track_index, codec, channels, sample_rate, language, title, is_default"
        " FROM audio_tracks WHERE video_id = $1",
        str(vid),
    )
    assert len(rows) == 1
    return rows[0]


@pytest.mark.asyncio
async def test_transcribed_before_the_probe_the_probe_s_codec_still_lands(
    db: Database, tmp_path: Path, fake: FakeTranscriber
) -> None:
    """The silent streams of 2026-10-31: transcribe recorded track 0 before the video
    was probed, the probe's insert did nothing on the conflict, and streaming read a
    track with no codec as no audio. Now the probe's facts land on transcribe's row."""
    from uuid import UUID

    from maktaba_pipeline.audio.probe import commit_probe, parse_ffprobe_json

    if not is_pg(db):
        pytest.skip("the probe's commit (media_info, now()) runs on a Postgres home")
    rt = await core_runtime(db)
    vid, _ = await _one_video(db, tmp_path)
    await enqueue_job(db, subject_kind="video", subject_id=vid, stage="transcribe")
    await drain_core(db, rt, only={"transcribe"})
    bare = await _track(db, vid)
    assert bare["codec"] is None and bare["channels"] is None  # nothing probed yet

    await commit_probe(db, video_id=UUID(str(vid)), result=parse_ffprobe_json(FFPROBE))
    row = await _track(db, vid)
    assert row["id"] == bare["id"]  # the transcript's track, filled in place
    got = (row["codec"], row["channels"], row["sample_rate"], row["language"], row["title"])
    assert got == ("opus", 2, 48000, "ara", "Arabic")
    assert bool(row["is_default"])
    t = await db.fetchval(
        "SELECT audio_track_id FROM transcripts WHERE video_id = $1 AND is_active", str(vid)
    )
    assert t == row["id"]


@pytest.mark.asyncio
async def test_transcribe_records_the_probed_stream_s_facts(
    db: Database, tmp_path: Path, fake: FakeTranscriber
) -> None:
    """Probed but with no track row (a merge took it, a probe of an older schema):
    transcribe's row carries the probe's facts, not a bare row streaming reads as
    silent; a bare row already there is filled, a row with facts keeps them."""
    from maktaba_pipeline.engine.sql import dumps
    from maktaba_pipeline.stt.settings import WhisperSettings

    silence = np.zeros(16000, np.float32)
    rt = await core_runtime(db)
    vid, _ = await _one_video(db, tmp_path)
    cast = "::jsonb" if is_pg(db) else ""
    await db.execute(
        f"INSERT INTO media_info (video_id, container, video_codec, raw_ffprobe)"
        f" VALUES ($1, 'matroska,webm', 'h264', $2{cast})",
        str(vid),
        dumps(FFPROBE),
    )
    await enqueue_job(db, subject_kind="video", subject_id=vid, stage="transcribe")
    await drain_core(db, rt, only={"transcribe"})
    row = await _track(db, vid)
    got = (row["track_index"], row["codec"], row["channels"], row["sample_rate"], row["language"])
    assert got == (0, "opus", 2, 48000, "ara")

    # a bare row from before the fix: the next transcription fills it
    await db.execute(
        "UPDATE audio_tracks SET codec = NULL, channels = NULL, sample_rate = NULL"
        " WHERE video_id = $1",
        str(vid),
    )
    await tr._store(db, vid, await fake.transcribe(silence), WhisperSettings())
    row = await _track(db, vid)
    assert (row["codec"], row["channels"], row["sample_rate"]) == ("opus", 2, 48000)

    # a row with its own facts keeps them
    await db.execute("UPDATE audio_tracks SET codec = 'aac' WHERE video_id = $1", str(vid))
    await tr._store(db, vid, await fake.transcribe(silence), WhisperSettings())
    assert (await _track(db, vid))["codec"] == "aac"


@pytest.mark.asyncio
async def test_progress_is_saved_while_it_runs_and_a_new_attempt_resumes_from_it(
    db: Database, tmp_path: Path, fake: FakeTranscriber, monkeypatch: pytest.MonkeyPatch
) -> None:
    monkeypatch.setenv("MAKTABA_STT_CHECKPOINT_S", "0.01")
    rt = await core_runtime(db)
    vid, _ = await _one_video(db, tmp_path)
    fp = await tr.input_fingerprint(db, Subject(kind="video", id=vid))
    assert fp is not None

    # a slow run saves its progress as it goes
    fake.slow = 0.1
    progress_rows: list[Any] = []

    async def spy(db_: Any, video_id: Any, fingerprint: str, cp: Any, **kw: Any) -> None:
        progress_rows.append(cp)
        await saved(db_, video_id, fingerprint, cp, **kw)

    saved = tr.save_checkpoint
    monkeypatch.setattr(tr, "save_checkpoint", spy)
    await enqueue_job(db, subject_kind="video", subject_id=vid, stage="transcribe")
    await drain_core(db, rt, only={"transcribe"})
    assert progress_rows and progress_rows[0].seek == 150
    assert progress_rows[0].segments[0]["text"] == "بسم الله"
    # stored: the checkpoint is gone
    q = "SELECT count(*) FROM transcribe_checkpoints WHERE video_id = $1"
    n = await db.fetchval(q, str(vid))
    assert n == 0

    # a checkpoint left by a stopped worker is resumed from, for the same input only
    from maktaba_pipeline.stt.settings import Checkpoint

    await saved(db, vid, fp, Checkpoint(seek=900, last_speech=8.5, segments=[dict(SEG)]))
    fake.slow = 0.0
    await enqueue_job(db, subject_kind="video", subject_id=vid, stage="transcribe", force=True)
    await drain_core(db, rt, only={"transcribe"})
    assert fake.resumed is not None and fake.resumed.seek == 900
    assert fake.resumed.segments[0]["text"] == "بسم الله"
    await saved(db, vid, "another-file", Checkpoint(seek=900))
    await enqueue_job(db, subject_kind="video", subject_id=vid, stage="transcribe", force=True)
    await drain_core(db, rt, only={"transcribe"})
    assert fake.resumed is None


@pytest.mark.asyncio
async def test_speech_only_decoding_keeps_the_file_s_timeline(
    db: Database, tmp_path: Path, fake: FakeTranscriber, monkeypatch: pytest.MonkeyPatch
) -> None:
    """The pauses are cut before Whisper; its times are mapped back to the file."""
    from maktaba_pipeline.stt import vad

    monkeypatch.setattr(tr, "use_vad", lambda: True)
    sr = 16000
    # speech at 1-3 s and 4-6 s of the 6 s file: Whisper sees 4 s of audio
    monkeypatch.setattr(vad, "speech_chunks", lambda audio: [(1 * sr, 3 * sr), (4 * sr, 6 * sr)])
    seen: list[tuple[int, float]] = []
    orig = fake.transcribe

    async def spy(audio: np.ndarray, **kw: Any) -> Transcript:
        seen.append((len(audio), kw.get("scale", 1.0)))
        return await orig(audio, **kw)

    monkeypatch.setattr(fake, "transcribe", spy)
    rt = await core_runtime(db)
    vid, _ = await _one_video(db, tmp_path)
    await enqueue_job(db, subject_kind="video", subject_id=vid, stage="transcribe")
    await drain_core(db, rt, only={"transcribe"})
    assert seen == [(4 * sr, 1.5)]
    rows = await db.fetch(
        "SELECT s.start_sec, s.end_sec FROM transcript_segments s JOIN transcripts t"
        " ON t.id = s.transcript_id WHERE t.video_id = $1 AND t.is_active ORDER BY s.seq",
        str(vid),
    )
    # LINES are (0.5, 2.25) and (2.5, 5.0) in packed time
    assert [(float(r["start_sec"]), float(r["end_sec"])) for r in rows] == [(1.5, 4.25), (4.5, 7.0)]
    summary = await db.fetchval(
        "SELECT output_summary FROM processing_jobs WHERE stage = 'transcribe'"
    )
    import json

    got = summary if isinstance(summary, dict) else json.loads(summary)
    assert got["audio_sec"] == 6.0  # the file's length, not the speech-only audio's


@pytest.mark.asyncio
async def test_saves_append_new_sentences_and_a_failed_save_does_not_stop_the_work(
    db: Database, tmp_path: Path, fake: FakeTranscriber, monkeypatch: pytest.MonkeyPatch
) -> None:
    from maktaba_pipeline.stt.settings import Checkpoint

    vid, _ = await _one_video(db, tmp_path)
    one, two = dict(SEG), {**SEG, "start": 2.0, "end": 3.0, "text": "الحمد لله"}
    await tr.save_checkpoint(db, vid, "fp", Checkpoint(seek=150, segments=[one]))
    await tr.save_checkpoint(db, vid, "fp", Checkpoint(seek=300, segments=[two]), append=True)
    cp = await tr.load_checkpoint(db, vid, "fp")
    assert cp is not None and cp.seek == 300
    assert [s["text"] for s in cp.segments] == ["بسم الله", "الحمد لله"]

    # every save fails: the file is still transcribed
    monkeypatch.setenv("MAKTABA_STT_CHECKPOINT_S", "0.01")

    async def broken(*a: Any, **k: Any) -> None:
        raise RuntimeError("could not resize shared memory segment")

    monkeypatch.setattr(tr, "save_checkpoint", broken)
    fake.slow = 0.05
    rt = await core_runtime(db)
    await enqueue_job(db, subject_kind="video", subject_id=vid, stage="transcribe")
    await drain_core(db, rt, only={"transcribe"})
    state = await db.fetchval("SELECT state FROM processing_jobs WHERE stage = 'transcribe'")
    assert state == "done"


@pytest.mark.asyncio
async def test_a_dropped_job_s_checkpoint_is_pruned_after_a_week(
    db: Database, tmp_path: Path, fake: FakeTranscriber
) -> None:
    from datetime import UTC, datetime, timedelta

    from maktaba_pipeline.engine.prune import prune_once
    from maktaba_pipeline.engine.sql import to_ts
    from maktaba_pipeline.stt.settings import Checkpoint

    vid, _ = await _one_video(db, tmp_path)
    await tr.save_checkpoint(db, vid, "fp", Checkpoint(seek=150))
    old = to_ts(db, datetime.now(UTC) - timedelta(days=8))
    await db.execute("UPDATE transcribe_checkpoints SET updated_at = $1", old)
    await prune_once(db)
    assert await db.fetchval("SELECT count(*) FROM transcribe_checkpoints") == 0


@pytest.mark.asyncio
@pytest.mark.parametrize("reads_a_file", [False, True])
async def test_extract_is_asked_for_only_when_the_backend_reads_a_file(
    reads_a_file: bool,
    db: Database,
    tmp_path: Path,
    fake: FakeTranscriber,
    monkeypatch: pytest.MonkeyPatch,
) -> None:
    """A streaming backend (whisper-mlx) transcribes off the share and never queues
    extract. One that reads a file (openai-api) with no WAV yet waits, asks for extract
    (graph ``may_request``) and decodes nothing."""
    from maktaba_pipeline.stt import transcribe as stt_transcribe

    # the configured backend, as the stage reads it
    monkeypatch.setattr(
        stt_transcribe, "configured_backend_requires_file", lambda settings=None: reads_a_file
    )
    rt = await core_runtime(db)
    vid, _ = await _one_video(db, tmp_path)
    await enqueue_job(db, subject_kind="video", subject_id=vid, stage="transcribe")
    assert await drain_core(db, rt, only={"transcribe"}) == ["transcribe"]

    job = await db.fetchrow("SELECT outcome FROM processing_jobs WHERE stage = 'transcribe'")
    extract = await db.fetch(
        "SELECT state, triggered_by_stage FROM processing_jobs WHERE stage = 'extract'"
    )
    if reads_a_file:
        assert job is not None and job["outcome"] == "waiting_inputs"
        assert [(r["state"], r["triggered_by_stage"]) for r in extract] == [
            ("pending", "transcribe")
        ]
        assert fake.calls == 0
    else:
        assert extract == []
        assert fake.calls == 1


def _two_audio_ffprobe() -> dict[str, Any]:
    """The probe's output for :func:`two_track_file`: English (default), Arabic."""
    return {
        "format": {"format_name": "matroska,webm"},
        "streams": [
            {
                "codec_type": "audio",
                "codec_name": "aac",
                "channels": 1,
                "sample_rate": "48000",
                "tags": {"language": lang},
                "disposition": {"default": default},
            }
            for lang, default in (("eng", 1), ("ara", 0))
        ],
    }


@needs_ffmpeg
@pytest.mark.asyncio
@pytest.mark.parametrize("probed", [True, False])
async def test_the_chosen_track_of_a_two_track_file_is_the_one_decoded(
    probed: bool, db: Database, tmp_path: Path, monkeypatch: pytest.MonkeyPatch
) -> None:
    """Off the share, a file with an English (default, 0:a:0) and an Arabic (0:a:1)
    track: the selection policy picks Arabic, ffmpeg decodes ``-map 0:a:1`` and the
    transcript is recorded against the Arabic track. Not probed: the first stream, as
    track 0, as before."""
    from maktaba_pipeline.engine.sql import dumps

    f = FakeTranscriber()
    monkeypatch.setattr(tr, "get_transcriber", lambda settings: f)
    monkeypatch.setattr(tr, "use_vad", lambda: False)
    rt = await core_runtime(db)
    vid, media = await _one_video(db, tmp_path)
    two_track_file(media)
    arabic: Any = None
    if probed:
        cast = "::jsonb" if is_pg(db) else ""
        await db.execute(
            f"INSERT INTO media_info (video_id, container, raw_ffprobe)"
            f" VALUES ($1, 'matroska,webm', $2{cast})",
            str(vid),
            dumps(_two_audio_ffprobe()),
        )
        for idx, lang, default in ((0, "eng", True), (1, "ara", False)):
            await db.execute(
                "INSERT INTO audio_tracks (video_id, track_index, codec, channels,"
                " sample_rate, language, is_default) VALUES ($1, $2, 'aac', 1, 48000, $3, $4)",
                str(vid),
                idx,
                lang,
                default if is_pg(db) else int(default),
            )
        arabic = await db.fetchval(
            "SELECT id FROM audio_tracks WHERE video_id = $1 AND track_index = 1", str(vid)
        )
    await enqueue_job(db, subject_kind="video", subject_id=vid, stage="transcribe")
    assert await drain_core(db, rt, only={"transcribe"}) == ["transcribe"]

    assert f.calls == 1
    heard = dominant_hz(f.audio[0])
    t = await db.fetchrow(
        "SELECT a.track_index, a.id FROM transcripts t JOIN audio_tracks a"
        " ON a.id = t.audio_track_id WHERE t.video_id = $1 AND t.is_active",
        str(vid),
    )
    assert t is not None
    if probed:
        assert heard == pytest.approx(ARABIC_HZ, abs=5)
        assert t["id"] == arabic
    else:
        assert heard == pytest.approx(ENGLISH_HZ, abs=5)
        assert t["track_index"] == 0


async def _asked_while_it_runs(
    db: Database, rt: Any, fake: FakeTranscriber, vid: Any, sets: str
) -> Any:
    """The transcribe job after the home set ``sets`` on it while it decoded."""
    fake.slow = 30.0
    await enqueue_job(db, subject_kind="video", subject_id=vid, stage="transcribe")
    run = asyncio.create_task(drain_core(db, rt, only={"transcribe"}, max_jobs=1))
    async with asyncio.timeout(20):
        while not fake.calls:
            await asyncio.sleep(0.01)
        await db.execute(f"UPDATE processing_jobs SET {sets} WHERE stage = 'transcribe'")
        await run
    return await db.fetchrow("SELECT * FROM processing_jobs WHERE stage = 'transcribe'")


@pytest.mark.asyncio
async def test_a_pause_stops_it_with_its_place_saved_until_it_is_resumed(
    db: Database, tmp_path: Path, fake: FakeTranscriber, monkeypatch: pytest.MonkeyPatch
) -> None:
    monkeypatch.setattr(tr, "STOP_CHECK_S", 0.02)
    rt = await core_runtime(db)
    vid, _ = await _one_video(db, tmp_path)
    row = await _asked_while_it_runs(
        db, rt, fake, vid, "pause_requested = true, paused_reason = 'user'"
    )
    assert (row["state"], row["paused_reason"], row["claimed_by"]) == ("paused", "user", None)
    assert row["pause_requested"]
    q = "SELECT seek_frames FROM transcribe_checkpoints WHERE video_id = $1"
    assert await db.fetchval(q, str(vid)) == 150

    # no worker takes it back while the pause stands
    assert await drain_core(db, rt, only={"transcribe"}) == []

    fake.slow = 0.0
    await db.execute(
        "UPDATE processing_jobs SET state = 'pending', pause_requested = false,"
        " paused_reason = NULL WHERE stage = 'transcribe'"
    )
    await drain_core(db, rt, only={"transcribe"})
    assert fake.resumed is not None and fake.resumed.seek == 150
    row = await db.fetchrow("SELECT state FROM processing_jobs WHERE stage = 'transcribe'")
    assert row["state"] == "done"


@pytest.mark.asyncio
async def test_a_stopping_worker_s_pause_is_picked_up_again(
    db: Database, tmp_path: Path, fake: FakeTranscriber, monkeypatch: pytest.MonkeyPatch
) -> None:
    monkeypatch.setattr(tr, "STOP_CHECK_S", 0.02)
    rt = await core_runtime(db)
    vid, _ = await _one_video(db, tmp_path)
    row = await _asked_while_it_runs(
        db, rt, fake, vid, "pause_requested = true, paused_reason = 'shutdown'"
    )
    assert (row["state"], row["paused_reason"]) == ("paused", "shutdown")
    assert not row["pause_requested"]
    fake.slow = 0.0
    assert await drain_core(db, rt, only={"transcribe"}) == ["transcribe"]
    assert fake.resumed is not None and fake.resumed.seek == 150


@pytest.mark.asyncio
async def test_a_cancel_stops_it_and_stores_no_transcript(
    db: Database, tmp_path: Path, fake: FakeTranscriber, monkeypatch: pytest.MonkeyPatch
) -> None:
    monkeypatch.setattr(tr, "STOP_CHECK_S", 0.02)
    rt = await core_runtime(db)
    vid, _ = await _one_video(db, tmp_path)
    row = await _asked_while_it_runs(db, rt, fake, vid, "cancel_requested = true")
    assert (row["state"], row["claimed_by"]) == ("cancelled", None)
    assert await db.fetchval("SELECT count(*) FROM transcripts") == 0


@pytest.mark.asyncio
@pytest.mark.parametrize(
    ("sets", "state"),
    [
        ("pause_requested = true, paused_reason = 'user'", "paused"),
        ("cancel_requested = true", "cancelled"),
    ],
)
async def test_it_stops_while_a_long_file_is_still_read(
    db: Database,
    tmp_path: Path,
    fake: FakeTranscriber,
    monkeypatch: pytest.MonkeyPatch,
    sets: str,
    state: str,
) -> None:
    reading, ended = asyncio.Event(), asyncio.Event()

    async def decode(path: str, timeout: float = 0, *, stream: int = 0) -> np.ndarray:
        reading.set()
        try:
            await asyncio.sleep(60)
        finally:
            ended.set()
        raise AssertionError("read to its end")

    monkeypatch.setattr(tr, "decode_audio", decode)
    monkeypatch.setattr(tr, "STOP_CHECK_S", 0.02)
    rt = await core_runtime(db)
    vid, _ = await _one_video(db, tmp_path)
    await enqueue_job(db, subject_kind="video", subject_id=vid, stage="transcribe")
    run = asyncio.create_task(drain_core(db, rt, only={"transcribe"}, max_jobs=1))
    async with asyncio.timeout(20):
        await reading.wait()
        await db.execute(f"UPDATE processing_jobs SET {sets} WHERE stage = 'transcribe'")
        await run
    row = await db.fetchrow("SELECT state FROM processing_jobs WHERE stage = 'transcribe'")
    assert row["state"] == state
    assert ended.is_set()
    assert fake.calls == 0


@pytest.mark.asyncio
async def test_a_stopped_read_ends_its_ffmpeg(
    tmp_path: Path, monkeypatch: pytest.MonkeyPatch
) -> None:
    from maktaba_pipeline.stt import env as stt_env

    pid = tmp_path / "pid"
    ffmpeg = tmp_path / "ffmpeg"
    ffmpeg.write_text(f'#!/bin/sh\necho $$ > "{pid}.new"\nmv "{pid}.new" "{pid}"\nexec sleep 60\n')
    ffmpeg.chmod(0o755)
    monkeypatch.setattr(stt_env, "ffmpeg_binary", lambda: str(ffmpeg))
    read = asyncio.create_task(stt_env.decode_audio("a.mp4"))
    async with asyncio.timeout(20):
        while not pid.exists():
            await asyncio.sleep(0.01)
        read.cancel()
        with pytest.raises(asyncio.CancelledError):
            await read
    with pytest.raises(ProcessLookupError):
        os.kill(int(pid.read_text()), 0)


@pytest.mark.asyncio
async def test_a_stop_check_the_home_cannot_answer_does_not_end_the_work() -> None:
    class Ctx:
        async def check_stop(self) -> None:
            raise ConnectionError("the database is away")

    assert await tr._asked_to_stop(Ctx()) is None  # type: ignore[arg-type]
