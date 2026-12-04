"""Leakage-proof ASR training and evaluation dataset exporter (Epic 61, Story 61.05).

Exports 16 kHz mono audio clips plus normalized metadata into a Hugging Face
``datasets``-compatible directory (sharded Parquet with an explicit Arrow schema when
``pyarrow`` is installed, or JSONL shards otherwise) alongside a dataset card ``README.md``
with YAML feature declarations, ``dataset_info.json``, and a SHA-256-sealed ``manifest.json``.

Audio clips are cut and written **per shard** so ``--embed-audio`` never buffers the entire
dataset in memory.

Leakage guard (fail-closed)
---------------------------
An export requires at least one holdout source (``eval_rows``, ``excluded_videos``,
``excluded_speakers``, ``excluded_holdout_units``, or ``excluded_series``) unless
``allow_no_holdout=True`` (``--no-holdout``) is passed explicitly. When ``allow_no_holdout``
is used with no holdout source, the manifest records ``no_holdout=True`` and
``leakage_check_passed=False``.

Speaker / cross-video holdout exclusion (``exclude_eval_speakers=True``) is enabled by
default, checking video IDs, speaker IDs (both ``voiceprint_speaker_id`` and ``speaker_id``),
cross-video ``holdout_units``, and ``series_id``.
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

from .eval_sample import holdout_unit_for
from .metrics import edit_distance_ops, normalize_arabic

__all__ = [
    "ALL_SOURCES",
    "DEFAULT_FFMPEG_TIMEOUT_SEC",
    "DEFAULT_SOURCES",
    "ASRDatasetManifest",
    "ASRExportConfig",
    "ASRSegmentRow",
    "AudioCutter",
    "HoldoutSpec",
    "LeakageError",
    "assert_no_leakage",
    "compute_holdout_digest",
    "cut_audio_clip_ffmpeg",
    "export_asr_dataset",
    "filter_train_candidates",
    "load_excluded_holdouts",
    "load_holdout_spec",
    "normalized_wer",
]

DEFAULT_SOURCES: tuple[str, ...] = ("human_verified", "whisper_cohere_agree")
ALL_SOURCES: tuple[str, ...] = ("human_verified", "whisper_cohere_agree", "cohere_relabel")
DEFAULT_FFMPEG_TIMEOUT_SEC: float = 60.0


class LeakageError(RuntimeError):
    """Raised when a holdout source is missing or training overlaps any held-out entity."""


@dataclass(frozen=True, slots=True)
class HoldoutSpec:
    """Locked holdout identifiers loaded from an eval snapshot or manifest."""

    video_ids: frozenset[str] = frozenset()
    speaker_ids: frozenset[str] = frozenset()
    holdout_units: frozenset[str] = frozenset()
    series_ids: frozenset[str] = frozenset()
    eval_set_ids: tuple[str, ...] = ()

    @property
    def total_count(self) -> int:
        return (
            len(self.video_ids)
            + len(self.speaker_ids)
            + len(self.holdout_units)
            + len(self.series_ids)
        )

    @property
    def is_empty(self) -> bool:
        return self.total_count == 0


def compute_holdout_digest(
    *,
    video_ids: Iterable[str] = (),
    speaker_ids: Iterable[str] = (),
    holdout_units: Iterable[str] = (),
    series_ids: Iterable[str] = (),
) -> tuple[int, str]:
    """Return ``(total_unique_holdout_entries, canonical_sha256)`` for manifest auditing."""
    vids = sorted({str(v) for v in video_ids if v})
    spks = sorted({str(s) for s in speaker_ids if s})
    units = sorted({str(u) for u in holdout_units if u})
    series = sorted({str(sr) for sr in series_ids if sr})
    total = len(vids) + len(spks) + len(units) + len(series)
    canonical = json.dumps(
        {
            "videos": vids,
            "speakers": spks,
            "holdout_units": units,
            "series": series,
        },
        ensure_ascii=False,
        separators=(",", ":"),
        sort_keys=True,
    )
    return total, hashlib.sha256(canonical.encode("utf-8")).hexdigest()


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
    voiceprint_speaker_id: str | None = None
    channel_id: str | None = None
    series_id: str | None = None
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

    @property
    def holdout_unit(self) -> str:
        return holdout_unit_for(
            library_id=self.library_id,
            voiceprint_speaker_id=self.voiceprint_speaker_id,
            channel_id=self.channel_id,
        )

    def speaker_keys(self) -> set[str]:
        keys: set[str] = set()
        if self.speaker_id:
            keys.add(self.speaker_id)
        if self.voiceprint_speaker_id:
            keys.add(self.voiceprint_speaker_id)
        return keys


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
    exclude_eval_speakers: bool = True
    allow_no_holdout: bool = False
    seed: int = 42
    audio_format: str = "flac"  # "flac" | "wav"
    embed_audio: bool = False
    cut_audio: bool = True
    shard_size: int = 5000
    output_format: str = "auto"  # "auto" | "parquet" | "jsonl"
    eval_set_ids: tuple[str, ...] = ()
    ffmpeg_timeout_sec: float = DEFAULT_FFMPEG_TIMEOUT_SEC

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
        if self.ffmpeg_timeout_sec <= 0:
            raise ValueError("ffmpeg_timeout_sec must be > 0")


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
    excluded_holdout_unit_count: int
    excluded_series_count: int
    holdout_count: int
    holdout_sha256: str
    no_holdout: bool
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
            "excluded_holdout_unit_count": self.excluded_holdout_unit_count,
            "excluded_series_count": self.excluded_series_count,
            "holdout_count": self.holdout_count,
            "holdout_sha256": self.holdout_sha256,
            "no_holdout": self.no_holdout,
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
    *,
    timeout_sec: float = DEFAULT_FFMPEG_TIMEOUT_SEC,
) -> None:
    """Extract a 16 kHz mono 16-bit PCM clip via ``ffmpeg`` with a hard timeout."""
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
    subprocess.run(cmd, check=True, timeout=timeout_sec)


def load_holdout_spec(path: Path) -> HoldoutSpec:
    """Read held-out video/speaker/holdout_unit/series/eval_set IDs from a snapshot or manifest."""
    data = json.loads(path.read_text(encoding="utf-8"))
    vids = {str(v) for v in data.get("video_ids", []) if v}
    spks = {str(s) for s in data.get("speaker_ids", []) if s}
    units = {str(u) for u in data.get("holdout_units", []) if u}
    series = {str(sr) for sr in data.get("series_ids", []) if sr}
    eval_set_ids: list[str] = []
    if data.get("eval_set_id"):
        eval_set_ids.append(str(data["eval_set_id"]))
    for key in ("eval_set_ids", "eval_set_ids_excluded"):
        for eid in data.get(key, []) or []:
            if eid and str(eid) not in eval_set_ids:
                eval_set_ids.append(str(eid))
    cfg_block = data.get("config")
    if isinstance(cfg_block, dict):
        for u in cfg_block.get("holdout_units", []) or []:
            if u:
                units.add(str(u))
    for item in data.get("items", []):
        if item.get("video_id"):
            vids.add(str(item["video_id"]))
        if item.get("voiceprint_speaker_id"):
            spks.add(str(item["voiceprint_speaker_id"]))
        elif item.get("speaker_id"):
            spks.add(str(item["speaker_id"]))
        if item.get("series_id"):
            series.add(str(item["series_id"]))
    return HoldoutSpec(
        video_ids=frozenset(vids),
        speaker_ids=frozenset(spks),
        holdout_units=frozenset(units),
        series_ids=frozenset(series),
        eval_set_ids=tuple(eval_set_ids),
    )


def load_excluded_holdouts(path: Path) -> tuple[set[str], set[str]]:
    """Read held-out ``video_ids`` and ``speaker_ids`` from an eval snapshot or manifest JSON."""
    spec = load_holdout_spec(path)
    return set(spec.video_ids), set(spec.speaker_ids)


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


def _sample_sort_key(seed: int, row: ASRSegmentRow, priority: Mapping[str, int]) -> tuple[Any, ...]:
    """Deterministic seeded hash order within each label_source tier (unbiased by video_id)."""
    vid_hash = hashlib.md5(f"{seed}:{row.video_id}".encode()).hexdigest()  # noqa: S324
    seg_hash = hashlib.md5(f"{seed}:{row.video_id}:{row.segment_seq}:{row.id}".encode()).hexdigest()  # noqa: S324
    return (priority.get(row.label_source, 99), vid_hash, seg_hash, row.video_id, row.segment_seq)


def filter_train_candidates(
    candidates: Iterable[ASRSegmentRow],
    *,
    excluded_videos: set[str],
    excluded_speakers: set[str],
    excluded_holdout_units: set[str] | None = None,
    excluded_series: set[str] | None = None,
    config: ASRExportConfig,
) -> list[ASRSegmentRow]:
    """Filter training candidates by source gates, leakage rules, and max-hours sampling."""
    config.validate()
    kept: list[ASRSegmentRow] = []
    seen_ids: set[str] = set()
    excl_units = excluded_holdout_units or set()
    excl_series = excluded_series or set()

    # Priority: human_verified before whisper_cohere_agree before cohere_relabel.
    # Within each tier, sample by deterministic seeded hash of video_id so --max-hours
    # never biases toward alphabetically early video IDs.
    priority = {src: idx for idx, src in enumerate(ALL_SOURCES)}
    ordered = sorted(candidates, key=lambda r: _sample_sort_key(config.seed, r, priority))

    max_sec = None if config.max_hours is None else config.max_hours * 3600.0
    total_sec = 0.0
    for row in ordered:
        if row.id in seen_ids:
            continue
        if row.video_id in excluded_videos:
            continue
        if excl_series and row.series_id and row.series_id in excl_series:
            continue
        if config.exclude_eval_speakers:
            if row.speaker_keys() & excluded_speakers:
                continue
            if excl_units and row.holdout_unit in excl_units:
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
    excluded_holdout_units: set[str] | None = None,
    excluded_series: set[str] | None = None,
    exclude_eval_speakers: bool = True,
) -> None:
    """Fail-closed leakage check across train and eval splits plus external holdout sets."""
    eval_vids = {r.video_id for r in eval_rows} | set(excluded_videos or ())
    train_vids = {r.video_id for r in train_rows}
    leaked_vids = sorted(train_vids & eval_vids)
    if leaked_vids:
        raise LeakageError(
            f"eval/train video leakage detected ({len(leaked_vids)} videos): {leaked_vids[:5]}"
        )

    eval_series = {r.series_id for r in eval_rows if r.series_id} | set(excluded_series or ())
    if eval_series:
        train_series = {r.series_id for r in train_rows if r.series_id}
        leaked_series = sorted(train_series & eval_series)
        if leaked_series:
            raise LeakageError(
                f"eval/train series leakage detected ({len(leaked_series)} series): "
                f"{leaked_series[:5]}"
            )

    if exclude_eval_speakers:
        eval_spks: set[str] = set(excluded_speakers or ())
        for r in eval_rows:
            eval_spks.update(r.speaker_keys())
        train_spks: set[str] = set()
        for r in train_rows:
            train_spks.update(r.speaker_keys())
        leaked_spks = sorted(train_spks & eval_spks)
        if leaked_spks:
            raise LeakageError(
                f"eval/train speaker leakage detected ({len(leaked_spks)} speakers): "
                f"{leaked_spks[:5]}"
            )

        excl_units = set(excluded_holdout_units or ())
        if excl_units:
            train_units = {r.holdout_unit for r in train_rows}
            leaked_units = sorted(train_units & excl_units)
            if leaked_units:
                raise LeakageError(
                    f"eval/train holdout-unit leakage detected ({len(leaked_units)} units): "
                    f"{leaked_units[:5]}"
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


def _asr_parquet_schema(pa: Any) -> Any:
    """Explicit Arrow schema so cross-shard columns (e.g. all-None speaker_id) never clash."""
    audio_struct = pa.struct(
        [
            pa.field("bytes", pa.binary(), nullable=True),
            pa.field("path", pa.string(), nullable=True),
        ]
    )
    return pa.schema(
        [
            pa.field("id", pa.string(), nullable=False),
            pa.field("audio", audio_struct, nullable=False),
            pa.field("text", pa.string(), nullable=False),
            pa.field("original_text", pa.string(), nullable=False),
            pa.field("duration_sec", pa.float32(), nullable=False),
            pa.field("video_id", pa.string(), nullable=False),
            pa.field("library_id", pa.string(), nullable=False),
            pa.field("speaker_id", pa.string(), nullable=True),
            pa.field("voiceprint_speaker_id", pa.string(), nullable=True),
            pa.field("channel_id", pa.string(), nullable=True),
            pa.field("series_id", pa.string(), nullable=True),
            pa.field("language", pa.string(), nullable=False),
            pa.field("label_source", pa.string(), nullable=False),
            pa.field("split", pa.string(), nullable=False),
        ]
    )


def _render_dataset_readme(
    *,
    fmt: str,
    train_shards: Sequence[Path],
    eval_shards: Sequence[Path],
    out_dir: Path,
) -> str:
    """Render HF dataset card README.md with YAML feature declarations & split data_files."""
    data_files_lines: list[str] = []
    if train_shards:
        data_files_lines.append("      - split: train")
        data_files_lines.append(
            f"        path: data/train-*.{'parquet' if fmt == 'parquet' else 'jsonl'}"
        )
    if eval_shards:
        data_files_lines.append("      - split: eval")
        data_files_lines.append(
            f"        path: data/eval-*.{'parquet' if fmt == 'parquet' else 'jsonl'}"
        )
    data_files_yaml = "\n".join(data_files_lines) if data_files_lines else "      []"
    return (
        "---\n"
        "dataset_info:\n"
        "  features:\n"
        "    - name: id\n"
        "      dtype: string\n"
        "    - name: audio\n"
        "      audio:\n"
        "        sampling_rate: 16000\n"
        "    - name: text\n"
        "      dtype: string\n"
        "    - name: original_text\n"
        "      dtype: string\n"
        "    - name: duration_sec\n"
        "      dtype: float32\n"
        "    - name: video_id\n"
        "      dtype: string\n"
        "    - name: library_id\n"
        "      dtype: string\n"
        "    - name: speaker_id\n"
        "      dtype: string\n"
        "    - name: voiceprint_speaker_id\n"
        "      dtype: string\n"
        "    - name: channel_id\n"
        "      dtype: string\n"
        "    - name: series_id\n"
        "      dtype: string\n"
        "    - name: language\n"
        "      dtype: string\n"
        "    - name: label_source\n"
        "      dtype: string\n"
        "    - name: split\n"
        "      dtype: string\n"
        "configs:\n"
        "  - config_name: default\n"
        "    data_files:\n"
        f"{data_files_yaml}\n"
        "---\n\n"
        "# Maktaba Arabic ASR Dataset\n\n"
        f"Exported from Maktaba (`{out_dir.name}`) in `{fmt}` format.\n"
    )


def export_asr_dataset(
    *,
    train_candidates: Sequence[ASRSegmentRow],
    eval_rows: Sequence[ASRSegmentRow],
    out_dir: Path,
    config: ASRExportConfig | None = None,
    excluded_videos: set[str] | None = None,
    excluded_speakers: set[str] | None = None,
    excluded_holdout_units: set[str] | None = None,
    excluded_series: set[str] | None = None,
    cutter: AudioCutter | None = None,
    skip_filtering: bool = False,
) -> ASRDatasetManifest:
    """Export filtered train + held-out eval ASR rows to ``out_dir`` with leakage verification.

    Cuts audio and writes shards incrementally (one shard in memory at a time) so
    ``embed_audio=True`` stays bounded in memory even on 1000-hour exports.

    Set ``skip_filtering=True`` only in tests that wish to verify :func:`assert_no_leakage`
    rejects pre-assembled leaky splits before writing ``manifest.json``.
    """
    cfg = config or ASRExportConfig()
    cfg.validate()
    fmt = _resolve_output_format(cfg.output_format)

    all_excluded_vids = set(excluded_videos or ()) | {r.video_id for r in eval_rows}
    all_excluded_spks: set[str] = set(excluded_speakers or ())
    for r in eval_rows:
        all_excluded_spks.update(r.speaker_keys())
    all_excluded_units = set(excluded_holdout_units or ())
    all_excluded_series = set(excluded_series or ()) | {
        r.series_id for r in eval_rows if r.series_id
    }

    holdout_count, holdout_sha256 = compute_holdout_digest(
        video_ids=all_excluded_vids,
        speaker_ids=all_excluded_spks if cfg.exclude_eval_speakers else (),
        holdout_units=all_excluded_units if cfg.exclude_eval_speakers else (),
        series_ids=all_excluded_series,
    )
    no_holdout = holdout_count == 0
    if no_holdout and not cfg.allow_no_holdout:
        raise LeakageError(
            "no holdout source provided: supply --eval-jsonl or --exclude-manifest, "
            "or pass --no-holdout explicitly"
        )

    if skip_filtering:
        train_rows = list(train_candidates)
    else:
        train_rows = filter_train_candidates(
            train_candidates,
            excluded_videos=all_excluded_vids,
            excluded_speakers=all_excluded_spks,
            excluded_holdout_units=all_excluded_units,
            excluded_series=all_excluded_series,
            config=cfg,
        )

    # Hard fail-closed guard BEFORE touching output or writing manifest.json.
    assert_no_leakage(
        train_rows,
        eval_rows,
        excluded_videos=excluded_videos,
        excluded_speakers=excluded_speakers,
        excluded_holdout_units=excluded_holdout_units,
        excluded_series=excluded_series,
        exclude_eval_speakers=cfg.exclude_eval_speakers,
    )

    out_dir = out_dir.resolve()
    out_dir.mkdir(parents=True, exist_ok=True)
    audio_dir = out_dir / "audio"
    data_dir = out_dir / "data"

    def _default_cutter(src: Path, dst: Path, start: float, end: float, afmt: str) -> None:
        cut_audio_clip_ffmpeg(src, dst, start, end, afmt, timeout_sec=cfg.ffmpeg_timeout_sec)

    clip_fn: AudioCutter = cutter or _default_cutter
    emitted_files: dict[str, dict[str, Any]] = {}

    pa = importlib.import_module("pyarrow") if fmt == "parquet" else None
    pq = importlib.import_module("pyarrow.parquet") if fmt == "parquet" else None
    pa_schema = _asr_parquet_schema(pa) if pa is not None else None

    def _emit_split_shards(rows: Sequence[ASRSegmentRow], split_name: str) -> list[Path]:
        if not rows:
            return []
        data_dir.mkdir(parents=True, exist_ok=True)
        chunks = [rows[i : i + cfg.shard_size] for i in range(0, len(rows), cfg.shard_size)]
        total = len(chunks)
        ext = "parquet" if fmt == "parquet" else "jsonl"
        written: list[Path] = []

        for idx, chunk in enumerate(chunks):
            shard_records: list[dict[str, Any]] = []
            for row in chunk:
                rel_audio = f"audio/{split_name}/{row.id}.{cfg.audio_format}"
                clip_path = (audio_dir / split_name / f"{row.id}.{cfg.audio_format}").resolve()
                audio_bytes: bytes | None = None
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
                        audio_bytes = clip_path.read_bytes()
                    emitted_files[rel_audio] = {
                        "sha256": _sha256_file(clip_path),
                        "size_bytes": clip_path.stat().st_size,
                    }

                if fmt == "parquet":
                    audio_entry: dict[str, Any] = {
                        "bytes": audio_bytes,
                        "path": str(clip_path),
                    }
                else:
                    audio_entry = {"path": str(clip_path), "sampling_rate": 16000}

                shard_records.append(
                    {
                        "id": row.id,
                        "audio": audio_entry,
                        "text": row.text,
                        "original_text": row.original_text or row.text,
                        "duration_sec": round(row.duration_sec, 4),
                        "video_id": row.video_id,
                        "library_id": row.library_id,
                        "speaker_id": row.speaker_id,
                        "voiceprint_speaker_id": row.voiceprint_speaker_id,
                        "channel_id": row.channel_id,
                        "series_id": row.series_id,
                        "language": row.language,
                        "label_source": row.label_source,
                        "split": split_name,
                    }
                )

            shard_path = data_dir / f"{split_name}-{idx:05d}-of-{total:05d}.{ext}"
            if fmt == "parquet":
                assert pa is not None and pq is not None and pa_schema is not None
                table = pa.Table.from_pylist(shard_records, schema=pa_schema)
                pq.write_table(table, shard_path)
            else:
                lines = [json.dumps(rec, ensure_ascii=False) for rec in shard_records]
                shard_path.write_text("\n".join(lines) + "\n", encoding="utf-8")

            rel = shard_path.relative_to(out_dir).as_posix()
            emitted_files[rel] = {
                "sha256": _sha256_file(shard_path),
                "size_bytes": shard_path.stat().st_size,
            }
            written.append(shard_path)
            # Explicitly drop shard_records before cutting the next shard to bound memory.
            del shard_records
        return written

    train_shards = _emit_split_shards(train_rows, "train")
    eval_shards = _emit_split_shards(eval_rows, "eval")

    # Hugging Face datasets card README.md with YAML feature declarations & split data_files
    readme_path = out_dir / "README.md"
    readme_path.write_text(
        _render_dataset_readme(
            fmt=fmt, train_shards=train_shards, eval_shards=eval_shards, out_dir=out_dir
        ),
        encoding="utf-8",
    )
    emitted_files["README.md"] = {
        "sha256": _sha256_file(readme_path),
        "size_bytes": readme_path.stat().st_size,
    }

    # Supplementary dataset_info.json for local tooling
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
            "voiceprint_speaker_id": {"dtype": "string", "_type": "Value"},
            "channel_id": {"dtype": "string", "_type": "Value"},
            "series_id": {"dtype": "string", "_type": "Value"},
            "language": {"dtype": "string", "_type": "Value"},
            "label_source": {"dtype": "string", "_type": "Value"},
            "split": {"dtype": "string", "_type": "Value"},
        },
        "splits": {
            "train": {
                "name": "train",
                "num_examples": len(train_rows),
                "shards": [p.relative_to(out_dir).as_posix() for p in train_shards],
            },
            "eval": {
                "name": "eval",
                "num_examples": len(eval_rows),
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
        key = r.voiceprint_speaker_id or r.speaker_id
        if key:
            spk_counter[key] += 1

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
        excluded_holdout_unit_count=len(all_excluded_units) if cfg.exclude_eval_speakers else 0,
        excluded_series_count=len(all_excluded_series),
        holdout_count=holdout_count,
        holdout_sha256=holdout_sha256,
        no_holdout=no_holdout,
        leakage_check_passed=not no_holdout,
        files=dict(sorted(emitted_files.items())),
    )
    (out_dir / "manifest.json").write_text(
        json.dumps(manifest.as_dict(), ensure_ascii=False, indent=2) + "\n",
        encoding="utf-8",
    )
    return manifest
