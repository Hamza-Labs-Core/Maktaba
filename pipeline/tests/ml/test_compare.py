"""Unit tests for A/B comparison and eval_runs persistence (Story 61.08)."""

from __future__ import annotations

import json
from collections.abc import Sequence
from pathlib import Path
from typing import Any

import pytest

from maktaba_pipeline.ml.compare import (
    compare_asr_hypotheses_ab,
    compare_embedders_ab,
    persist_ab_runs,
)
from maktaba_pipeline.ml.retrieval_eval import RetrievalBenchmark


def test_compare_asr_and_embedders_ab_computes_deltas() -> None:
    asr_rec = compare_asr_hypotheses_ab(
        baseline_ref="openai/whisper-large-v3-turbo",
        candidate_ref="custom:whisper-ar-v1-ct2",
        references={"1": ("قال الإمام البخاري رحمه الله", "spk1")},
        baseline_hyps={"1": "قال الامام البخري رحمة الله"},
        candidate_hyps={"1": "قال الامام البخاري رحمه الله"},
    )
    assert asr_rec.kind == "asr"
    assert asr_rec.candidate_metrics["wer_norm"] == 0.0
    assert asr_rec.delta["wer_norm"] < 0.0

    bench = RetrievalBenchmark(
        queries={"q1": "fiqh"},
        corpus={"d1": "fiqh doc", "d2": "tafsir doc"},
        qrels={"q1": {"d1": 1.0}},
        query_strata={"q1": "lib1"},
    )

    class FakeEmb:
        def __init__(self, name: str, q_vec: list[float]) -> None:
            self.model_name = name
            self._q = q_vec

        def embed_passages(self, texts: Sequence[str]) -> list[list[float]]:
            return [[1.0, 0.0] if "fiqh" in t else [0.0, 1.0] for t in texts]

        def embed_query(self, text: str) -> list[float]:
            return self._q

    emb_rec = compare_embedders_ab(
        benchmark=bench,
        baseline_ref="intfloat/multilingual-e5-small",
        candidate_ref="custom:e5-ar-v1",
        baseline_embedder=FakeEmb("base", [0.0, 1.0]),
        candidate_embedder=FakeEmb("cand", [1.0, 0.0]),
    )
    assert emb_rec.kind == "embedding"
    assert emb_rec.delta["mrr_at_10"] == pytest.approx(0.5)


@pytest.mark.asyncio
async def test_persist_ab_runs_writes_linked_eval_runs_and_updates_model(tmp_path: Path) -> None:
    asr_rec = compare_asr_hypotheses_ab(
        baseline_ref="base",
        candidate_ref="custom:v1",
        references={"1": ("الحمد لله", "s1")},
        baseline_hyps={"1": "الحمد لله"},
        candidate_hyps={"1": "الحمد لله"},
    )

    executed: list[tuple[str, tuple[Any, ...]]] = []

    class FakeDB:
        async def execute(self, sql: str, *args: Any) -> None:
            executed.append((sql, args))

    base_id, cand_id = await persist_ab_runs(
        FakeDB(),
        eval_set_id="11111111-1111-1111-1111-111111111111",
        record=asr_rec,
        candidate_model_id="22222222-2222-2222-2222-222222222222",
    )
    assert base_id != cand_id
    assert len(executed) == 3
    assert "INSERT INTO eval_runs" in executed[0][0]
    assert "INSERT INTO eval_runs" in executed[1][0]
    assert "UPDATE custom_models" in executed[2][0]
    # Candidate run links baseline_run_id
    assert str(executed[1][1][4]) == base_id
    saved_metrics = json.loads(executed[1][1][5])
    assert "delta" in saved_metrics
