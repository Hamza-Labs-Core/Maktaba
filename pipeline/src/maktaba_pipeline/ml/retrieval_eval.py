"""Retrieval evaluation for Maktaba semantic search embedders (Epic 61, Story 61.06).

Computes exact ``MRR@10``, ``NDCG@10``, ``Recall@5``, ``Recall@10``, and ``Recall@20``
over an ``eval/{queries.jsonl, corpus.jsonl, qrels.tsv}`` benchmark directory, using
the exact E5 prefixes (``"query: "`` / ``"passage: "``) from
:mod:`maktaba_pipeline.search.semantic`.

``numpy`` and ``E5Embedder`` are imported lazily inside :func:`rank_corpus` and
:func:`evaluate_retrieval` so CLI startup never requires optional ML extras.
"""

from __future__ import annotations

import json
import math
from collections import defaultdict
from collections.abc import Callable, Mapping, Sequence
from dataclasses import dataclass, field
from pathlib import Path
from typing import TYPE_CHECKING, Any

if TYPE_CHECKING:
    from ..search.semantic import Embedder

__all__ = [
    "QueryMetric",
    "RetrievalBenchmark",
    "RetrievalComparison",
    "RetrievalReport",
    "compare_retrieval",
    "evaluate_rankings",
    "evaluate_retrieval",
    "load_benchmark",
    "rank_corpus",
]


@dataclass(frozen=True, slots=True)
class RetrievalBenchmark:
    """In-memory representation of ``eval/{queries.jsonl, corpus.jsonl, qrels.tsv}``."""

    queries: Mapping[str, str]
    corpus: Mapping[str, str]
    qrels: Mapping[str, Mapping[str, float]]
    query_strata: Mapping[str, str] = field(default_factory=dict)


@dataclass(frozen=True, slots=True)
class QueryMetric:
    query_id: str
    stratum: str
    mrr_at_10: float
    ndcg_at_10: float
    recall_at_5: float
    recall_at_10: float
    recall_at_20: float
    top_ids: tuple[str, ...] = ()

    def as_dict(self) -> dict[str, Any]:
        return {
            "query_id": self.query_id,
            "stratum": self.stratum,
            "mrr_at_10": round(self.mrr_at_10, 6),
            "ndcg_at_10": round(self.ndcg_at_10, 6),
            "recall_at_5": round(self.recall_at_5, 6),
            "recall_at_10": round(self.recall_at_10, 6),
            "recall_at_20": round(self.recall_at_20, 6),
            "top_ids": list(self.top_ids[:10]),
        }


@dataclass(frozen=True, slots=True)
class RetrievalReport:
    query_count: int
    corpus_count: int
    mrr_at_10: float
    ndcg_at_10: float
    recall_at_5: float
    recall_at_10: float
    recall_at_20: float
    per_stratum: Mapping[str, Mapping[str, float]] = field(default_factory=dict)
    per_query: tuple[QueryMetric, ...] = ()

    def as_dict(self) -> dict[str, Any]:
        return {
            "query_count": self.query_count,
            "corpus_count": self.corpus_count,
            "mrr_at_10": round(self.mrr_at_10, 6),
            "ndcg_at_10": round(self.ndcg_at_10, 6),
            "recall_at_5": round(self.recall_at_5, 6),
            "recall_at_10": round(self.recall_at_10, 6),
            "recall_at_20": round(self.recall_at_20, 6),
            "per_stratum": {k: dict(v) for k, v in self.per_stratum.items()},
        }


@dataclass(frozen=True, slots=True)
class RetrievalComparison:
    baseline: RetrievalReport
    candidate: RetrievalReport
    delta_mrr_at_10: float
    delta_ndcg_at_10: float
    delta_recall_at_10: float
    top_improvements: tuple[dict[str, Any], ...] = ()
    top_regressions: tuple[dict[str, Any], ...] = ()

    def as_dict(self) -> dict[str, Any]:
        return {
            "baseline": self.baseline.as_dict(),
            "candidate": self.candidate.as_dict(),
            "delta_mrr_at_10": round(self.delta_mrr_at_10, 6),
            "delta_ndcg_at_10": round(self.delta_ndcg_at_10, 6),
            "delta_recall_at_10": round(self.delta_recall_at_10, 6),
            "top_improvements": list(self.top_improvements),
            "top_regressions": list(self.top_regressions),
        }


def load_benchmark(eval_dir: Path) -> RetrievalBenchmark:
    """Load ``queries.jsonl``, ``corpus.jsonl``, and ``qrels.tsv`` from ``eval_dir``."""
    queries: dict[str, str] = {}
    strata: dict[str, str] = {}
    for line in (eval_dir / "queries.jsonl").read_text(encoding="utf-8").splitlines():
        line = line.strip()
        if not line:
            continue
        row = json.loads(line)
        qid = str(row["id"])
        queries[qid] = str(row["text"])
        strata[qid] = str(row.get("library_id") or row.get("stratum") or "default")

    corpus: dict[str, str] = {}
    for line in (eval_dir / "corpus.jsonl").read_text(encoding="utf-8").splitlines():
        line = line.strip()
        if not line:
            continue
        row = json.loads(line)
        corpus[str(row["id"])] = str(row["text"])

    qrels: dict[str, dict[str, float]] = defaultdict(dict)
    for line in (eval_dir / "qrels.tsv").read_text(encoding="utf-8").splitlines():
        line = line.strip()
        if not line or line.startswith("query_id\t"):
            continue
        parts = line.split("\t")
        if len(parts) < 3:
            continue
        qid, cid, rel = parts[0], parts[1], float(parts[2])
        if rel > 0:
            qrels[qid][cid] = rel

    return RetrievalBenchmark(
        queries=queries,
        corpus=corpus,
        qrels={k: dict(v) for k, v in qrels.items()},
        query_strata=strata,
    )


def _dcg(rels: Sequence[float], k: int) -> float:
    total = 0.0
    for idx, rel in enumerate(rels[:k]):
        total += (math.pow(2.0, float(rel)) - 1.0) / math.log2(idx + 2.0)
    return total


def _recall_at_k(ranked: Sequence[str], rels: Mapping[str, float], k: int) -> float:
    total_rel = sum(1 for v in rels.values() if v > 0)
    if total_rel == 0:
        return 0.0
    hits = sum(1 for doc_id in ranked[:k] if rels.get(doc_id, 0.0) > 0)
    return hits / total_rel


def _avg_metric(items: Sequence[QueryMetric], getter: Callable[[QueryMetric], float]) -> float:
    if not items:
        return 0.0
    return sum(getter(i) for i in items) / len(items)


def evaluate_rankings(
    rankings: Mapping[str, Sequence[str]],
    benchmark: RetrievalBenchmark,
) -> RetrievalReport:
    """Compute MRR@10, NDCG@10, and Recall@{5,10,20} from precomputed ranked doc-id lists."""
    per_query: list[QueryMetric] = []
    by_stratum: dict[str, list[QueryMetric]] = defaultdict(list)

    for qid in sorted(benchmark.queries.keys()):
        rels = benchmark.qrels.get(qid, {})
        if not rels:
            continue
        ranked = list(rankings.get(qid, ()))

        # MRR@10
        mrr10 = 0.0
        for rank, doc_id in enumerate(ranked[:10], start=1):
            if rels.get(doc_id, 0.0) > 0:
                mrr10 = 1.0 / rank
                break

        # NDCG@10 (exponential gain formula)
        gains = [rels.get(doc_id, 0.0) for doc_id in ranked[:10]]
        ideal = sorted(rels.values(), reverse=True)
        idcg = _dcg(ideal, 10)
        ndcg10 = (_dcg(gains, 10) / idcg) if idcg > 0 else 0.0

        st = benchmark.query_strata.get(qid, "default")
        qm = QueryMetric(
            query_id=qid,
            stratum=st,
            mrr_at_10=mrr10,
            ndcg_at_10=ndcg10,
            recall_at_5=_recall_at_k(ranked, rels, 5),
            recall_at_10=_recall_at_k(ranked, rels, 10),
            recall_at_20=_recall_at_k(ranked, rels, 20),
            top_ids=tuple(ranked[:20]),
        )
        per_query.append(qm)
        by_stratum[st].append(qm)

    per_stratum = {
        st: {
            "query_count": float(len(items)),
            "mrr_at_10": round(_avg_metric(items, lambda m: m.mrr_at_10), 6),
            "ndcg_at_10": round(_avg_metric(items, lambda m: m.ndcg_at_10), 6),
            "recall_at_5": round(_avg_metric(items, lambda m: m.recall_at_5), 6),
            "recall_at_10": round(_avg_metric(items, lambda m: m.recall_at_10), 6),
            "recall_at_20": round(_avg_metric(items, lambda m: m.recall_at_20), 6),
        }
        for st, items in sorted(by_stratum.items())
    }

    return RetrievalReport(
        query_count=len(per_query),
        corpus_count=len(benchmark.corpus),
        mrr_at_10=_avg_metric(per_query, lambda m: m.mrr_at_10),
        ndcg_at_10=_avg_metric(per_query, lambda m: m.ndcg_at_10),
        recall_at_5=_avg_metric(per_query, lambda m: m.recall_at_5),
        recall_at_10=_avg_metric(per_query, lambda m: m.recall_at_10),
        recall_at_20=_avg_metric(per_query, lambda m: m.recall_at_20),
        per_stratum=per_stratum,
        per_query=tuple(per_query),
    )


def rank_corpus(
    benchmark: RetrievalBenchmark,
    embedder: Embedder,
    *,
    top_k: int = 20,
) -> dict[str, list[str]]:
    """Embed corpus passages and queries via ``embedder`` and rank by cosine similarity."""
    import numpy as np

    corpus_ids = sorted(benchmark.corpus.keys())
    if not corpus_ids:
        return {qid: [] for qid in benchmark.queries}

    corpus_texts = [benchmark.corpus[cid] for cid in corpus_ids]
    c_mat = np.asarray(embedder.embed_passages(corpus_texts), dtype=np.float32)
    c_norms = np.linalg.norm(c_mat, axis=1, keepdims=True)
    c_mat = np.divide(c_mat, np.where(c_norms == 0, 1.0, c_norms))

    k = min(top_k, len(corpus_ids))
    rankings: dict[str, list[str]] = {}
    for qid, q_text in benchmark.queries.items():
        q_vec = np.asarray(embedder.embed_query(q_text), dtype=np.float32)
        q_norm = float(np.linalg.norm(q_vec))
        if q_norm > 0:
            q_vec = q_vec / q_norm
        scores = c_mat @ q_vec
        # Deterministic tie-breaking by corpus id
        order = sorted(range(len(corpus_ids)), key=lambda i: (-float(scores[i]), corpus_ids[i]))
        rankings[qid] = [corpus_ids[i] for i in order[:k]]
    return rankings


def evaluate_retrieval(
    benchmark: RetrievalBenchmark,
    embedder: Embedder | str,
    *,
    top_k: int = 20,
) -> RetrievalReport:
    """Run an embedder (or model name/path loaded via :class:`E5Embedder`) on ``benchmark``."""
    if isinstance(embedder, str):
        from ..search.semantic import E5Embedder

        emb: Embedder = E5Embedder(embedder)
    else:
        emb = embedder
    rankings = rank_corpus(benchmark, emb, top_k=top_k)
    return evaluate_rankings(rankings, benchmark)


def compare_retrieval(
    baseline: RetrievalReport,
    candidate: RetrievalReport,
    *,
    top_n: int = 10,
) -> RetrievalComparison:
    """Diff a candidate embedder report against a baseline report."""
    base_by_id = {q.query_id: q for q in baseline.per_query}
    diffs: list[dict[str, Any]] = []
    for cq in candidate.per_query:
        bq = base_by_id.get(cq.query_id)
        if bq is None:
            continue
        diffs.append(
            {
                "query_id": cq.query_id,
                "stratum": cq.stratum,
                "baseline_mrr_at_10": round(bq.mrr_at_10, 6),
                "candidate_mrr_at_10": round(cq.mrr_at_10, 6),
                "delta_mrr_at_10": round(cq.mrr_at_10 - bq.mrr_at_10, 6),
                "delta_ndcg_at_10": round(cq.ndcg_at_10 - bq.ndcg_at_10, 6),
            }
        )
    improvements = sorted(
        (d for d in diffs if d["delta_mrr_at_10"] > 0),
        key=lambda d: (-d["delta_mrr_at_10"], d["query_id"]),
    )[:top_n]
    regressions = sorted(
        (d for d in diffs if d["delta_mrr_at_10"] < 0),
        key=lambda d: (d["delta_mrr_at_10"], d["query_id"]),
    )[:top_n]
    return RetrievalComparison(
        baseline=baseline,
        candidate=candidate,
        delta_mrr_at_10=candidate.mrr_at_10 - baseline.mrr_at_10,
        delta_ndcg_at_10=candidate.ndcg_at_10 - baseline.ndcg_at_10,
        delta_recall_at_10=candidate.recall_at_10 - baseline.recall_at_10,
        top_improvements=tuple(improvements),
        top_regressions=tuple(regressions),
    )
