"""Unit tests for the search-embedder dataset generator and hard-negative miner (Story 61.06)."""

from __future__ import annotations

import json
from collections.abc import Mapping
from pathlib import Path
from typing import Any

import pytest

from maktaba_pipeline.ml.embedder_dataset import (
    EmbedderExportConfig,
    GeminiQueryProvider,
    OllamaQueryProvider,
    OpenAICompatQueryProvider,
    Passage,
    export_embedder_dataset,
    mine_hard_negatives,
    parse_queries_from_text,
)


def _passage(
    pid: str,
    video_id: str,
    text: str,
    *,
    library_id: str = "lib1",
    speaker_id: str = "spk1",
    series_id: str | None = None,
) -> Passage:
    return Passage(
        id=pid,
        video_id=video_id,
        library_id=library_id,
        speaker_id=speaker_id,
        series_id=series_id,
        text=text,
    )


def test_gemini_provider_requires_terms_and_key_and_never_puts_key_in_url(
    monkeypatch: pytest.MonkeyPatch,
) -> None:
    monkeypatch.delenv("GEMINI_API_KEY", raising=False)
    with pytest.raises(ValueError, match="accept-provider-terms"):
        GeminiQueryProvider(accept_provider_terms=False)

    with pytest.raises(ValueError, match="GEMINI_API_KEY"):
        GeminiQueryProvider(accept_provider_terms=True)

    secret = "TEST_SECRET_GEMINI_KEY_XYZ"
    monkeypatch.setenv("GEMINI_API_KEY", secret)

    captured: dict[str, Any] = {}

    def fake_post(
        url: str, headers: Mapping[str, str], payload: Mapping[str, Any], timeout: float
    ) -> Mapping[str, Any]:
        captured["url"] = url
        captured["headers"] = dict(headers)
        return {
            "candidates": [{"content": {"parts": [{"text": '["أحكام الصيام", "شروط صحة الصوم"]'}]}}]
        }

    prov = GeminiQueryProvider(accept_provider_terms=True, http_post=fake_post)
    qs = prov.generate_queries(_passage("p1", "v1", "حديث عن شروط الصيام وأحكامه"), 2)
    assert qs == ["أحكام الصيام", "شروط صحة الصوم"]
    assert secret not in captured["url"]
    assert captured["headers"]["x-goog-api-key"] == secret


def test_ollama_and_openai_compat_providers_parse_replies(monkeypatch: pytest.MonkeyPatch) -> None:
    def fake_ollama(
        url: str, headers: Mapping[str, str], payload: Mapping[str, Any], timeout: float
    ) -> Mapping[str, Any]:
        assert url.endswith("/api/generate")
        return {"response": '```json\n["حكم زكاة الفطر", "وقت إخراج زكاة الفطر"]\n```'}

    ol = OllamaQueryProvider(http_post=fake_ollama)
    assert ol.generate_queries(_passage("p1", "v1", "زكاة الفطر واجبة"), 2) == [
        "حكم زكاة الفطر",
        "وقت إخراج زكاة الفطر",
    ]

    monkeypatch.setenv("MAKTABA_LLM_API_KEY", "test-openai-token")

    def fake_oai(
        url: str, headers: Mapping[str, str], payload: Mapping[str, Any], timeout: float
    ) -> Mapping[str, Any]:
        assert url.endswith("/chat/completions")
        assert headers["Authorization"] == "Bearer test-openai-token"
        return {"choices": [{"message": {"content": "1. تفسير سورة الفاتحة\n2. فضل الفاتحة"}}]}

    oai = OpenAICompatQueryProvider(model="qwen", http_post=fake_oai)
    assert oai.generate_queries(_passage("p1", "v1", "تفسير الفاتحة"), 2) == [
        "تفسير سورة الفاتحة",
        "فضل الفاتحة",
    ]
    assert parse_queries_from_text('["سؤال واحد"]', 3) == ["سؤال واحد"]


def test_mine_hard_negatives_excludes_same_video_series_and_false_negatives() -> None:
    pos = _passage("p1", "v1", "أحكام الصيام في شهر رمضان المبارك", series_id="ser1")
    pool = [
        pos,
        _passage("same-vid", "v1", "أحكام الصيام في السفر", series_id="ser2"),
        _passage("same-ser", "v2", "أحكام الصيام للمريض", series_id="ser1"),
        _passage("dup-text", "v3", "احكام الصيام في شهر رمضان المبارك"),
        _passage("too-close-vec", "v4", "الصيام في رمضان وفضله"),
        _passage("hard-neg-1", "v5", "أحكام الزكاة في شهر رمضان"),
        _passage("hard-neg-2", "v6", "فضل قيام الليل في رمضان"),
    ]
    q_vec = [1.0, 0.0]
    pool_vecs = {
        "too-close-vec": [0.99, 0.1],  # cosine > 0.99 > 0.88 ceiling -> dropped
        "hard-neg-1": [0.8, 0.6],  # cosine = 0.80 <= 0.88 -> kept
        "hard-neg-2": [0.6, 0.8],  # cosine = 0.60 <= 0.88 -> kept
    }

    negs = mine_hard_negatives(
        "أحكام الصيام في رمضان",
        pos,
        pool,
        k=4,
        query_vec=q_vec,
        pool_vectors=pool_vecs,
        max_neg_sim=0.88,
    )
    ids = [n.id for n in negs]
    assert "same-vid" not in ids
    assert "same-ser" not in ids
    assert "dup-text" not in ids
    assert "too-close-vec" not in ids
    assert ids == ["hard-neg-1", "hard-neg-2"]


def test_export_embedder_dataset_resumes_from_checkpoint_and_prevents_leakage(
    tmp_path: Path,
) -> None:
    calls: list[str] = []

    class FakeProvider:
        name = "fake"
        model = "fake-1"

        def generate_queries(self, passage: Passage, n_queries: int) -> list[str]:
            calls.append(passage.id)
            return [f"سؤال حول {passage.id}" for _ in range(n_queries)]

    long_txt = lambda topic: (  # noqa: E731
        f"هذه فقرة تعليمية مفصلة تتناول {topic} مع ذكر الأدلة الشرعية من الكتاب والسنة "
        "وأقوال أهل العلم المعتبرين في هذه المسألة المهمة."
    )
    train_passages = [
        _passage("p1", "v1", long_txt("الصيام"), library_id="fiqh"),
        _passage("p2", "v2", long_txt("الزكاة"), library_id="fiqh"),
        _passage("p3", "v3", long_txt("الحج"), library_id="fiqh"),
        # Must be excluded because v-eval is in eval_passages:
        _passage("p-leak", "v-eval", long_txt("الصلاة"), library_id="fiqh"),
    ]
    eval_passages = [
        _passage("e1", "v-eval", long_txt("الصلاة"), library_id="fiqh"),
    ]

    out_dir = tmp_path / "embedder-export"
    cfg = EmbedderExportConfig(
        provider="ollama",
        model="fake-1",
        queries_per_passage=2,
        hard_negatives=2,
        output_format="jsonl",
    )
    m1 = export_embedder_dataset(
        train_passages=train_passages,
        eval_passages=eval_passages,
        out_dir=out_dir,
        provider=FakeProvider(),
        config=cfg,
    )
    assert m1.leakage_check_passed is True
    assert m1.train_triplets == 6  # 3 clean train passages * 2 queries
    assert m1.eval_queries == 2
    assert m1.eval_corpus == 1
    assert len(calls) == 4  # p1, p2, p3, e1 (not p-leak)

    # Verify manifest and files exist and contain no leaked eval video in train_triplets.jsonl
    train_lines = [
        json.loads(ln)
        for ln in (out_dir / "train_triplets.jsonl").read_text(encoding="utf-8").splitlines()
        if ln.strip()
    ]
    assert all(r["video_id"] != "v-eval" for r in train_lines)
    assert all(len(r["negatives"]) == 2 for r in train_lines)

    # Second run resumes from .checkpoint.jsonl with ZERO additional LLM calls!
    calls.clear()
    m2 = export_embedder_dataset(
        train_passages=train_passages,
        eval_passages=eval_passages,
        out_dir=out_dir,
        provider=FakeProvider(),
        config=cfg,
    )
    assert calls == []
    assert m2.train_triplets == m1.train_triplets
