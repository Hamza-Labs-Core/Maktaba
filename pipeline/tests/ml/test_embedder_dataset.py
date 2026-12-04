"""Unit tests for the search-embedder dataset generator and hard-negative miner (Story 61.06)."""

from __future__ import annotations

import json
from collections.abc import Mapping
from pathlib import Path
from typing import Any

import pytest

from maktaba_pipeline.ml.asr_dataset import LeakageError
from maktaba_pipeline.ml.embedder_dataset import (
    EmbedderExportConfig,
    GeminiQueryProvider,
    HardNegativeIndex,
    OllamaQueryProvider,
    OpenAICompatQueryProvider,
    Passage,
    assert_no_embedder_leakage,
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


def _long_txt(topic: str) -> str:
    return (
        f"هذه فقرة تعليمية مفصلة تتناول {topic} مع ذكر الأدلة الشرعية من الكتاب والسنة "
        "وأقوال أهل العلم المعتبرين في هذه المسألة المهمة."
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


def test_gemini_provider_is_refused_offline(monkeypatch: pytest.MonkeyPatch) -> None:
    from maktaba_pipeline import offline

    monkeypatch.setenv("GEMINI_API_KEY", "k")
    monkeypatch.setenv("MAKTABA_OFFLINE", "1")
    with pytest.raises(offline.Offline):
        GeminiQueryProvider(accept_provider_terms=True)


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


def test_hard_negative_index_reuses_precomputed_postings() -> None:
    pool = [
        _passage(f"p-{i}", f"v-{i}", f"درس عن موضوع مختلف رقم {i} في التاريخ العام")
        for i in range(400)
    ]
    pos = _passage("pos", "v-pos", "أحكام الزكاة في الإسلام وشروطها")
    target = _passage("target", "v-target", "مصارف الزكاة الثمانية في الفقه")
    pool.extend([pos, target])

    idx = HardNegativeIndex(pool)
    negs = idx.mine("مصارف الزكاة", pos, k=2)
    assert negs[0].id == "target"


def test_embedder_leakage_guard_checks_missing_holdout_speakers_and_series(tmp_path: Path) -> None:
    class DummyProv:
        name = "ollama"
        model = "m1"

        def generate_queries(self, passage: Passage, n_queries: int) -> list[str]:
            return [f"q {passage.id}"]

    train_p = [_passage("p1", "v1", _long_txt("الصيام"), speaker_id="spk-a")]
    with pytest.raises(LeakageError, match="no holdout source"):
        export_embedder_dataset(
            train_passages=train_p,
            eval_passages=[],
            out_dir=tmp_path / "no-ho",
            provider=DummyProv(),
            config=EmbedderExportConfig(output_format="jsonl"),
        )

    eval_p = [_passage("e1", "v-eval", _long_txt("الصلاة"), speaker_id="spk-e", series_id="ser-e")]
    with pytest.raises(LeakageError, match="speaker leakage"):
        assert_no_embedder_leakage(
            [_passage("p2", "v2", _long_txt("الحج"), speaker_id="spk-e")], eval_p
        )
    with pytest.raises(LeakageError, match="series leakage"):
        assert_no_embedder_leakage(
            [_passage("p3", "v3", _long_txt("الحج"), speaker_id="spk-x", series_id="ser-e")],
            eval_p,
        )


def test_export_embedder_checkpoint_keys_and_skips_empties(tmp_path: Path) -> None:
    calls: list[str] = []
    fail_once: set[str] = {"p2"}

    class FakeProvider:
        def __init__(self, name: str = "ollama", model: str = "fake-1") -> None:
            self.name = name
            self.model = model

        def generate_queries(self, passage: Passage, n_queries: int) -> list[str]:
            calls.append(passage.id)
            if passage.id in fail_once:
                fail_once.remove(passage.id)
                return []  # Simulate transient parse failure -> must NOT be checkpointed!
            return [f"سؤال حول {passage.id}" for _ in range(n_queries)]

    train_passages = [
        _passage("p1", "v1", _long_txt("الصيام"), library_id="fiqh", speaker_id="spk-1"),
        _passage("p2", "v2", _long_txt("الزكاة"), library_id="fiqh", speaker_id="spk-2"),
        _passage("p3", "v3", _long_txt("الحج"), library_id="fiqh", speaker_id="spk-3"),
        _passage("p-leak", "v-eval", _long_txt("الصلاة"), library_id="fiqh", speaker_id="spk-4"),
        _passage("p-spk-leak", "v4", _long_txt("الوضوء"), library_id="fiqh", speaker_id="spk-eval"),
    ]
    eval_passages = [
        _passage("e1", "v-eval", _long_txt("الصلاة"), library_id="fiqh", speaker_id="spk-eval"),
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
    assert m1.holdout_count >= 2
    assert len(m1.holdout_sha256) == 64
    # p2 returned [] so only p1 and p3 produced triplets (4 triplets)
    assert m1.train_triplets == 4
    assert m1.eval_queries == 2
    assert m1.eval_corpus == 1
    assert set(calls) == {"p1", "p2", "p3", "e1"}

    train_lines = [
        json.loads(ln)
        for ln in (out_dir / "train_triplets.jsonl").read_text(encoding="utf-8").splitlines()
        if ln.strip()
    ]
    assert all(r["video_id"] != "v-eval" for r in train_lines)
    assert all(r["speaker_id"] != "spk-eval" for r in train_lines)
    assert all(len(r["negatives"]) == 2 for r in train_lines)

    # Second run resumes from checkpoint: only p2 (which had returned []) is retried!
    calls.clear()
    m2 = export_embedder_dataset(
        train_passages=train_passages,
        eval_passages=eval_passages,
        out_dir=out_dir,
        provider=FakeProvider(),
        config=cfg,
    )
    assert calls == ["p2"]
    assert m2.train_triplets == 6

    # Third run with identical config hits checkpoint for every passage -> 0 LLM calls.
    calls.clear()
    export_embedder_dataset(
        train_passages=train_passages,
        eval_passages=eval_passages,
        out_dir=out_dir,
        provider=FakeProvider(),
        config=cfg,
    )
    assert calls == []

    # Changing model invalidates checkpoint key -> regenerates all 4 passages!
    calls.clear()
    cfg2 = EmbedderExportConfig(
        provider="ollama",
        model="fake-2",
        queries_per_passage=2,
        hard_negatives=2,
        output_format="jsonl",
    )
    export_embedder_dataset(
        train_passages=train_passages,
        eval_passages=eval_passages,
        out_dir=out_dir,
        provider=FakeProvider(model="fake-2"),
        config=cfg2,
    )
    assert set(calls) == {"p1", "p2", "p3", "e1"}
