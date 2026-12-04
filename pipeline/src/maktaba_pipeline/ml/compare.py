"""A/B model evaluation and ``eval_runs`` persistence (Epic 61, Story 61.08)."""

from __future__ import annotations

import json
from collections.abc import Mapping
from dataclasses import dataclass
from typing import Any
from uuid import uuid4

from ..engine.sql import uid
from .metrics import compare_hypotheses
from .retrieval_eval import (
    RetrievalBenchmark,
    RetrievalComparison,
    compare_retrieval,
    evaluate_retrieval,
)

__all__ = [
    "ABRunRecord",
    "compare_asr_hypotheses_ab",
    "compare_embedders_ab",
    "persist_ab_runs",
]


@dataclass(frozen=True, slots=True)
class ABRunRecord:
    """Structured A/B comparison result ready to print or persist into ``eval_runs``."""

    kind: str  # "asr" | "embedding"
    baseline_ref: str
    candidate_ref: str
    baseline_metrics: Mapping[str, Any]
    candidate_metrics: Mapping[str, Any]
    delta: Mapping[str, float]
    per_stratum: Mapping[str, Any]
    top_improvements: tuple[Mapping[str, Any], ...]
    top_regressions: tuple[Mapping[str, Any], ...]

    def as_dict(self) -> dict[str, Any]:
        return {
            "kind": self.kind,
            "baseline_ref": self.baseline_ref,
            "candidate_ref": self.candidate_ref,
            "baseline": dict(self.baseline_metrics),
            "candidate": dict(self.candidate_metrics),
            "delta": dict(self.delta),
            "per_stratum": dict(self.per_stratum),
            "top_improvements": [dict(x) for x in self.top_improvements],
            "top_regressions": [dict(x) for x in self.top_regressions],
        }


def compare_asr_hypotheses_ab(
    *,
    baseline_ref: str,
    candidate_ref: str,
    references: Mapping[str, tuple[str, str]],
    baseline_hyps: Mapping[str, str],
    candidate_hyps: Mapping[str, str],
) -> ABRunRecord:
    """Build an :class:`ABRunRecord` for two ASR models evaluated on the same reference set."""
    diff = compare_hypotheses(references, baseline_hyps, candidate_hyps)
    return ABRunRecord(
        kind="asr",
        baseline_ref=baseline_ref,
        candidate_ref=candidate_ref,
        baseline_metrics=diff["baseline"]["overall"],
        candidate_metrics=diff["candidate"]["overall"],
        delta=diff["delta"],
        per_stratum={
            "baseline": diff["baseline"]["per_stratum"],
            "candidate": diff["candidate"]["per_stratum"],
        },
        top_improvements=tuple(diff["improvements"]),
        top_regressions=tuple(diff["regressions"]),
    )


def _resolve_embedder_arg(embedder: Any) -> Any:
    """Resolve ``custom:<slug>`` to its verified local directory for offline A/B eval."""
    if isinstance(embedder, str):
        raw = embedder.strip()
        if raw.startswith("custom:"):
            from .model_import import resolve_custom_model_dir

            return str(
                resolve_custom_model_dir(raw, kind="embedding", runtime="sentence_transformers")
            )
    return embedder


def compare_embedders_ab(
    *,
    benchmark: RetrievalBenchmark,
    baseline_ref: str,
    candidate_ref: str,
    baseline_embedder: Any,
    candidate_embedder: Any,
) -> ABRunRecord:
    """Evaluate baseline and candidate embedders offline on ``benchmark`` and return an ABRunRecord."""
    base_rep = evaluate_retrieval(benchmark, _resolve_embedder_arg(baseline_embedder))
    cand_rep = evaluate_retrieval(benchmark, _resolve_embedder_arg(candidate_embedder))
    comp: RetrievalComparison = compare_retrieval(base_rep, cand_rep)
    return ABRunRecord(
        kind="embedding",
        baseline_ref=baseline_ref,
        candidate_ref=candidate_ref,
        baseline_metrics=base_rep.as_dict(),
        candidate_metrics=cand_rep.as_dict(),
        delta={
            "mrr_at_10": round(comp.delta_mrr_at_10, 6),
            "ndcg_at_10": round(comp.delta_ndcg_at_10, 6),
            "recall_at_10": round(comp.delta_recall_at_10, 6),
        },
        per_stratum={
            "baseline": dict(base_rep.per_stratum),
            "candidate": dict(cand_rep.per_stratum),
        },
        top_improvements=comp.top_improvements,
        top_regressions=comp.top_regressions,
    )


async def persist_ab_runs(
    db: Any,
    *,
    eval_set_id: str,
    record: ABRunRecord,
    candidate_model_id: str | None = None,
) -> tuple[str, str]:
    """Persist baseline + candidate ``eval_runs`` rows (migration 0242) in one transaction."""
    baseline_run_id = str(uuid4())
    candidate_run_id = str(uuid4())

    cand_metrics = {
        **dict(record.candidate_metrics),
        "delta": dict(record.delta),
    }
    sample_diffs = [{"kind": "improvement", **dict(x)} for x in record.top_improvements[:10]] + [
        {"kind": "regression", **dict(x)} for x in record.top_regressions[:10]
    ]

    async with db.transaction():
        await db.execute(
            "INSERT INTO eval_runs"
            " (id, eval_set_id, model_ref, metrics, per_stratum, sample_diffs)"
            " VALUES ($1, $2, $3, $4, $5, $6)",
            uid(baseline_run_id),
            uid(eval_set_id),
            record.baseline_ref,
            json.dumps(dict(record.baseline_metrics), ensure_ascii=False),
            json.dumps(record.per_stratum.get("baseline", {}), ensure_ascii=False),
            "[]",
        )

        await db.execute(
            "INSERT INTO eval_runs"
            " (id, eval_set_id, model_ref, custom_model_id, baseline_run_id,"
            "  metrics, per_stratum, sample_diffs)"
            " VALUES ($1, $2, $3, $4, $5, $6, $7, $8)",
            uid(candidate_run_id),
            uid(eval_set_id),
            record.candidate_ref,
            uid(candidate_model_id) if candidate_model_id else None,
            uid(baseline_run_id),
            json.dumps(cand_metrics, ensure_ascii=False),
            json.dumps(record.per_stratum.get("candidate", {}), ensure_ascii=False),
            json.dumps(sample_diffs, ensure_ascii=False),
        )

        if candidate_model_id:
            await db.execute(
                "UPDATE custom_models"
                " SET status = CASE WHEN status = 'active' THEN 'active' ELSE 'evaluated' END"
                " WHERE id = $1",
                uid(candidate_model_id),
            )
    return baseline_run_id, candidate_run_id
