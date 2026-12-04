"""Unit tests for the leakage-proof ASR dataset exporter (Story 61.05)."""

from __future__ import annotations

import hashlib
import json
import math
import shutil
import struct
import wave
from pathlib import Path

import pytest

from maktaba_pipeline.ml.asr_dataset import (
    ASRExportConfig,
    ASRSegmentRow,
    LeakageError,
    assert_no_leakage,
    cut_audio_clip_ffmpeg,
    export_asr_dataset,
    filter_train_candidates,
    load_excluded_holdouts,
    load_holdout_spec,
    normalized_wer,
)


def _row(
    rid: str,
    *,
    video_id: str = "v1",
    speaker_id: str | None = "spk1",
    voiceprint_speaker_id: str | None = None,
    channel_id: str | None = None,
    series_id: str | None = None,
    text: str = "الحمد لله رب العالمين",
    label_source: str = "human_verified",
    split: str = "train",
    start_sec: float = 0.0,
    end_sec: float = 5.0,
    whisper_text: str | None = None,
    cohere_text: str | None = None,
    avg_logprob: float | None = -0.1,
    no_speech_prob: float | None = 0.05,
    open_word_flags: int = 0,
    source_audio_path: str | None = "/fake/audio.wav",
) -> ASRSegmentRow:
    return ASRSegmentRow(
        id=rid,
        video_id=video_id,
        transcript_id=f"t-{video_id}",
        segment_seq=1,
        start_sec=start_sec,
        end_sec=end_sec,
        text=text,
        library_id="lib1",
        speaker_id=speaker_id,
        voiceprint_speaker_id=voiceprint_speaker_id,
        channel_id=channel_id,
        series_id=series_id,
        label_source=label_source,
        split=split,
        source_audio_path=source_audio_path,
        whisper_text=whisper_text,
        cohere_text=cohere_text,
        avg_logprob=avg_logprob,
        no_speech_prob=no_speech_prob,
        open_word_flags=open_word_flags,
    )


def _write_tone_wav(path: Path, *, duration_sec: float = 1.2, sample_rate: int = 16000) -> None:
    n_frames = int(duration_sec * sample_rate)
    with wave.open(str(path), "wb") as wf:
        wf.setnchannels(1)
        wf.setsampwidth(2)
        wf.setframerate(sample_rate)
        frames = bytearray()
        for i in range(n_frames):
            val = int(12000 * math.sin(2.0 * math.pi * 440.0 * i / sample_rate))
            frames.extend(struct.pack("<h", val))
        wf.writeframes(bytes(frames))


def test_whisper_cohere_agreement_and_quality_gates() -> None:
    assert normalized_wer("إِنَّ اللهَ مَعَ الصَّابِرِينَ", "ان الله مع الصابرين") == 0.0

    candidates = [
        _row("human-ok", video_id="v1", label_source="human_verified"),
        _row(
            "agree-ok",
            video_id="v2",
            label_source="whisper_cohere_agree",
            whisper_text="إِنَّ اللَّهَ مَعَ الصَّابِرِينَ",
            cohere_text="ان الله مع الصابرين",
            avg_logprob=-0.2,
            no_speech_prob=0.1,
            open_word_flags=0,
        ),
        _row(
            "agree-disagree",
            video_id="v3",
            label_source="whisper_cohere_agree",
            whisper_text="كتاب الصيام",
            cohere_text="كتاب الصلاة",
        ),
        _row(
            "agree-flagged",
            video_id="v4",
            label_source="whisper_cohere_agree",
            whisper_text="كتاب الصلاة",
            cohere_text="كتاب الصلاة",
            open_word_flags=1,
        ),
        _row(
            "agree-low-logprob",
            video_id="v5",
            label_source="whisper_cohere_agree",
            whisper_text="كتاب الصلاة",
            cohere_text="كتاب الصلاة",
            avg_logprob=-0.9,
        ),
        _row(
            "agree-too-short",
            video_id="v6",
            label_source="whisper_cohere_agree",
            start_sec=0.0,
            end_sec=0.4,
            whisper_text="نعم",
            cohere_text="نعم",
        ),
        _row(
            "relabel-opt-out",
            video_id="v7",
            label_source="cohere_relabel",
        ),
    ]

    kept = filter_train_candidates(
        candidates,
        excluded_videos=set(),
        excluded_speakers=set(),
        config=ASRExportConfig(),
    )
    assert [r.id for r in kept] == ["human-ok", "agree-ok"]

    kept_with_relabel = filter_train_candidates(
        candidates,
        excluded_videos=set(),
        excluded_speakers=set(),
        config=ASRExportConfig(sources=("human_verified", "cohere_relabel")),
    )
    assert [r.id for r in kept_with_relabel] == ["human-ok", "relabel-opt-out"]


def test_max_hours_samples_unbiased_across_video_ids() -> None:
    """--max-hours must sample by seeded hash rather than taking alphabetically first videos."""
    candidates = [
        _row(f"r-{i:03d}", video_id=f"vid-{i:03d}", speaker_id=f"s-{i}", end_sec=10.0)
        for i in range(60)
    ]
    kept = filter_train_candidates(
        candidates,
        excluded_videos=set(),
        excluded_speakers=set(),
        config=ASRExportConfig(max_hours=100.0 / 3600.0, seed=17),
    )
    assert len(kept) == 10
    # Must NOT simply be vid-000..vid-009
    assert [r.video_id for r in kept] != [f"vid-{i:03d}" for i in range(10)]


def test_leakage_guard_fails_closed_without_holdout_and_checks_speaker_series(
    tmp_path: Path,
) -> None:
    train_only = [_row("t1", video_id="v1", speaker_id="spk-a")]

    # Fails closed when no holdout source is provided and allow_no_holdout=False
    with pytest.raises(LeakageError, match="no holdout source"):
        export_asr_dataset(
            train_candidates=train_only,
            eval_rows=[],
            out_dir=tmp_path / "no-holdout-fail",
            config=ASRExportConfig(cut_audio=False, output_format="jsonl"),
        )
    assert not (tmp_path / "no-holdout-fail" / "manifest.json").exists()

    # Explicit allow_no_holdout succeeds but records no_holdout=True and leakage_check_passed=False
    no_ho = export_asr_dataset(
        train_candidates=train_only,
        eval_rows=[],
        out_dir=tmp_path / "no-holdout-ok",
        config=ASRExportConfig(cut_audio=False, output_format="jsonl", allow_no_holdout=True),
    )
    assert no_ho.no_holdout is True
    assert no_ho.leakage_check_passed is False
    assert no_ho.holdout_count == 0

    eval_rows = [
        _row(
            "e1",
            video_id="v-eval",
            speaker_id="spk-eval",
            series_id="ser-eval",
            channel_id="ch-eval",
            split="eval",
        )
    ]
    leaky_vid = [_row("t1", video_id="v-eval", speaker_id="spk-other")]
    with pytest.raises(LeakageError, match="video leakage"):
        export_asr_dataset(
            train_candidates=leaky_vid,
            eval_rows=eval_rows,
            out_dir=tmp_path / "leaky-out",
            config=ASRExportConfig(cut_audio=False, output_format="jsonl"),
            skip_filtering=True,
        )
    assert not (tmp_path / "leaky-out" / "manifest.json").exists()

    # Default exclude_eval_speakers is True
    assert ASRExportConfig().exclude_eval_speakers is True

    with pytest.raises(LeakageError, match="speaker leakage"):
        assert_no_leakage([_row("t2", video_id="v-other", speaker_id="spk-eval")], eval_rows)

    with pytest.raises(LeakageError, match="series leakage"):
        assert_no_leakage(
            [_row("t3", video_id="v-other", speaker_id="spk-other", series_id="ser-eval")],
            eval_rows,
        )

    with pytest.raises(LeakageError, match="holdout-unit leakage"):
        assert_no_leakage(
            [_row("t4", video_id="v-other", speaker_id="spk-other", channel_id="ch-eval")],
            eval_rows,
            excluded_holdout_units={"channel:ch-eval"},
        )


def test_export_asr_dataset_streams_per_shard_and_seals_manifest(tmp_path: Path) -> None:
    cut_order: list[str] = []
    out_dir = tmp_path / "asr-export"

    def tracking_cutter(src: Path, dst: Path, start: float, end: float, fmt: str) -> None:
        # When cutting shard 1 (second train row), shard 0 must already exist on disk!
        if dst.stem == "t2":
            assert (out_dir / "data" / "train-00000-of-00002.jsonl").exists()
        cut_order.append(dst.stem)
        dst.parent.mkdir(parents=True, exist_ok=True)
        dst.write_bytes(f"PCM16K:{src.name}:{start:.1f}-{end:.1f}:{fmt}".encode())

    eval_rows = [
        _row("e1", video_id="v-eval", speaker_id="spk-eval", split="eval", end_sec=6.0),
    ]
    train_candidates = [
        _row("t1", video_id="v-train-1", speaker_id="spk-a", end_sec=8.0),
        _row("t2", video_id="v-train-2", speaker_id="spk-b", end_sec=10.0),
        _row("t-eval-vid", video_id="v-eval", speaker_id="spk-c", end_sec=5.0),
        _row("t-eval-spk", video_id="v-train-3", speaker_id="spk-eval", end_sec=5.0),
    ]

    manifest = export_asr_dataset(
        train_candidates=train_candidates,
        eval_rows=eval_rows,
        out_dir=out_dir,
        config=ASRExportConfig(
            audio_format="wav",
            shard_size=1,
            output_format="jsonl",
            eval_set_ids=("eval-set-1",),
        ),
        cutter=tracking_cutter,
    )

    assert manifest.leakage_check_passed is True
    assert manifest.no_holdout is False
    assert manifest.holdout_count >= 2
    assert len(manifest.holdout_sha256) == 64
    assert manifest.train_count == 2
    assert manifest.eval_count == 1
    assert (out_dir / "manifest.json").exists()
    assert (out_dir / "dataset_info.json").exists()
    assert (out_dir / "README.md").exists()
    readme = (out_dir / "README.md").read_text(encoding="utf-8")
    assert "sampling_rate: 16000" in readme
    assert "data/train-*.jsonl" in readme

    # Audio paths in shards are absolute so HF datasets never break on CWD
    first_rec = json.loads(
        (out_dir / "data" / "train-00000-of-00002.jsonl").read_text(encoding="utf-8").strip()
    )
    assert Path(first_rec["audio"]["path"]).is_absolute()

    disk_manifest = json.loads((out_dir / "manifest.json").read_text(encoding="utf-8"))
    assert disk_manifest["leakage_check_passed"] is True
    assert disk_manifest["eval_set_ids_excluded"] == ["eval-set-1"]
    assert disk_manifest["holdout_count"] == manifest.holdout_count
    assert disk_manifest["holdout_sha256"] == manifest.holdout_sha256
    for rel_path, meta in disk_manifest["files"].items():
        actual_sha = hashlib.sha256((out_dir / rel_path).read_bytes()).hexdigest()
        assert actual_sha == meta["sha256"]


@pytest.mark.skipif(shutil.which("ffmpeg") is None, reason="ffmpeg not installed on runner")
def test_cut_audio_clip_ffmpeg_real_tone(tmp_path: Path) -> None:
    src = tmp_path / "tone.wav"
    dst_wav = tmp_path / "cut.wav"
    dst_flac = tmp_path / "cut.flac"
    _write_tone_wav(src, duration_sec=1.2)

    cut_audio_clip_ffmpeg(src, dst_wav, 0.2, 0.7, "wav", timeout_sec=15.0)
    assert dst_wav.exists() and dst_wav.stat().st_size > 1000
    with wave.open(str(dst_wav), "rb") as wf:
        assert wf.getnchannels() == 1
        assert wf.getframerate() == 16000
        assert wf.getsampwidth() == 2

    cut_audio_clip_ffmpeg(src, dst_flac, 0.2, 0.7, "flac", timeout_sec=15.0)
    assert dst_flac.exists() and dst_flac.read_bytes()[:4] == b"fLaC"


def test_export_asr_hf_datasets_load_dataset_roundtrip(tmp_path: Path) -> None:
    datasets = pytest.importorskip("datasets")
    pytest.importorskip("pyarrow")
    if shutil.which("ffmpeg") is None:
        pytest.skip("ffmpeg not installed on runner")

    src = tmp_path / "tone.wav"
    _write_tone_wav(src, duration_sec=2.0)

    out_dir = tmp_path / "hf-export"
    # Deliberately mix all-None speaker_id on shard 0 with non-None on shard 1 to verify
    # explicit Arrow schema prevents cross-shard null-type casting failures.
    export_asr_dataset(
        train_candidates=[
            _row(
                "t1",
                video_id="v1",
                speaker_id=None,
                start_sec=0.0,
                end_sec=1.2,
                source_audio_path=str(src),
            ),
            _row(
                "t2",
                video_id="v2",
                speaker_id="spk-b",
                start_sec=0.2,
                end_sec=1.4,
                source_audio_path=str(src),
            ),
        ],
        eval_rows=[
            _row(
                "e1",
                video_id="v-eval",
                speaker_id="spk-eval",
                split="eval",
                start_sec=0.0,
                end_sec=1.2,
                source_audio_path=str(src),
            ),
        ],
        out_dir=out_dir,
        config=ASRExportConfig(
            audio_format="wav",
            shard_size=1,
            embed_audio=True,
            output_format="parquet",
        ),
    )
    ds = datasets.load_dataset(str(out_dir))
    assert len(ds["train"]) == 2
    assert len(ds["eval"]) == 1
    assert ds["train"][0]["speaker_id"] is None
    assert ds["train"][1]["speaker_id"] == "spk-b"


def test_load_excluded_holdouts_and_spec(tmp_path: Path) -> None:
    snap = tmp_path / "eval_snapshot.json"
    snap.write_text(
        json.dumps(
            {
                "eval_set_id": "es-42",
                "video_ids": ["v1", "v2"],
                "speaker_ids": ["s1"],
                "holdout_units": ["voiceprint:s1", "channel:ch-9"],
                "items": [{"video_id": "v3", "speaker_id": "s2", "series_id": "ser-7"}],
            }
        ),
        encoding="utf-8",
    )
    vids, spks = load_excluded_holdouts(snap)
    assert vids == {"v1", "v2", "v3"}
    assert spks == {"s1", "s2"}
    spec = load_holdout_spec(snap)
    assert spec.eval_set_ids == ("es-42",)
    assert spec.holdout_units == frozenset({"voiceprint:s1", "channel:ch-9"})
    assert spec.series_ids == frozenset({"ser-7"})
