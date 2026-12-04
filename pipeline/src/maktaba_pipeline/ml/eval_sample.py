"""Stratified held-out eval set sampler (Epic 61, story 61.04).

Selects a balanced 3–5 hour held-out Arabic evaluation set across cross-video strata so no
single prolific speaker or library dominates evaluation.

Cross-video stratum & holdout unit
----------------------------------
In Maktaba's schema (migration 0035), default ``speakers`` rows are scoped per video
(``UNIQUE (video_id, name)``), so an arbitrary ``speaker_id`` does not identify the same
person across videos. Only voiceprint-matched / library-scoped speakers (migration 0048:
``voiceprint IS NOT NULL`` or ``library_id IS NOT NULL AND video_id IS NULL``) are stable
across videos.

Each candidate's cross-video stratum and holdout unit is therefore defined in priority
order as:

1. ``voiceprint:<voiceprint_speaker_id>`` when a voiceprint-matched / library-scoped
   speaker identity is present;
2. ``channel:<channel_id>`` when a channel identity is present on the video;
3. ``library:<library_id>`` otherwise.

When ``speaker_disjoint=True`` is enabled, both ``speaker_ids`` (cross-video voiceprint
speaker UUIDs) and ``holdout_units`` (all chosen ``voiceprint:`` / ``channel:`` /
``library:`` keys) are recorded so downstream exporters exclude the entire holdout unit.

Two-pass DB sampling
--------------------
Against a large home database (53M+ ``transcript_segments``, 148k+ ``videos``), loading all
active segments into memory would exhaust RAM and hold a long snapshot. :func:`sample_from_db`
runs in two passes:

1. Pass 1 reads per-video metadata from ``transcripts JOIN videos`` (~148k rows) without
   touching ``transcript_segments`` or ``segment_speakers``, computes per-stratum quotas
   over channel/library strata, and orders videos within each stratum by
   ``md5(f"{seed}:{video_id}")``.
2. Pass 2 fetches eligible ``transcript_segments`` and cross-video voiceprint speakers
   only for the chosen videos in small batches (default 50 videos per query), stopping
   each stratum as soon as its quota is met.
"""

from __future__ import annotations

import hashlib
import json
import math
import random
from collections import defaultdict
from collections.abc import Mapping, Sequence
from dataclasses import dataclass
from typing import Any
from uuid import uuid4

from ..engine.sql import dumps, uid
from ..word_review.db import array_param

__all__ = [
    "CandidateSegment",
    "SampleConfig",
    "SampledEvalSet",
    "VideoCandidate",
    "compute_stratum_quotas",
    "holdout_unit_for",
    "persist_eval_set",
    "sample_from_db",
    "sample_stratified",
    "video_sort_key",
]


def holdout_unit_for(
    *,
    library_id: str,
    voiceprint_speaker_id: str | None = None,
    channel_id: str | None = None,
) -> str:
    """Return the cross-video stable stratum/holdout unit for a video or segment."""
    if voiceprint_speaker_id:
        return f"voiceprint:{voiceprint_speaker_id}"
    if channel_id:
        return f"channel:{channel_id}"
    return f"library:{library_id}"


def video_sort_key(seed: int, video_id: str) -> tuple[str, str]:
    """Deterministic seeded hash order ``md5(seed||video_id)`` independent of other strata."""
    digest = hashlib.md5(f"{seed}:{video_id}".encode()).hexdigest()  # noqa: S324
    return (digest, video_id)


def _segment_rng(seed: int, stratum: str, video_id: str) -> random.Random:
    """Per-(stratum, video) RNG so adding/removing strata never perturbs other strata."""
    digest = hashlib.sha256(f"{seed}:{stratum}:{video_id}".encode()).digest()
    return random.Random(int.from_bytes(digest[:8], "big"))


def _parse_json_obj(raw: Any) -> dict[str, Any]:
    if isinstance(raw, dict):
        return raw
    if isinstance(raw, str) and raw.strip():
        try:
            parsed = json.loads(raw)
        except ValueError:
            return {}
        if isinstance(parsed, dict):
            return parsed
    return {}


def _extract_no_speech(meta_raw: Any) -> float:
    meta = _parse_json_obj(meta_raw)
    val = meta.get("no_speech")
    if val is None:
        val = meta.get("no_speech_prob")
    if val is None:
        return 0.0
    try:
        return float(val)
    except (TypeError, ValueError):
        return 0.0


def _extract_channel_id(meta_raw: Any) -> str | None:
    meta = _parse_json_obj(meta_raw)
    val = meta.get("channel_id")
    if isinstance(val, str) and val.strip():
        return val.strip()
    return None


@dataclass(frozen=True, slots=True)
class CandidateSegment:
    video_id: str
    transcript_id: str
    segment_seq: int
    start_sec: float
    end_sec: float
    library_id: str
    text: str
    speaker_id: str | None = None
    voiceprint_speaker_id: str | None = None
    channel_id: str | None = None
    no_speech_prob: float = 0.0
    language: str = "ar"

    @property
    def duration_sec(self) -> float:
        return max(0.0, self.end_sec - self.start_sec)

    @property
    def stratum(self) -> str:
        """Cross-video stable stratum/holdout unit (voiceprint -> channel -> library)."""
        return holdout_unit_for(
            library_id=self.library_id,
            voiceprint_speaker_id=self.voiceprint_speaker_id,
            channel_id=self.channel_id,
        )

    @property
    def holdout_unit(self) -> str:
        return self.stratum


@dataclass(frozen=True, slots=True)
class VideoCandidate:
    """Pass-1 per-video summary used for bounded-memory DB sampling."""

    video_id: str
    transcript_id: str
    library_id: str
    estimated_sec: float
    voiceprint_speaker_id: str | None = None
    channel_id: str | None = None

    @property
    def stratum(self) -> str:
        return holdout_unit_for(
            library_id=self.library_id,
            voiceprint_speaker_id=self.voiceprint_speaker_id,
            channel_id=self.channel_id,
        )


@dataclass(frozen=True, slots=True)
class SampleConfig:
    target_hours: float = 4.0
    min_sec: float = 3.0
    max_sec: float = 25.0
    max_no_speech: float = 0.5
    max_per_stratum_share: float = 0.15
    max_segments_per_video: int = 12
    seed: int = 42
    speaker_disjoint: bool = False
    language: str = "ar"


@dataclass(frozen=True, slots=True)
class SampledEvalSet:
    items: tuple[CandidateSegment, ...]
    video_ids: tuple[str, ...]
    speaker_ids: tuple[str, ...]
    holdout_units: tuple[str, ...]
    total_sec: float
    per_stratum_sec: dict[str, float]
    config: SampleConfig

    def as_dict(self) -> dict[str, Any]:
        return {
            "total_items": len(self.items),
            "total_sec": round(self.total_sec, 2),
            "total_hours": round(self.total_sec / 3600.0, 4),
            "video_ids": list(self.video_ids),
            "speaker_ids": list(self.speaker_ids),
            "holdout_units": list(self.holdout_units),
            "per_stratum_sec": {k: round(v, 2) for k, v in sorted(self.per_stratum_sec.items())},
            "config": {
                "target_hours": self.config.target_hours,
                "min_sec": self.config.min_sec,
                "max_sec": self.config.max_sec,
                "max_no_speech": self.config.max_no_speech,
                "max_per_stratum_share": self.config.max_per_stratum_share,
                "max_segments_per_video": self.config.max_segments_per_video,
                "seed": self.config.seed,
                "speaker_disjoint": self.config.speaker_disjoint,
                "language": self.config.language,
                "holdout_units": list(self.holdout_units),
            },
            "items": [
                {
                    "video_id": s.video_id,
                    "transcript_id": s.transcript_id,
                    "segment_seq": s.segment_seq,
                    "start_sec": s.start_sec,
                    "end_sec": s.end_sec,
                    "library_id": s.library_id,
                    "speaker_id": s.speaker_id,
                    "voiceprint_speaker_id": s.voiceprint_speaker_id,
                    "channel_id": s.channel_id,
                    "stratum": s.stratum,
                    "holdout_unit": s.holdout_unit,
                    "no_speech_prob": s.no_speech_prob,
                    "original_text": s.text,
                    "language": s.language,
                }
                for s in self.items
            ],
        }


def compute_stratum_quotas(
    avail_by_stratum: Mapping[str, float],
    cfg: SampleConfig,
) -> dict[str, float]:
    """Compute per-stratum target seconds weighted by ``sqrt(avail)`` with share cap."""
    strata = sorted(avail_by_stratum.keys())
    if not strata:
        return {}
    target_sec = max(1.0, cfg.target_hours * 3600.0)
    raw_weights = {st: math.sqrt(max(avail_by_stratum[st], 1.0)) for st in strata}
    total_w = sum(raw_weights.values())
    cap_sec = target_sec * cfg.max_per_stratum_share
    if len(strata) * cap_sec < target_sec:
        cap_sec = target_sec / len(strata)

    quotas = {st: min(cap_sec, target_sec * (raw_weights[st] / total_w)) for st in strata}
    remaining = target_sec - sum(quotas.values())
    if remaining > 1.0:
        for _ in range(4):
            growable = [
                st for st in strata if quotas[st] < min(cap_sec, avail_by_stratum[st]) - 1.0
            ]
            if not growable or remaining <= 1.0:
                break
            share = remaining / len(growable)
            for st in growable:
                room = min(cap_sec, avail_by_stratum[st]) - quotas[st]
                add = min(room, share)
                quotas[st] += add
                remaining -= add
    return quotas


def _build_sampled_result(
    chosen: list[CandidateSegment],
    per_stratum_sec: dict[str, float],
    cfg: SampleConfig,
) -> SampledEvalSet:
    chosen.sort(key=lambda s: (s.video_id, s.segment_seq))
    video_ids = tuple(sorted({s.video_id for s in chosen}))
    if cfg.speaker_disjoint:
        speaker_ids = tuple(
            sorted({s.voiceprint_speaker_id for s in chosen if s.voiceprint_speaker_id})
        )
        holdout_units = tuple(sorted({s.holdout_unit for s in chosen}))
    else:
        speaker_ids = ()
        holdout_units = ()
    total_sec = sum(s.duration_sec for s in chosen)
    return SampledEvalSet(
        items=tuple(chosen),
        video_ids=video_ids,
        speaker_ids=speaker_ids,
        holdout_units=holdout_units,
        total_sec=total_sec,
        per_stratum_sec=per_stratum_sec,
        config=cfg,
    )


def sample_stratified(
    candidates: Sequence[CandidateSegment],
    config: SampleConfig | None = None,
) -> SampledEvalSet:
    """Deterministically sample a stratified eval set up to ``config.target_hours``.

    Each stratum orders videos by ``md5(f"{seed}:{video_id}")`` and shuffles segments within
    each video using an independent per-(stratum, video) seeded RNG, so adding or removing
    another stratum never perturbs selection order within existing strata.
    """
    cfg = config or SampleConfig()

    by_stratum: dict[str, dict[str, list[CandidateSegment]]] = defaultdict(
        lambda: defaultdict(list)
    )
    for seg in candidates:
        dur = seg.duration_sec
        if dur < cfg.min_sec or dur > cfg.max_sec:
            continue
        if seg.no_speech_prob > cfg.max_no_speech:
            continue
        if not seg.text or not seg.text.strip():
            continue
        by_stratum[seg.stratum][seg.video_id].append(seg)

    if not by_stratum:
        return SampledEvalSet(
            items=(),
            video_ids=(),
            speaker_ids=(),
            holdout_units=(),
            total_sec=0.0,
            per_stratum_sec={},
            config=cfg,
        )

    strata = sorted(by_stratum.keys())
    avail = {
        st: sum(s.duration_sec for segs in by_stratum[st].values() for s in segs) for st in strata
    }
    quotas = compute_stratum_quotas(avail, cfg)

    chosen: list[CandidateSegment] = []
    per_stratum_sec: dict[str, float] = {}

    for st in strata:
        vids = sorted(by_stratum[st].keys(), key=lambda v: video_sort_key(cfg.seed, v))
        acc = 0.0
        quota = quotas[st]
        for vid in vids:
            if acc >= quota:
                break
            segs = sorted(by_stratum[st][vid], key=lambda x: x.segment_seq)
            _segment_rng(cfg.seed, st, vid).shuffle(segs)
            for seg in segs[: cfg.max_segments_per_video]:
                if acc >= quota:
                    break
                chosen.append(seg)
                acc += seg.duration_sec
        if acc > 0:
            per_stratum_sec[st] = acc

    return _build_sampled_result(chosen, per_stratum_sec, cfg)


async def _has_voiceprint_speakers(db: Any) -> bool:
    """Fast O(1) check whether any cross-video voiceprint/library speakers exist."""
    row = await db.fetchrow(
        "SELECT 1 FROM speakers"
        " WHERE voiceprint IS NOT NULL"
        "    OR (library_id IS NOT NULL AND video_id IS NULL)"
        " LIMIT 1"
    )
    return row is not None


async def _load_voiceprint_speakers_by_transcript(
    db: Any,
    transcript_ids: Sequence[str],
) -> dict[str, str]:
    """Return deterministic primary cross-video voiceprint speaker for a bounded batch
    of chosen pass-2 transcripts.

    Always restricted to ``transcript_ids`` so the query stays O(batch_size) and never
    scans or GROUP BYs all ``segment_speakers × transcript_segments`` in the database.
    """
    if not transcript_ids:
        return {}
    is_sqlite = getattr(db, "dialect", "postgres") == "sqlite"
    if is_sqlite:
        placeholders = ", ".join(f"${i + 1}" for i in range(len(transcript_ids)))
        params: list[Any] = [uid(tid) for tid in transcript_ids]
        in_clause = f"s.transcript_id IN ({placeholders})"
    else:
        params = [array_param(db, [str(tid) for tid in transcript_ids])]
        in_clause = "s.transcript_id = ANY($1::uuid[])"

    rows = await db.fetch(
        "SELECT s.transcript_id, ss.speaker_id, COUNT(*) AS seg_count"
        " FROM transcript_segments s"
        " JOIN segment_speakers ss ON ss.segment_id = s.id"
        " JOIN speakers sp ON sp.id = ss.speaker_id"
        f" WHERE {in_clause}"
        "   AND (sp.voiceprint IS NOT NULL"
        "        OR (sp.library_id IS NOT NULL AND sp.video_id IS NULL))"
        " GROUP BY s.transcript_id, ss.speaker_id"
        " ORDER BY s.transcript_id ASC, seg_count DESC, ss.speaker_id ASC",
        *params,
    )
    primary: dict[str, str] = {}
    for r in rows:
        tid = str(r["transcript_id"])
        if tid not in primary:
            primary[tid] = str(r["speaker_id"])
    return primary


async def _fetch_segments_for_batch(
    db: Any,
    transcript_ids: Sequence[str],
    cfg: SampleConfig,
) -> dict[str, list[CandidateSegment]]:
    """Fetch eligible segments for a bounded batch of active transcripts."""
    if not transcript_ids:
        return {}
    is_sqlite = getattr(db, "dialect", "postgres") == "sqlite"
    if is_sqlite:
        placeholders = ", ".join(f"${i + 1}" for i in range(len(transcript_ids)))
        p_min = f"${len(transcript_ids) + 1}"
        p_max = f"${len(transcript_ids) + 2}"
        params: list[Any] = [uid(tid) for tid in transcript_ids] + [cfg.min_sec, cfg.max_sec]
        in_clause = f"s.transcript_id IN ({placeholders})"
    else:
        p_min = "$2"
        p_max = "$3"
        params = [array_param(db, [str(tid) for tid in transcript_ids]), cfg.min_sec, cfg.max_sec]
        in_clause = "s.transcript_id = ANY($1::uuid[])"

    sql = (
        "SELECT t.video_id, t.id AS transcript_id, s.seq, s.start_sec, s.end_sec,"
        " v.library_id, s.text, COALESCE(t.language, 'ar') AS language,"
        " s.metadata AS segment_metadata, v.metadata AS video_metadata,"
        " (SELECT ss.speaker_id FROM segment_speakers ss"
        "   WHERE ss.segment_id = s.id"
        "   ORDER BY COALESCE(ss.confidence, 0.0) DESC, ss.speaker_id ASC"
        "   LIMIT 1) AS speaker_id,"
        " (SELECT ss.speaker_id FROM segment_speakers ss"
        "   JOIN speakers sp ON sp.id = ss.speaker_id"
        "   WHERE ss.segment_id = s.id"
        "     AND (sp.voiceprint IS NOT NULL"
        "          OR (sp.library_id IS NOT NULL AND sp.video_id IS NULL))"
        "   ORDER BY COALESCE(ss.confidence, 0.0) DESC, ss.speaker_id ASC"
        "   LIMIT 1) AS voiceprint_speaker_id"
        " FROM transcript_segments s"
        " JOIN transcripts t ON t.id = s.transcript_id"
        " JOIN videos v ON v.id = t.video_id"
        f" WHERE {in_clause}"
        f"   AND (s.end_sec - s.start_sec) >= {p_min}"
        f"   AND (s.end_sec - s.start_sec) <= {p_max}"
        "   AND length(trim(s.text)) > 0"
        " ORDER BY t.video_id ASC, s.seq ASC"
    )
    rows = await db.fetch(sql, *params)
    by_video: dict[str, list[CandidateSegment]] = defaultdict(list)
    for r in rows:
        no_speech = _extract_no_speech(r["segment_metadata"])
        if no_speech > cfg.max_no_speech:
            continue
        text = str(r["text"] or "")
        if not text.strip():
            continue
        seg = CandidateSegment(
            video_id=str(r["video_id"]),
            transcript_id=str(r["transcript_id"]),
            segment_seq=int(r["seq"]),
            start_sec=float(r["start_sec"]),
            end_sec=float(r["end_sec"]),
            library_id=str(r["library_id"]),
            text=text,
            speaker_id=str(r["speaker_id"]) if r["speaker_id"] else None,
            voiceprint_speaker_id=(
                str(r["voiceprint_speaker_id"]) if r["voiceprint_speaker_id"] else None
            ),
            channel_id=_extract_channel_id(r["video_metadata"]),
            no_speech_prob=no_speech,
            language=str(r["language"]),
        )
        by_video[seg.video_id].append(seg)
    return by_video


async def sample_from_db(
    db: Any,
    config: SampleConfig | None = None,
    *,
    batch_size: int = 50,
) -> SampledEvalSet:
    """Two-pass bounded-memory stratified sampler against PostgreSQL or SQLite.

    Pass 1 loads per-video metadata from ``transcripts JOIN videos`` (~148k rows) without
    scanning ``transcript_segments``, orders videos per stratum by ``md5(seed||video_id)``,
    and computes per-stratum quotas. Pass 2 fetches eligible segments only for chosen
    videos in batches of ``batch_size``.
    """
    cfg = config or SampleConfig()
    eff_batch = max(1, int(batch_size))

    video_rows = await db.fetch(
        "SELECT t.video_id, t.id AS transcript_id, v.library_id,"
        " COALESCE(v.duration_sec, 0.0) AS duration_sec,"
        " v.metadata AS video_metadata"
        " FROM transcripts t"
        " JOIN videos v ON v.id = t.video_id"
        " WHERE t.is_active AND COALESCE(t.language, 'ar') = $1"
        "   AND v.deleted_at IS NULL"
        " ORDER BY t.video_id ASC, t.id ASC",
        cfg.language,
    )
    if not video_rows:
        return SampledEvalSet(
            items=(),
            video_ids=(),
            speaker_ids=(),
            holdout_units=(),
            total_sec=0.0,
            per_stratum_sec={},
            config=cfg,
        )

    has_vp = await _has_voiceprint_speakers(db)
    max_video_cap = cfg.max_segments_per_video * cfg.max_sec
    fallback_video_est = cfg.max_segments_per_video * ((cfg.min_sec + cfg.max_sec) / 2.0)

    by_stratum: dict[str, list[VideoCandidate]] = defaultdict(list)
    seen_videos: set[str] = set()
    for r in video_rows:
        vid = str(r["video_id"])
        if vid in seen_videos:
            continue
        seen_videos.add(vid)
        tid = str(r["transcript_id"])
        dur = float(r["duration_sec"] or 0.0)
        est = min(dur, max_video_cap) if dur > 0.0 else fallback_video_est
        vc = VideoCandidate(
            video_id=vid,
            transcript_id=tid,
            library_id=str(r["library_id"]),
            estimated_sec=max(est, 1.0),
            channel_id=_extract_channel_id(r["video_metadata"]),
        )
        by_stratum[vc.stratum].append(vc)

    avail = {st: sum(v.estimated_sec for v in vcs) for st, vcs in by_stratum.items()}
    quotas = compute_stratum_quotas(avail, cfg)

    chosen: list[CandidateSegment] = []
    per_stratum_sec: dict[str, float] = defaultdict(float)

    for st in sorted(by_stratum.keys()):
        ordered_videos = sorted(by_stratum[st], key=lambda v: video_sort_key(cfg.seed, v.video_id))
        quota = quotas[st]
        acc = 0.0
        for start in range(0, len(ordered_videos), eff_batch):
            if acc >= quota:
                break
            chunk = ordered_videos[start : start + eff_batch]
            batch_tids = [v.transcript_id for v in chunk]
            segs_by_video = await _fetch_segments_for_batch(db, batch_tids, cfg)
            vp_by_tid = (
                await _load_voiceprint_speakers_by_transcript(db, batch_tids) if has_vp else {}
            )
            for vc in chunk:
                if acc >= quota:
                    break
                segs = segs_by_video.get(vc.video_id)
                if not segs:
                    continue
                primary_vp = vp_by_tid.get(vc.transcript_id)
                if primary_vp:
                    segs = [
                        seg
                        if seg.voiceprint_speaker_id
                        else CandidateSegment(
                            video_id=seg.video_id,
                            transcript_id=seg.transcript_id,
                            segment_seq=seg.segment_seq,
                            start_sec=seg.start_sec,
                            end_sec=seg.end_sec,
                            library_id=seg.library_id,
                            text=seg.text,
                            speaker_id=seg.speaker_id,
                            voiceprint_speaker_id=primary_vp,
                            channel_id=seg.channel_id,
                            no_speech_prob=seg.no_speech_prob,
                            language=seg.language,
                        )
                        for seg in segs
                    ]
                segs = sorted(segs, key=lambda x: x.segment_seq)
                _segment_rng(cfg.seed, st, vc.video_id).shuffle(segs)
                for seg in segs[: cfg.max_segments_per_video]:
                    if acc >= quota:
                        break
                    chosen.append(seg)
                    acc += seg.duration_sec
                    per_stratum_sec[seg.stratum] += seg.duration_sec

    return _build_sampled_result(chosen, dict(per_stratum_sec), cfg)


async def persist_eval_set(
    db: Any,
    name: str,
    sampled: SampledEvalSet,
    *,
    kind: str = "asr",
    status: str = "active",
    batch_size: int = 500,
) -> str:
    """Persist a sampled eval set and its locked holdout ids in a single transaction.

    Matches migration 0242 columns (``eval_sets`` and ``eval_items``) and writes items in
    batched ``executemany`` calls inside ``db.transaction()``.
    """
    set_id = str(uuid4())
    cfg_json = json.dumps(sampled.as_dict()["config"], ensure_ascii=False)
    is_sqlite = getattr(db, "dialect", "postgres") == "sqlite"
    vids_param: Any = (
        dumps(list(sampled.video_ids))
        if is_sqlite
        else array_param(db, [str(v) for v in sampled.video_ids])
    )
    spks_param: Any = (
        dumps(list(sampled.speaker_ids))
        if is_sqlite
        else array_param(db, [str(s) for s in sampled.speaker_ids])
    )

    item_sql = (
        "INSERT INTO eval_items"
        " (id, eval_set_id, video_id, transcript_id, segment_seq, start_sec, end_sec,"
        "  speaker_id, library_id, split, original_text, status, metadata)"
        " VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, 'eval', $10, 'pending', $11)"
        " ON CONFLICT (eval_set_id, transcript_id, segment_seq) DO NOTHING"
    )
    item_rows = [
        (
            uid(uuid4()),
            uid(set_id),
            uid(it.video_id),
            uid(it.transcript_id),
            it.segment_seq,
            it.start_sec,
            it.end_sec,
            uid(it.speaker_id) if it.speaker_id else None,
            uid(it.library_id),
            it.text,
            dumps(
                {
                    "stratum": it.stratum,
                    "holdout_unit": it.holdout_unit,
                    "voiceprint_speaker_id": it.voiceprint_speaker_id,
                    "channel_id": it.channel_id,
                    "no_speech_prob": it.no_speech_prob,
                }
            ),
        )
        for it in sampled.items
    ]
    eff_batch = max(1, int(batch_size))

    async with db.transaction():
        await db.execute(
            "INSERT INTO eval_sets"
            " (id, name, kind, language, status, config, video_ids, speaker_ids)"
            " VALUES ($1, $2, $3, $4, $5, $6, $7, $8)",
            uid(set_id),
            name,
            kind,
            sampled.config.language,
            status,
            cfg_json,
            vids_param,
            spks_param,
        )
        for start in range(0, len(item_rows), eff_batch):
            await db.executemany(item_sql, item_rows[start : start + eff_batch])

    return set_id
