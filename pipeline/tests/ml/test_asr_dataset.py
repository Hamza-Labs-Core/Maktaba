"""Unit tests for the leakage-proof ASR dataset exporter (Story 61.05)."""

from __future__ import annotations

import hashlib
import json
from pathlib import Path

import pytest

from maktaba_pipeline.ml.asr_dataset import (
    ASRExportConfig,
    ASRSegmentRow,
    LeakageError,
    assert_no_leakage,
    export_asr_dataset,
    filter_train_candidates,
    load_excluded_holdouts,
    normalized_wer,
)


def _row(
    rid: str,
    *,
    video_id: str = "v1",
    speaker_id: str | None = "spk1",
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
        label_source=label_source,
        split=split,
        source_audio_path=source_audio_path,
        whisper_text=whisper_text,
        cohere_text=cohere_text,
        avg_logprob=avg_logprob,
        no_speech_prob=no_speech_prob,
        open_word_flags=open_word_flags,
    )


def test_whisper_cohere_agreement_and_quality_gates() -> None:
    assert normalized_wer("إِنَّ اللهَ مَعَ الصَّابِرِينَ", "ان الله مع الصابرين") == 0.0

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

    # Opt-in cohere_relabel includes tagged rows
    kept_with_relabel = filter_train_candidates(
        candidates,
        excluded_videos=set(),
        excluded_speakers=set(),
        config=ASRExportConfig(sources=("human_verified", "cohere_relabel")),
    )
    assert [r.id for r in kept_with_relabel] == ["human-ok", "relabel-opt-out"]


def test_leakage_guard_fail_closed_before_manifest(tmp_path: Path) -> None:
    eval_rows = [_row("e1", video_id="v-eval", speaker_id="spk-eval", split="eval")]
    leaky_train = [_row("t1", video_id="v-eval", speaker_id="spk-other")]

    with pytest.raises(LeakageError, match="video leakage"):
        export_asr_dataset(
            train_candidates=leaky_train,
            eval_rows=eval_rows,
            out_dir=tmp_path / "leaky-out",
            config=ASRExportConfig(cut_audio=False, output_format="jsonl"),
            skip_filtering=True,
        )
    assert not (tmp_path / "leaky-out" / "manifest.json").exists()

    # Speaker leakage check when exclude_eval_speakers=True
    speaker_leaky = [_row("t2", video_id="v-other", speaker_id="spk-eval")]
    with pytest.raises(LeakageError, match="speaker leakage"):
        assert_no_leakage(
            speaker_leaky,
            eval_rows,
            exclude_eval_speakers=True,
        )


def test_export_asr_dataset_cuts_audio_shards_and_seals_manifest(tmp_path: Path) -> None:
    def fake_cutter(src: Path, dst: Path, start: float, end: float, fmt: str) -> None:
        dst.parent.mkdir(parents=True, exist_ok=True)
        dst.write_bytes(f"PCM16K:{src.name}:{start:.1f}-{end:.1f}:{fmt}".encode())

    eval_rows = [
        _row("e1", video_id="v-eval", speaker_id="spk-eval", split="eval", end_sec=6.0),
    ]
    train_candidates = [
        _row("t1", video_id="v-train-1", speaker_id="spk-a", end_sec=8.0),
        _row("t2", video_id="v-train-2", speaker_id="spk-b", end_sec=10.0),
        # Should be dropped automatically by leakage filter:
        _row("t-eval-vid", video_id="v-eval", speaker_id="spk-c", end_sec=5.0),
        _row("t-eval-spk", video_id="v-train-3", speaker_id="spk-eval", end_sec=5.0),
    ]

    out_dir = tmp_path / "asr-export"
    manifest = export_asr_dataset(
        train_candidates=train_candidates,
        eval_rows=eval_rows,
        out_dir=out_dir,
        config=ASRExportConfig(
            exclude_eval_speakers=True,
            audio_format="wav",
            shard_size=1,
            output_format="jsonl",
            eval_set_ids=("eval-set-1",),
        ),
        cutter=fake_cutter,
    )

    assert manifest.leakage_check_passed is True
    assert manifest.train_count == 2
    assert manifest.eval_count == 1
    assert (out_dir / "manifest.json").exists()
    assert (out_dir / "dataset_info.json").exists()
    assert (out_dir / "data" / "train-00000-of-00002.jsonl").exists()
    assert (out_dir / "data" / "train-00001-of-00002.jsonl").exists()
    assert (out_dir / "data" / "eval-00000-of-00001.jsonl").exists()

    # Verify every file checksum recorded in manifest.json matches disk bytes.
    disk_manifest = json.loads((out_dir / "manifest.json").read_text(encoding="utf-8"))
    assert disk_manifest["leakage_check_passed"] is True
    assert disk_manifest["eval_set_ids_excluded"] == ["eval-set-1"]
    for rel_path, meta in disk_manifest["files"].items():
        actual_sha = hashlib.sha256((out_dir / rel_path).read_bytes()).hexdigest()
        assert actual_sha == meta["sha256"]


def test_load_excluded_holdouts(tmp_path: Path) -> None:
    snap = tmp_path / "eval_snapshot.json"
    snap.write_text(
        json.dumps(
            {
                "video_ids": ["v1", "v2"],
                "speaker_ids": ["s1"],
                "items": [{"video_id": "v3", "speaker_id": "s2"}],
            }
        ),
        encoding="utf-8",
    )
    vids, spks = load_excluded_holdouts(snap)
    assert vids == {"v1", "v2", "v3"}
    assert spks == {"s1", "s2"}
