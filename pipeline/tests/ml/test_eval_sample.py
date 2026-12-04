"""Tests for stratified held-out eval sampler (Epic 61, story 61.04)."""

from __future__ import annotations

from typing import Any

import pytest

from maktaba_pipeline.ml.eval_sample import (
    CandidateSegment,
    SampleConfig,
    persist_eval_set,
    sample_stratified,
)


def _make_candidates() -> list[CandidateSegment]:
    out: list[CandidateSegment] = []
    # Dominant speaker: 20 videos x 10 segments x 10s = 2000s
    for v in range(20):
        for s in range(10):
            out.append(
                CandidateSegment(
                    video_id=f"dom-v{v}",
                    transcript_id=f"dom-t{v}",
                    segment_seq=s,
                    start_sec=s * 10.0,
                    end_sec=(s + 1) * 10.0,
                    library_id="lib-1",
                    speaker_id="spk-dom",
                    text="قال الشيخ رحمه الله",
                )
            )
    # 4 smaller speakers: 5 videos x 6 segments x 10s = 300s each
    for k in range(4):
        for v in range(5):
            for s in range(6):
                out.append(
                    CandidateSegment(
                        video_id=f"s{k}-v{v}",
                        transcript_id=f"s{k}-t{v}",
                        segment_seq=s,
                        start_sec=s * 10.0,
                        end_sec=(s + 1) * 10.0,
                        library_id=f"lib-{k + 2}",
                        speaker_id=f"spk-{k}",
                        text="الحمد لله رب العالمين",
                    )
                )
    # Ineligible segments (too short, too long, high no_speech, empty)
    out.append(CandidateSegment("bad1", "bt1", 0, 0.0, 1.0, "lib-1", "قصير"))
    out.append(CandidateSegment("bad2", "bt2", 0, 0.0, 40.0, "lib-1", "طويل جدا"))
    out.append(CandidateSegment("bad3", "bt3", 0, 0.0, 10.0, "lib-1", "صمت", no_speech_prob=0.9))
    out.append(CandidateSegment("bad4", "bt4", 0, 0.0, 10.0, "lib-1", "   "))
    return out


def test_sample_stratified_deterministic_and_balanced() -> None:
    cands = _make_candidates()
    cfg = SampleConfig(target_hours=0.2, max_per_stratum_share=0.25, seed=7, speaker_disjoint=True)
    a = sample_stratified(cands, cfg)
    b = sample_stratified(cands, cfg)
    assert a.items == b.items
    assert len(a.items) > 0
    # Ineligible videos never appear
    assert not any(v.startswith("bad") for v in a.video_ids)
    # Dominant speaker is capped and smaller speakers are represented
    assert len(a.per_stratum_sec) == 5
    assert a.per_stratum_sec["speaker:spk-dom"] <= a.total_sec * 0.45
    assert len(a.speaker_ids) == 5


@pytest.mark.asyncio
async def test_persist_eval_set_writes_rows() -> None:
    class _FakeDB:
        dialect = "sqlite"

        def __init__(self) -> None:
            self.calls: list[tuple[str, tuple[Any, ...]]] = []

        async def execute(self, sql: str, *args: Any) -> None:
            self.calls.append((sql, args))

    db = _FakeDB()
    sampled = sample_stratified(_make_candidates()[:15], SampleConfig(target_hours=0.02))
    set_id = await persist_eval_set(db, "ar-eval-test", sampled)
    assert set_id
    assert any("INSERT INTO eval_sets" in sql for sql, _ in db.calls)
    item_inserts = [sql for sql, _ in db.calls if "INSERT INTO eval_items" in sql]
    assert len(item_inserts) == len(sampled.items)
