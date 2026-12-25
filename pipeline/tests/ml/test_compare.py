"""Unit tests for A/B comparison and eval_runs persistence (Story 61.08)."""

from __future__ import annotations

import json
import sqlite3
from collections.abc import Sequence
from pathlib import Path
from uuid import uuid4

import pytest

from maktaba_pipeline.ml.compare import (
    compare_asr_hypotheses_ab,
    compare_embedders_ab,
    persist_ab_runs,
)
from maktaba_pipeline.ml.db import connect_ml_db
from maktaba_pipeline.ml.retrieval_eval import RetrievalBenchmark

_REPO_ROOT = Path(__file__).resolve().parents[3]
_MIGRATION_0242_SQLITE = _REPO_ROOT / "shared/db/migrations/0242_ml_training.sqlite.sql"


def _init_0242_sqlite(db_path: Path) -> None:
    conn = sqlite3.connect(db_path)
    conn.execute("PRAGMA foreign_keys = ON")
    text = _MIGRATION_0242_SQLITE.read_text(encoding="utf-8")
    up_section = text.split("-- +goose Down", 1)[0]
    for block in up_section.split("-- +goose StatementBegin")[1:]:
        stmt = block.split("-- +goose StatementEnd", 1)[0].strip()
        if stmt:
            conn.executescript(stmt)
    conn.commit()
    conn.close()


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


def test_compare_embedders_resolves_custom_slug_offline(
    tmp_path: Path, monkeypatch: pytest.MonkeyPatch
) -> None:
    """Offline embedder A/B resolves ``custom:<slug>`` in-process without touching Postgres."""
    import hashlib

    from maktaba_pipeline.ml import compare as compare_mod
    from maktaba_pipeline.ml.model_import import MANIFEST_FILENAME, MODEL_CACHE_ENV

    model_dir = tmp_path / "custom" / "e5-offline-v1"
    model_dir.mkdir(parents=True)
    cfg = b'{"hidden_size":384}'
    weights = b"E5SAFE"
    (model_dir / "config.json").write_bytes(cfg)
    (model_dir / "model.safetensors").write_bytes(weights)
    (model_dir / MANIFEST_FILENAME).write_text(
        json.dumps(
            {
                "schema_version": 1,
                "slug": "e5-offline-v1",
                "kind": "embedding",
                "runtime": "sentence_transformers",
                "embedding_dim": 384,
                "files": {
                    "config.json": {
                        "sha256": hashlib.sha256(cfg).hexdigest(),
                        "size_bytes": len(cfg),
                    },
                    "model.safetensors": {
                        "sha256": hashlib.sha256(weights).hexdigest(),
                        "size_bytes": len(weights),
                    },
                },
            }
        ),
        encoding="utf-8",
    )
    monkeypatch.setenv(MODEL_CACHE_ENV, str(tmp_path))

    seen: list[object] = []

    def _fake_eval(benchmark: RetrievalBenchmark, embedder: object) -> object:
        from maktaba_pipeline.ml.retrieval_eval import RetrievalReport

        seen.append(embedder)
        score = 0.8 if embedder == str(model_dir) else 0.5
        return RetrievalReport(
            query_count=1,
            corpus_count=2,
            mrr_at_10=score,
            ndcg_at_10=score,
            recall_at_5=score,
            recall_at_10=score,
            recall_at_20=score,
        )

    monkeypatch.setattr(compare_mod, "evaluate_retrieval", _fake_eval)
    bench = RetrievalBenchmark(
        queries={"q1": "fiqh"},
        corpus={"d1": "fiqh doc", "d2": "tafsir doc"},
        qrels={"q1": {"d1": 1.0}},
    )
    rec = compare_embedders_ab(
        benchmark=bench,
        baseline_ref="intfloat/multilingual-e5-small",
        candidate_ref="custom:e5-offline-v1",
        baseline_embedder="intfloat/multilingual-e5-small",
        candidate_embedder="custom:e5-offline-v1",
    )
    assert seen == ["intfloat/multilingual-e5-small", str(model_dir)]
    assert rec.candidate_ref == "custom:e5-offline-v1"
    assert rec.delta["mrr_at_10"] == pytest.approx(0.3)


@pytest.mark.asyncio
async def test_persist_ab_runs_against_real_0242_schema(tmp_path: Path) -> None:
    db_path = tmp_path / "compare.sqlite"
    _init_0242_sqlite(db_path)

    eval_set_id = str(uuid4())
    model_id = str(uuid4())
    db = await connect_ml_db(f"sqlite:///{db_path}", read_only=False)
    try:
        await db.execute(
            "INSERT INTO eval_sets (id, name, kind) VALUES ($1, 'ar-eval-v1', 'asr')",
            eval_set_id,
        )
        await db.execute(
            "INSERT INTO custom_models"
            " (id, slug, kind, runtime, name, base_model, local_path, sha256_tree, status)"
            " VALUES ($1, 'whisper-v1', 'stt', 'ct2', 'Whisper v1', 'base', '/m', $2, 'imported')",
            model_id,
            "a" * 64,
        )

        asr_rec = compare_asr_hypotheses_ab(
            baseline_ref="base",
            candidate_ref="custom:whisper-v1",
            references={"1": ("الحمد لله رب العالمين", "s1")},
            baseline_hyps={"1": "الحمد لله العالمين"},
            candidate_hyps={"1": "الحمد لله رب العالمين"},
        )
        base_id, cand_id = await persist_ab_runs(
            db,
            eval_set_id=eval_set_id,
            record=asr_rec,
            candidate_model_id=model_id,
        )
        assert base_id != cand_id

        cand_row = await db.fetchrow(
            "SELECT eval_set_id, model_ref, custom_model_id, baseline_run_id, metrics, sample_diffs"
            " FROM eval_runs WHERE id = $1",
            cand_id,
        )
        assert cand_row is not None
        assert str(cand_row["custom_model_id"]) == model_id
        assert str(cand_row["baseline_run_id"]) == base_id
        saved_metrics = json.loads(cand_row["metrics"])
        assert saved_metrics["delta"]["wer_norm"] < 0
        diffs = json.loads(cand_row["sample_diffs"])
        assert len(diffs) == 1 and diffs[0]["kind"] == "improvement"

        model_status = await db.fetchval("SELECT status FROM custom_models WHERE id = $1", model_id)
        assert model_status == "evaluated"
    finally:
        await db.close()
