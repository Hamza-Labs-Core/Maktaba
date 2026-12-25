"""Analytical unit tests for retrieval evaluation metrics (Story 61.06)."""

from __future__ import annotations

import json
import math
from collections.abc import Sequence
from pathlib import Path

import pytest

from maktaba_pipeline.ml.retrieval_eval import (
    RetrievalBenchmark,
    compare_retrieval,
    evaluate_rankings,
    evaluate_retrieval,
    load_benchmark,
)


def test_evaluate_rankings_matches_analytical_mrr_ndcg_and_recall() -> None:
    bench = RetrievalBenchmark(
        queries={"q1": "الصيام", "q2": "الزكاة"},
        corpus={"d1": "a", "d2": "b", "d3": "c", "d4": "d"},
        qrels={
            "q1": {"d1": 1.0},  # ranked 1st -> MRR=1, NDCG=1, Recall@5=1
            "q2": {"d2": 1.0, "d4": 1.0},  # d2 at rank 2, d4 at rank 4
        },
        query_strata={"q1": "fiqh", "q2": "tafsir"},
    )
    rankings = {
        "q1": ["d1", "d2", "d3", "d4"],
        "q2": ["d3", "d2", "d1", "d4"],
    }
    report = evaluate_rankings(rankings, bench)

    # q1: MRR=1.0, NDCG=1.0; q2: MRR=0.5, DCG = 1/log2(3) + 1/log2(5), IDCG = 1/log2(2) + 1/log2(3)
    expected_q2_ndcg = (1.0 / math.log2(3) + 1.0 / math.log2(5)) / (
        1.0 / math.log2(2) + 1.0 / math.log2(3)
    )
    assert report.query_count == 2
    assert report.mrr_at_10 == pytest.approx((1.0 + 0.5) / 2.0)
    assert report.ndcg_at_10 == pytest.approx((1.0 + expected_q2_ndcg) / 2.0)
    assert report.recall_at_5 == pytest.approx(1.0)
    assert report.recall_at_10 == pytest.approx(1.0)
    assert report.recall_at_20 == pytest.approx(1.0)
    assert set(report.per_stratum.keys()) == {"fiqh", "tafsir"}


def test_load_benchmark_evaluate_and_compare_with_fake_embedders(tmp_path: Path) -> None:
    (tmp_path / "queries.jsonl").write_text(
        json.dumps({"id": "q1", "text": "fiqh query", "library_id": "fiqh"})
        + "\n"
        + json.dumps({"id": "q2", "text": "tafsir query", "library_id": "tafsir"})
        + "\n",
        encoding="utf-8",
    )
    (tmp_path / "corpus.jsonl").write_text(
        json.dumps({"id": "d1", "text": "fiqh doc"})
        + "\n"
        + json.dumps({"id": "d2", "text": "tafsir doc"})
        + "\n",
        encoding="utf-8",
    )
    (tmp_path / "qrels.tsv").write_text(
        "query_id\tcorpus_id\tscore\nq1\td1\t1\nq2\td2\t1\n",
        encoding="utf-8",
    )
    bench = load_benchmark(tmp_path)

    class FakeEmbedder:
        def __init__(self, name: str, table: dict[str, list[float]]) -> None:
            self.model_name = name
            self._table = table

        def embed_passages(self, texts: Sequence[str]) -> list[list[float]]:
            return [self._table[t] for t in texts]

        def embed_query(self, text: str) -> list[float]:
            return self._table[text]

    baseline_emb = FakeEmbedder(
        "base",
        {
            "fiqh doc": [1.0, 0.0],
            "tafsir doc": [0.0, 1.0],
            "fiqh query": [0.0, 1.0],  # wrong rank 2
            "tafsir query": [0.0, 1.0],  # right rank 1
        },
    )
    candidate_emb = FakeEmbedder(
        "cand",
        {
            "fiqh doc": [1.0, 0.0],
            "tafsir doc": [0.0, 1.0],
            "fiqh query": [1.0, 0.0],  # improved to rank 1
            "tafsir query": [0.0, 1.0],  # stayed rank 1
        },
    )

    base_rep = evaluate_retrieval(bench, baseline_emb)
    cand_rep = evaluate_retrieval(bench, candidate_emb)
    comp = compare_retrieval(base_rep, cand_rep)

    assert base_rep.mrr_at_10 == pytest.approx(0.75)
    assert cand_rep.mrr_at_10 == pytest.approx(1.0)
    assert comp.delta_mrr_at_10 == pytest.approx(0.25)
    assert len(comp.top_improvements) == 1
    assert comp.top_improvements[0]["query_id"] == "q1"
    assert comp.top_regressions == ()
