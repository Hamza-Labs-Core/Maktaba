"""Search query translation (story 5.8): the translator with a fake model, its lazy load,
its failure and retry, and the gRPC ``Translate`` method."""

from __future__ import annotations

import importlib
import importlib.util
import json
import threading
from pathlib import Path
from typing import Any

import pytest

from maktaba_pipeline.grpc_server import PipelineService, _dispatch, default_translate_backend
from maktaba_pipeline.search import translate as tr
from maktaba_pipeline.search.translate import (
    MODELS,
    ModelSpec,
    QueryTranslators,
    TranslatorLoading,
    TranslatorUnavailable,
)


class FakePieces:
    """Splits on spaces; joins SentencePiece's ``▁`` pieces back."""

    def encode(self, text: str, out_type: type) -> list[str]:
        assert out_type is str
        return ["▁" + w for w in text.split()]

    def decode(self, pieces: list[str]) -> str:
        return "".join(pieces).replace("▁", " ").strip()


class FakeHypothesis:
    def __init__(self, tokens: list[str]) -> None:
        self.hypotheses = [tokens]


class FakeModel:
    """Translates word by word from a table; records what it was given."""

    def __init__(self, table: dict[str, str]) -> None:
        self.table = table
        self.calls: list[list[str]] = []

    def translate_batch(self, source: list[list[str]], **kwargs: Any) -> list[FakeHypothesis]:
        assert kwargs["max_decoding_length"] == tr.MAX_DECODING_LENGTH
        self.calls.append(source[0])
        words = [p.lstrip("▁") for p in source[0] if not p.startswith(">>") and p != "</s>"]
        return [FakeHypothesis(["▁" + self.table.get(w, w) for w in words] + ["</s>"])]


def fake_loader(
    models: dict[str, FakeModel],
    *,
    fail: list[str] | None = None,
    gate: threading.Event | None = None,
) -> Any:
    loads: list[str] = []

    def load(spec: ModelSpec, path: Path) -> Any:
        loads.append(spec.id)
        if gate is not None:
            gate.wait(5)
        if fail:
            raise RuntimeError(fail.pop(0))
        return tr._Loaded(model=models[spec.id], source=FakePieces(), target=FakePieces())

    load.loads = loads  # type: ignore[attr-defined]
    return load


AR_EN = MODELS[("ar", "en")]
EN_AR = MODELS[("en", "ar")]


def test_the_models_are_the_apis() -> None:
    """The ids are the API's translateModels (its cache key) and each repo is pinned."""
    assert AR_EN.id == "Helsinki-NLP/opus-mt-ar-en@ct2-int8"
    assert EN_AR.id == "Helsinki-NLP/opus-mt-en-ar@ct2-int8"
    assert EN_AR.source_prefix == ">>ara<<" and AR_EN.source_prefix is None
    for spec in MODELS.values():
        assert len(spec.revision) == 40 and spec.repo.startswith("Helsinki-NLP/")
    api = Path(__file__).resolve().parents[3] / "api/internal/handlers/search/translate.go"
    for spec in MODELS.values():
        assert f'"{spec.id}"' in api.read_text(encoding="utf-8")


def test_translates_once_loaded_with_the_target_token(tmp_path: Path) -> None:
    models = {
        EN_AR.id: FakeModel({"patience": "الصبر"}),
        AR_EN.id: FakeModel({"الصبر": "patience"}),
    }
    loader = fake_loader(models)
    t = QueryTranslators(root=tmp_path, loader=loader)
    t.load("en", "ar")
    assert t.translate("patience", "en", "ar") == "الصبر"
    # en-ar is multi-target: the source starts with the target token, ends with </s>
    assert models[EN_AR.id].calls[0] == [">>ara<<", "▁patience", "</s>"]
    t.load("ar", "en")
    assert t.translate("الصبر", "ar", "en") == "patience"
    assert models[AR_EN.id].calls[0] == ["▁الصبر", "</s>"]
    # each model loads once
    t.translate("patience", "en", "ar")
    assert loader.loads == [EN_AR.id, AR_EN.id]
    with pytest.raises(ValueError):
        t.translate("x", "fr", "en")


def test_the_first_call_starts_the_load_and_does_not_wait(tmp_path: Path) -> None:
    """A search never waits for the model: the first call answers loading at once, the
    load runs in a thread, and a call after it translates."""
    gate = threading.Event()
    loader = fake_loader({EN_AR.id: FakeModel({"patience": "الصبر"})}, gate=gate)
    t = QueryTranslators(root=tmp_path, loader=loader)
    with pytest.raises(TranslatorLoading, match="loading"):
        t.translate("patience", "en", "ar")
    with pytest.raises(TranslatorLoading):
        t.translate("patience", "en", "ar")  # still loading: no second load
    gate.set()
    for th in threading.enumerate():
        if th.name.startswith("translate-load-"):
            th.join(5)
    assert t.translate("patience", "en", "ar") == "الصبر"
    assert loader.loads == [EN_AR.id]


def test_a_failed_load_is_unavailable_until_its_retry(tmp_path: Path) -> None:
    now = [1000.0]
    loader = fake_loader({EN_AR.id: FakeModel({"patience": "الصبر"})}, fail=["no network"])
    t = QueryTranslators(root=tmp_path, loader=loader, clock=lambda: now[0])
    with pytest.raises(TranslatorUnavailable, match="not configured.*no network"):
        t.load("en", "ar")
    with pytest.raises(TranslatorUnavailable):
        t.translate("patience", "en", "ar")
    assert loader.loads == [EN_AR.id]
    now[0] += tr.RETRY_AFTER + 1
    t.load("en", "ar")
    assert t.translate("patience", "en", "ar") == "الصبر"


def test_the_default_loader_converts_once_then_loads(
    tmp_path: Path, monkeypatch: pytest.MonkeyPatch
) -> None:
    """Without a finished conversion it converts (atomically, from the pinned revision),
    and a finished one is loaded as it is."""
    converted: list[tuple[str, str]] = []

    def fake_convert(spec: ModelSpec, out: Path) -> None:
        converted.append((spec.repo, spec.revision))
        out.mkdir(parents=True)
        (out / tr._COMPLETE).write_text(spec.id, encoding="utf-8")

    class FakeCT2:
        @staticmethod
        def Translator(path: str, **kw: Any) -> str:  # noqa: N802 — CTranslate2's name
            assert kw["compute_type"] == "int8" and kw["device"] == "cpu"
            return "model:" + path

    class FakeSPM:
        @staticmethod
        def SentencePieceProcessor(model_file: str) -> str:  # noqa: N802
            return "spm:" + Path(model_file).name

    real_import = importlib.import_module
    monkeypatch.setattr(tr, "_convert", fake_convert)
    monkeypatch.setattr(
        importlib,
        "import_module",
        lambda name: (
            {"ctranslate2": FakeCT2, "sentencepiece": FakeSPM}.get(name) or real_import(name)
        ),
    )
    monkeypatch.setattr(importlib.util, "find_spec", lambda name: object())
    path = tmp_path / EN_AR.dirname
    loaded = tr.default_loader(EN_AR, path)
    assert (str(loaded.source), str(loaded.target)) == ("spm:source.spm", "spm:target.spm")
    assert converted == [(EN_AR.repo, EN_AR.revision)]
    tr.default_loader(EN_AR, path)
    assert len(converted) == 1, "a finished conversion is not converted again"


def test_the_default_loader_without_transformers_is_unavailable(
    tmp_path: Path, monkeypatch: pytest.MonkeyPatch
) -> None:
    monkeypatch.setattr(importlib.util, "find_spec", lambda name: None)
    with pytest.raises(TranslatorUnavailable, match="not configured"):
        tr.default_loader(AR_EN, tmp_path / AR_EN.dirname)


async def _call(service: PipelineService, payload: dict[str, Any]) -> dict[str, Any]:
    raw = await _dispatch(json.dumps(payload).encode(), service.translate)
    out: dict[str, Any] = json.loads(raw)
    return out


@pytest.mark.asyncio
async def test_the_translate_rpc(tmp_path: Path) -> None:
    models = {EN_AR.id: FakeModel({"patience": "الصبر"}), AR_EN.id: FakeModel({})}
    t = QueryTranslators(root=tmp_path, loader=fake_loader(models))
    t.load("en", "ar")
    backend = default_translate_backend(t)
    assert backend is not None
    service = PipelineService(translate=backend)
    ok = {"q": " patience ", "source": "en", "target": "ar", "model": EN_AR.id}
    assert await _call(service, ok) == {"text": "الصبر", "model": EN_AR.id}
    # another model than the one served: refused, so a cache never holds a stranger's
    assert "not served" in (await _call(service, {**ok, "model": "other"}))["error"]
    assert "ar and en" in (await _call(service, {**ok, "source": "fr"}))["error"]
    assert "q is required" in (await _call(service, {**ok, "q": " "}))["error"]
    # ar-en not loaded yet: answers loading at once (the API searches without it)
    ar = {"q": "الصبر", "source": "ar", "target": "en", "model": AR_EN.id}
    loading = await _call(service, ar)
    assert "loading" in loading["error"]
    # no backend (the extra not installed): not configured, which the API backs off from
    none = await _call(PipelineService(), ok)
    assert "not configured" in none["error"]


def test_no_backend_without_ctranslate2(monkeypatch: pytest.MonkeyPatch) -> None:
    monkeypatch.setattr(tr, "translate_available", lambda: False)
    assert default_translate_backend() is None


def test_the_punctuation_around_a_translation_goes(tmp_path: Path) -> None:
    """The models end a short answer with a full stop and quote some ("Patience.",
    "« الصلاة الليلية » ."): the search shows and searches the words only."""
    assert tr._clean("Patience.") == "Patience"
    assert tr._clean("« الصلاة الليلية » .") == "الصلاة الليلية"
    assert tr._clean("Dawn prayer.") == "Dawn prayer"
    assert tr._clean("St. John's") == "St. John's"
    model = FakeModel({"patience": "الصبر."})
    t = QueryTranslators(root=tmp_path, loader=fake_loader({EN_AR.id: model}))
    t.load("en", "ar")
    assert t.translate("patience", "en", "ar") == "الصبر"
