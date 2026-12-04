"""Leakage-proof ASR training and evaluation dataset exporter (Epic 61, Story 61.05).

Exports 16 kHz mono audio clips plus normalized metadata into a Hugging Face
``datasets``-compatible directory (sharded Parquet when ``pyarrow`` is installed,
or JSONL shards otherwise) alongside ``dataset_info.json`` and a SHA-256-sealed
``manifest.json``.

Supported training sources:

- ``human_verified``: human-verified segments (``eval_items`` with ``split='train'``
  or active ``transcript_edits``) outside any held-out eval set.
- ``whisper_cohere_agree``: segments where Whisper and the Cohere second listen
  agree within ``max_agreement_wer`` (default ``0.0`` after Arabic folding),
  meeting logprob/no-speech/duration gates with zero open ``word_flags``.
- ``cohere_relabel`` (opt-in only): segments where Cohere replaced Whisper words,
  explicitly tagged ``label_source='cohere_relabel'`` for provenance filtering.
"""

from __future__ import annotations

import hashlib
import importlib
import importlib.util
import json
import subprocess
from collections import Counter, defaultdict
from collections.abc import Callable, Iterable, Mapping, Sequence
from dataclasses import dataclass, field
from datetime import UTC, datetime
from pathlib import Path
from typing import Any

from .metrics import edit_distance_ops, normalize_arabic

__all__ = [
    "ALL_SOURCES",
    "DEFAULT_SOURCES",
    "ASRDatasetManifest",
    "ASRExportConfig",
    "ASRSegmentRow",
    "AudioCutter",
    "LeakageError",
    "assert_no_leakage",
    "cut_audio_clip_ffmpeg",
    "export_asr_dataset",
    "filter_train_candidates",
    "load_excluded_holdouts",
    "normalized_wer",
]

DEFAULT_SOURCES: tuple[str, ...] = ("human_verified", "whisper_cohere_agree")
ALL_SOURCES: tuple[str, ...] = ("human_verified", "whisper_cohere_agree", "cohere_relabel")


class LeakageError(RuntimeError):
    """Raised when any training row overlaps a held-out eval video or locked eval speaker."""


@dataclass(frozen=True, slots=True)
class ASRSegmentRow:
    """One candidate or held-out ASR segment ready for filtering and export."""

    id: str
    video_id: str
    transcript_id: str
    segment_seq: int
    start_sec: float
    end_sec: float
    text: str
    library_id: str
    label_source: str  # "human_verified" | "whisper_cohere_agree" | "cohere_relabel" | "eval"
    split: str = "train"  # "train" | "eval"
    original_text: str = ""
    speaker_id: str | None = None
    language: str = "ar"
    source_audio_path: str | None = None
    whisper_text: str | None = None
    cohere_text: str | None = None
    avg_logprob: float | None = None
    no_speech_prob: float | None = None
    open_word_flags: int = 0

    @property
    def duration_sec(self) -> float:
        return max(0.0, float(self.end_sec) - float(self.start_sec))


@dataclass(frozen=True, slots=True)
class ASRExportConfig:
    """Filtering, audio cutting, and sharding options for :func:`export_asr_dataset`."""

    sources: tuple[str, ...] = DEFAULT_SOURCES
    max_agreement_wer: float = 0.0
    min_avg_logprob: float = -0.4
    max_no_speech: float = 0.3
    min_duration_sec: float = 1.0
    max_duration_sec: float = 30.0
    max_hours: float | None = None
    exclude_eval_speakers: bool = False
    audio_format: str = "flac"  # "flac" | "wav"
    embed_audio: bool = False
    cut_audio: bool = True
    shard_size: int = 5000
    output_format: str = "auto"  # "auto" | "parquet" | "jsonl"
    eval_set_ids: tuple[str, ...] = ()

    def validate(self) -> None:
        if not self.sources:
            raise ValueError("sources must not be empty")
        unknown = [s for s in self.sources if s not in ALL_SOURCES]
        if unknown:
            raise ValueError(f"unknown sources: {unknown}")
        if self.audio_format not in ("flac", "wav"):
            raise ValueError(f"audio_format must be 'flac' or 'wav', got {self.audio_format!r}")
        if self.output_format not in ("auto", "parquet", "jsonl"):
            raise ValueError(
                f"output_format must be 'auto', 'parquet', or 'jsonl', got {self.output_format!r}"
            )
        if self.min_duration_sec < 0 or self.max_duration_sec <= self.min_duration_sec:
            raise ValueError("max_duration_sec must be greater than min_duration_sec >= 0")
        if self.shard_size < 1:
            raise ValueError("shard_size must be >= 1")


@dataclass(frozen=True, slots=True)
class ASRDatasetManifest:
    """Summary returned by :func:`export_asr_dataset` and written to ``manifest.json``."""

    out_dir: Path
    format: str
    audio_format: str
    train_count: int
    eval_count: int
    hours_by_split: Mapping[str, float]
    hours_by_source: Mapping[str, float]
    speaker_counts: Mapping[str, int]
    eval_set_ids_excluded: tuple[str, ...]
    excluded_video_count: int
    excluded_speaker_count: int
    leakage_check_passed: bool
    files: Mapping[str, Mapping[str, Any]] = field(default_factory=dict)

    def as_dict(self) -> dict[str, Any]:
        return {
            "schema_version": 1,
            "kind": "asr",
            "created_at": datetime.now(UTC).isoformat(),
            "format": self.format,
            "audio_format": self.audio_format,
            "counts": {
                "train": self.train_count,
                "eval": self.eval_count,
            },
            "hours_by_split": dict(self.hours_by_split),
            "hours_by_source": dict(self.hours_by_source),
            "speaker_counts": dict(self.speaker_counts),
            "eval_set_ids_excluded": list(self.eval_set_ids_excluded),
            "excluded_video_count": self.excluded_video_count,
            "excluded_speaker_count": self.excluded_speaker_count,
            "leakage_check_passed": self.leakage_check_passed,
            "files": {k: dict(v) for k, v in self.files.items()},
        }


AudioCutter = Callable[[Path, Path, float, float, str], None]


def normalized_wer(text_a: str, text_b: str) -> float:
    """Word error rate between two strings after Arabic normalization."""
    ref_tokens = normalize_arabic(text_a).split()
    hyp_tokens = normalize_arabic(text_b).split()
    if not ref_tokens:
        return 0.0 if not hyp_tokens else 1.0
    ops = edit_distance_ops(ref_tokens, hyp_tokens)
    return ops.edits / len(ref_tokens)


def cut_audio_clip_ffmpeg(
    source_path: Path,
    out_path: Path,
    start_sec: float,
    end_sec: float,
    audio_format: str = "flac",
) -> None:
    """Extract a 16 kHz mono 16-bit PCM clip via ``ffmpeg``."""
    out_path.parent.mkdir(parents=True, exist_ok=True)
    duration = max(0.05, end_sec - start_sec)
    codec = "flac" if audio_format == "flac" else "pcm_s16le"
    cmd = [
        "ffmpeg",
        "-nostdin",
        "-hide_banner",
        "-loglevel",
        "error",
        "-y",
        "-ss",
        f"{max(0.0, start_sec):.3f}",
        "-t",
        f"{duration:.3f}",
        "-i",
        str(source_path),
        "-vn",
        "-ac",
        "1",
        "-ar",
        "16000",
        "-sample_fmt",
        "s16",
        "-c:a",
        codec,
        str(out_path),
    ]
    subprocess.run(cmd, check=True)


def load_excluded_holdouts(path: Path) -> tuple[set[str], set[str]]:
    """Read held-out ``video_ids`` and ``speaker_ids`` from an eval snapshot or manifest JSON."""
    data = json.loads(path.read_text(encoding="utf-8"))
    vids = {str(v) for v in data.get("video_ids", []) if v}
    spks = {str(s) for s in data.get("speaker_ids", []) if s}
    for item in data.get("items", []):
        if item.get("video_id"):
            vids.add(str(item["video_id"]))
        if item.get("speaker_id"):
            spks.add(str(item["speaker_id"]))
    return vids, spks


def _passes_source_gate(row: ASRSegmentRow, cfg: ASRExportConfig) -> bool:
    if row.label_source not in cfg.sources:
        return False
    if not row.text.strip():
        return False
    dur = row.duration_sec
    if dur < cfg.min_duration_sec or dur > cfg.max_duration_sec:
        return False
    if row.label_source == "human_verified":
        return True
    if row.open_word_flags > 0:
        return False
    if row.avg_logprob is not None and row.avg_logprob < cfg.min_avg_logprob:
        return False
    if row.no_speech_prob is not None and row.no_speech_prob > cfg.max_no_speech:
        return False
    if row.label_source == "whisper_cohere_agree":
        if row.whisper_text is None or row.cohere_text is None:
            return False
        if not normalize_arabic(row.whisper_text) or not normalize_arabic(row.cohere_text):
            return False
        return normalized_wer(row.whisper_text, row.cohere_text) <= cfg.max_agreement_wer
    # cohere_relabel: opt-in source already passed confidence/flags/duration gates
    return True


def filter_train_candidates(
    candidates: Iterable[ASRSegmentRow],
    *,
    excluded_videos: set[str],
    excluded_speakers: set[str],
    config: ASRExportConfig,
) -> list[ASRSegmentRow]:
    """Filter training candidates by source gates, leakage rules, and optional max-hours cap."""
    config.validate()
    kept: list[ASRSegmentRow] = []
    seen_ids: set[str] = set()
    # Deterministic priority: human_verified before whisper_cohere_agree before cohere_relabel.
    priority = {src: idx for idx, src in enumerate(ALL_SOURCES)}
    ordered = sorted(
        candidates,
        key=lambda r: (priority.get(r.label_source, 99), r.video_id, r.segment_seq, r.id),
    )

    max_sec = None if config.max_hours is None else config.max_hours * 3600.0
    total_sec = 0.0
    for row in ordered:
        if row.id in seen_ids:
            continue
        if row.video_id in excluded_videos:
            continue
        if config.exclude_eval_speakers and row.speaker_id and row.speaker_id in excluded_speakers:
            continue
        if not _passes_source_gate(row, config):
            continue
        if max_sec is not None and total_sec + row.duration_sec > max_sec and kept:
            break
        seen_ids.add(row.id)
        kept.append(row)
        total_sec += row.duration_sec
    return kept


def assert_no_leakage(
    train_rows: Sequence[ASRSegmentRow],
    eval_rows: Sequence[ASRSegmentRow],
    *,
    excluded_videos: set[str] | None = None,
    excluded_speakers: set[str] | None = None,
    exclude_eval_speakers: bool = False,
) -> None:
    """Fail-closed leakage check across train and eval splits plus external holdout sets."""
    eval_vids = {r.video_id for r in eval_rows} | set(excluded_videos or ())
    train_vids = {r.video_id for r in train_rows}
    leaked_vids = sorted(train_vids & eval_vids)
    if leaked_vids:
        raise LeakageError(
            f"eval/train video leakage detected ({len(leaked_vids)} videos): {leaked_vids[:5]}"
        )
    if exclude_eval_speakers:
        eval_spks = {r.speaker_id for r in eval_rows if r.speaker_id} | set(excluded_speakers or ())
        train_spks = {r.speaker_id for r in train_rows if r.speaker_id}
        leaked_spks = sorted(train_spks & eval_spks)
        if leaked_spks:
            raise LeakageError(
                f"eval/train speaker leakage detected ({len(leaked_spks)} speakers): "
                f"{leaked_spks[:5]}"
            )


def _sha256_file(path: Path) -> str:
    h = hashlib.sha256()
    with path.open("rb") as f:
        for chunk in iter(lambda: f.read(1 << 20), b""):
            h.update(chunk)
    return h.hexdigest()


def _resolve_output_format(requested: str) -> str:
    has_pyarrow = importlib.util.find_spec("pyarrow") is not None
    if requested == "parquet":
        if not has_pyarrow:
            raise RuntimeError(
                "output_format='parquet' requires pyarrow; install pyarrow or use 'jsonl'/'auto'"
            )
        return "parquet"
    if requested == "jsonl":
        return "jsonl"
    return "parquet" if has_pyarrow else "jsonl"


def _write_shards(
    records: list[dict[str, Any]],
    *,
    data_dir: Path,
    split: str,
    shard_size: int,
    fmt: str,
) -> list[Path]:
    if not records:
        return []
    data_dir.mkdir(parents=True, exist_ok=True)
    chunks = [records[i : i + shard_size] for i in range(0, len(records), shard_size)]
    total = len(chunks)
    written: list[Path] = []
    pa = importlib.import_module("pyarrow") if fmt == "parquet" else None
    pq = importlib.import_module("pyarrow.parquet") if fmt == "parquet" else None

    for idx, chunk in enumerate(chunks):
        ext = "parquet" if fmt == "parquet" else "jsonl"
        shard_path = data_dir / f"{split}-{idx:05d}-of-{total:05d}.{ext}"
        if fmt == "parquet":
            assert pa is not None and pq is not None
            table = pa.Table.from_pylist(chunk)
            pq.write_table(table, shard_path)
        else:
            lines = [json.dumps(rec, ensure_ascii=False) for rec in chunk]
            shard_path.write_text("\n".join(lines) + "\n", encoding="utf-8")
        written.append(shard_path)
    return written


def export_asr_dataset(
    *,
    train_candidates: Sequence[ASRSegmentRow],
    eval_rows: Sequence[ASRSegmentRow],
    out_dir: Path,
    config: ASRExportConfig | None = None,
    excluded_videos: set[str] | None = None,
    excluded_speakers: set[str] | None = None,
    cutter: AudioCutter | None = None,
    skip_filtering: bool = False,
) -> ASRDatasetManifest:
    """Export filtered train + held-out eval ASR rows to ``out_dir`` with leakage verification.

    Set ``skip_filtering=True`` only in tests that wish to verify :func:`assert_no_leakage`
    rejects pre-assembled leaky splits before writing ``manifest.json``.
    """
    cfg = config or ASRExportConfig()
    cfg.validate()
    fmt = _resolve_output_format(cfg.output_format)

    all_excluded_vids = set(excluded_videos or ()) | {r.video_id for r in eval_rows}
    all_excluded_spks = set(excluded_speakers or ()) | {
        r.speaker_id for r in eval_rows if r.speaker_id
    }

    if skip_filtering:
        train_rows = list(train_candidates)
    else:
        train_rows = filter_train_candidates(
            train_candidates,
            excluded_videos=all_excluded_vids,
            excluded_speakers=all_excluded_spks,
            config=cfg,
        )

    # Hard fail-closed guard BEFORE touching output or writing manifest.json.
    assert_no_leakage(
        train_rows,
        eval_rows,
        excluded_videos=all_excluded_vids,
        excluded_speakers=all_excluded_spks,
        exclude_eval_speakers=cfg.exclude_eval_speakers,
    )

    out_dir.mkdir(parents=True, exist_ok=True)
    audio_dir = out_dir / "audio"
    data_dir = out_dir / "data"
    clip_fn = cutter or cut_audio_clip_ffmpeg

    emitted_files: dict[str, dict[str, Any]] = {}

    def _build_records(rows: Sequence[ASRSegmentRow], split_name: str) -> list[dict[str, Any]]:
        recs: list[dict[str, Any]] = []
        for row in rows:
            rel_audio = f"audio/{split_name}/{row.id}.{cfg.audio_format}"
            clip_path = audio_dir / split_name / f"{row.id}.{cfg.audio_format}"
            audio_entry: dict[str, Any] = {"path": rel_audio, "sampling_rate": 16000}
            if cfg.cut_audio:
                if not row.source_audio_path:
                    raise ValueError(
                        f"row {row.id!r} missing source_audio_path while cut_audio=True"
                    )
                clip_fn(
                    Path(row.source_audio_path),
                    clip_path,
                    row.start_sec,
                    row.end_sec,
                    cfg.audio_format,
                )
                if cfg.embed_audio and fmt == "parquet":
                    audio_entry["bytes"] = clip_path.read_bytes()
                emitted_files[rel_audio] = {
                    "sha256": _sha256_file(clip_path),
                    "size_bytes": clip_path.stat().st_size,
                }
            recs.append(
                {
                    "id": row.id,
                    "audio": audio_entry,
                    "text": row.text,
                    "original_text": row.original_text or row.text,
                    "duration_sec": round(row.duration_sec, 4),
                    "video_id": row.video_id,
                    "library_id": row.library_id,
                    "speaker_id": row.speaker_id,
                    "language": row.language,
                    "label_source": row.label_source,
                    "split": split_name,
                }
            )
        return recs

    train_records = _build_records(train_rows, "train")
    eval_records = _build_records(eval_rows, "eval")

    train_shards = _write_shards(
        train_records, data_dir=data_dir, split="train", shard_size=cfg.shard_size, fmt=fmt
    )
    eval_shards = _write_shards(
        eval_records, data_dir=data_dir, split="eval", shard_size=cfg.shard_size, fmt=fmt
    )
    for shard in [*train_shards, *eval_shards]:
        rel = shard.relative_to(out_dir).as_posix()
        emitted_files[rel] = {
            "sha256": _sha256_file(shard),
            "size_bytes": shard.stat().st_size,
        }

    # Hugging Face datasets-compatible dataset_info.json
    dataset_info = {
        "description": "Maktaba Arabic ASR training and held-out evaluation dataset",
        "format": fmt,
        "features": {
            "id": {"dtype": "string", "_type": "Value"},
            "audio": {"sampling_rate": 16000, "_type": "Audio"},
            "text": {"dtype": "string", "_type": "Value"},
            "original_text": {"dtype": "string", "_type": "Value"},
            "duration_sec": {"dtype": "float32", "_type": "Value"},
            "video_id": {"dtype": "string", "_type": "Value"},
            "library_id": {"dtype": "string", "_type": "Value"},
            "speaker_id": {"dtype": "string", "_type": "Value"},
            "language": {"dtype": "string", "_type": "Value"},
            "label_source": {"dtype": "string", "_type": "Value"},
            "split": {"dtype": "string", "_type": "Value"},
        },
        "splits": {
            "train": {
                "name": "train",
                "num_examples": len(train_records),
                "shards": [p.relative_to(out_dir).as_posix() for p in train_shards],
            },
            "eval": {
                "name": "eval",
                "num_examples": len(eval_records),
                "shards": [p.relative_to(out_dir).as_posix() for p in eval_shards],
            },
        },
    }
    info_path = out_dir / "dataset_info.json"
    info_path.write_text(
        json.dumps(dataset_info, ensure_ascii=False, indent=2) + "\n", encoding="utf-8"
    )
    emitted_files["dataset_info.json"] = {
        "sha256": _sha256_file(info_path),
        "size_bytes": info_path.stat().st_size,
    }

    hours_by_split = {
        "train": round(sum(r.duration_sec for r in train_rows) / 3600.0, 4),
        "eval": round(sum(r.duration_sec for r in eval_rows) / 3600.0, 4),
    }
    source_sec: dict[str, float] = defaultdict(float)
    for r in train_rows:
        source_sec[r.label_source] += r.duration_sec
    hours_by_source = {k: round(v / 3600.0, 4) for k, v in sorted(source_sec.items())}

    spk_counter: Counter[str] = Counter()
    for r in [*train_rows, *eval_rows]:
        if r.speaker_id:
            spk_counter[r.speaker_id] += 1

    manifest = ASRDatasetManifest(
        out_dir=out_dir,
        format=fmt,
        audio_format=cfg.audio_format,
        train_count=len(train_rows),
        eval_count=len(eval_rows),
        hours_by_split=hours_by_split,
        hours_by_source=hours_by_source,
        speaker_counts=dict(sorted(spk_counter.items())),
        eval_set_ids_excluded=cfg.eval_set_ids,
        excluded_video_count=len(all_excluded_vids),
        excluded_speaker_count=len(all_excluded_spks) if cfg.exclude_eval_speakers else 0,
        leakage_check_passed=True,
        files=dict(sorted(emitted_files.items())),
    )
    (out_dir / "manifest.json").write_text(
        json.dumps(manifest.as_dict(), ensure_ascii=False, indent=2) + "\n",
        encoding="utf-8",
    )
    return manifest
