"""Stratified held-out eval set sampler (Epic 61, story 61.04).

Selects a balanced 3–5 hour held-out Arabic evaluation set across speakers/libraries so no
single prolific speaker dominates evaluation. Whole videos are placed into the holdout
first and segments within ``[min_sec, max_sec]`` are sampled from those videos, ensuring
clean video-level (and optionally speaker-level) exclusion from all training exports.
"""

from __future__ import annotations

import json
import math
import random
from collections import defaultdict
from collections.abc import Sequence
from dataclasses import dataclass
from typing import Any
from uuid import uuid4

from ..engine.sql import dumps, uid
from ..word_review.db import array_param

__all__ = [
    "CandidateSegment",
    "SampleConfig",
    "SampledEvalSet",
    "persist_eval_set",
    "sample_stratified",
]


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
    no_speech_prob: float = 0.0
    language: str = "ar"

    @property
    def duration_sec(self) -> float:
        return max(0.0, self.end_sec - self.start_sec)

    @property
    def stratum(self) -> str:
        return f"speaker:{self.speaker_id}" if self.speaker_id else f"library:{self.library_id}"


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
            "per_stratum_sec": {k: round(v, 2) for k, v in sorted(self.per_stratum_sec.items())},
            "config": {
                "target_hours": self.config.target_hours,
                "min_sec": self.config.min_sec,
                "max_sec": self.config.max_sec,
                "max_per_stratum_share": self.config.max_per_stratum_share,
                "max_segments_per_video": self.config.max_segments_per_video,
                "seed": self.config.seed,
                "speaker_disjoint": self.config.speaker_disjoint,
                "language": self.config.language,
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
                    "stratum": s.stratum,
                    "original_text": s.text,
                    "language": s.language,
                }
                for s in self.items
            ],
        }


def sample_stratified(
    candidates: Sequence[CandidateSegment],
    config: SampleConfig | None = None,
) -> SampledEvalSet:
    """Deterministically sample a stratified eval set up to ``config.target_hours``."""
    cfg = config or SampleConfig()
    rng = random.Random(cfg.seed)
    target_sec = max(1.0, cfg.target_hours * 3600.0)

    # 1. Filter eligible segments and group by stratum -> video_id.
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
            total_sec=0.0,
            per_stratum_sec={},
            config=cfg,
        )

    strata = sorted(by_stratum.keys())
    # Weight each stratum by sqrt(available_sec) capped by max_per_stratum_share so
    # prolific speakers never overwhelm smaller libraries.
    avail = {
        st: sum(s.duration_sec for segs in by_stratum[st].values() for s in segs) for st in strata
    }
    raw_weights = {st: math.sqrt(max(avail[st], 1.0)) for st in strata}
    total_w = sum(raw_weights.values())
    cap_sec = target_sec * cfg.max_per_stratum_share
    # If few strata exist, lift cap so target_sec remains achievable when possible.
    if len(strata) * cap_sec < target_sec:
        cap_sec = target_sec / len(strata)

    quotas = {st: min(cap_sec, target_sec * (raw_weights[st] / total_w)) for st in strata}
    # Redistribute any unallocated target seconds across strata still below their cap/avail.
    remaining = target_sec - sum(quotas.values())
    if remaining > 1.0:
        for _ in range(4):
            growable = [st for st in strata if quotas[st] < min(cap_sec, avail[st]) - 1.0]
            if not growable or remaining <= 1.0:
                break
            share = remaining / len(growable)
            for st in growable:
                room = min(cap_sec, avail[st]) - quotas[st]
                add = min(room, share)
                quotas[st] += add
                remaining -= add

    chosen: list[CandidateSegment] = []
    per_stratum_sec: dict[str, float] = {}

    for st in strata:
        vids = sorted(by_stratum[st].keys())
        rng.shuffle(vids)
        acc = 0.0
        quota = quotas[st]
        for vid in vids:
            if acc >= quota:
                break
            segs = sorted(by_stratum[st][vid], key=lambda x: x.segment_seq)
            rng.shuffle(segs)
            for seg in segs[: cfg.max_segments_per_video]:
                if acc >= quota:
                    break
                chosen.append(seg)
                acc += seg.duration_sec
        if acc > 0:
            per_stratum_sec[st] = acc

    chosen.sort(key=lambda s: (s.video_id, s.segment_seq))
    video_ids = tuple(sorted({s.video_id for s in chosen}))
    speaker_ids = (
        tuple(sorted({s.speaker_id for s in chosen if s.speaker_id}))
        if cfg.speaker_disjoint
        else ()
    )
    total_sec = sum(s.duration_sec for s in chosen)
    return SampledEvalSet(
        items=tuple(chosen),
        video_ids=video_ids,
        speaker_ids=speaker_ids,
        total_sec=total_sec,
        per_stratum_sec=per_stratum_sec,
        config=cfg,
    )


async def persist_eval_set(
    db: Any,
    name: str,
    sampled: SampledEvalSet,
    *,
    kind: str = "asr",
    status: str = "active",
) -> str:
    """Persist a sampled eval set and its locked holdout video/speaker ids into Postgres/SQLite."""
    set_id = str(uuid4())
    cfg_json = json.dumps(sampled.as_dict()["config"], ensure_ascii=False)
    is_sqlite = getattr(db, "dialect", "postgres") == "sqlite"
    vids_param: Any = (
        dumps(list(sampled.video_ids)) if is_sqlite else array_param(db, list(sampled.video_ids))
    )
    spks_param: Any = (
        dumps(list(sampled.speaker_ids))
        if is_sqlite
        else array_param(db, list(sampled.speaker_ids))
    )

    await db.execute(
        "INSERT INTO eval_sets (id, name, kind, language, status, config, video_ids, speaker_ids)"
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
    for it in sampled.items:
        await db.execute(
            "INSERT INTO eval_items"
            " (id, eval_set_id, video_id, transcript_id, segment_seq, start_sec, end_sec,"
            "  speaker_id, library_id, split, original_text, status)"
            " VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, 'eval', $10, 'pending')"
            " ON CONFLICT (eval_set_id, transcript_id, segment_seq) DO NOTHING",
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
        )
    return set_id
