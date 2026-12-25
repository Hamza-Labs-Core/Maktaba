"""Search query translation (story 5.8): a short query, Arabic to English or English to
Arabic, on the home, for cross-language keyword search.

The API translates each search's query once (and caches it, in-process and in
``search_translations``) and searches the keyword indexes with the query or its
translation. It asks this side through the gRPC ``Translate`` RPC, naming the model it
expects (:data:`MODELS`): a query never leaves the home.

The models are Helsinki-NLP's opus-mt ar-en and en-ar (Marian, Apache-2.0), run by
CTranslate2 in int8 on the CPU: about 78 MB on disk and 150-200 MB of memory each once
loaded, a few tens of milliseconds a query. They are converted here, once, from the
official repositories pinned to a commit (:class:`ModelSpec`), into
``$MAKTABA_MODELS_DIR/translate/`` (the conversion reads the PyTorch weights with
transformers and torch, which the ``search`` extra installs for sentence-transformers;
about 600 MB downloaded and 1 GB of memory, once). Text is split and joined with
SentencePiece, the models' own ``source.spm`` / ``target.spm``.

Loading is lazy and never blocks a query: the first call starts it in a thread and
answers :class:`TranslatorLoading` at once (the API searches without the translation and
says so), and later calls translate once the model is ready. A failed load is retried
after :data:`RETRY_AFTER` seconds; until then calls answer "not configured", which the
API takes as unavailable and backs off.
"""

from __future__ import annotations

import importlib
import importlib.util
import shutil
import threading
import time
from collections.abc import Callable
from dataclasses import dataclass
from pathlib import Path
from typing import Any, Protocol

from ..log import get_logger
from ..models.storage import Storage

__all__ = [
    "MODELS",
    "RETRY_AFTER",
    "ModelSpec",
    "QueryTranslators",
    "Translator",
    "TranslatorLoading",
    "TranslatorUnavailable",
    "translate_available",
]

_log = get_logger()

#: seconds before a failed load is tried again
RETRY_AFTER = 600.0

#: the longest query translated (characters); the API sends at most 200 runes
MAX_QUERY_CHARS = 400

#: the longest translation (tokens): a query is a few words
MAX_DECODING_LENGTH = 64

_COMPLETE = ".maktaba-complete"


@dataclass(frozen=True, slots=True)
class ModelSpec:
    """One direction's model: the id the API names it by (its cache key), the Hugging
    Face repository and commit it is converted from, and the token a multi-target model
    needs before the source (en-ar: ``>>ara<<``)."""

    id: str
    repo: str
    revision: str
    source_prefix: str | None = None

    @property
    def dirname(self) -> str:
        return self.repo.replace("/", "--") + "--ct2-int8"


#: the model of each (source, target): exactly the API's translateModels
#: (api/internal/handlers/search/translate.go). A new model is a new id.
MODELS: dict[tuple[str, str], ModelSpec] = {
    ("ar", "en"): ModelSpec(
        id="Helsinki-NLP/opus-mt-ar-en@ct2-int8",
        repo="Helsinki-NLP/opus-mt-ar-en",
        revision="c5b2a50db78d6be98ae207223f8d4f63bc7a0ff1",
    ),
    ("en", "ar"): ModelSpec(
        id="Helsinki-NLP/opus-mt-en-ar@ct2-int8",
        repo="Helsinki-NLP/opus-mt-en-ar",
        revision="03087980e8ce753d64b3248ed0a912444545b840",
        source_prefix=">>ara<<",
    ),
}

#: what the conversion reads from a repository (no TF, no Rust weights)
_SNAPSHOT_FILES = [
    "config.json",
    "generation_config.json",
    "pytorch_model.bin",
    "source.spm",
    "target.spm",
    "tokenizer_config.json",
    "vocab.json",
]


class TranslatorLoading(RuntimeError):
    """The model is still loading: search without the translation this time."""

    def __init__(self, model: str) -> None:
        super().__init__(f"translation model loading ({model})")


class TranslatorUnavailable(RuntimeError):
    """No translation model: the extra is not installed, or the model failed to load."""


def translate_available() -> bool:
    """True when CTranslate2 and SentencePiece are installed (found, not imported)."""
    return all(importlib.util.find_spec(m) is not None for m in ("ctranslate2", "sentencepiece"))


class Translator(Protocol):
    """A loaded model: tokens in, tokens out (CTranslate2's ``Translator``)."""

    def translate_batch(self, source: list[list[str]], **kwargs: Any) -> list[Any]: ...


class Pieces(Protocol):
    """A SentencePiece model."""

    def encode(self, text: str, out_type: type) -> list[str]: ...

    def decode(self, pieces: list[str]) -> str: ...


@dataclass(slots=True)
class _Loaded:
    model: Translator
    source: Pieces
    target: Pieces


#: ``(spec, directory) -> loaded model``: the default converts if needed and loads
Loader = Callable[[ModelSpec, Path], _Loaded]


class _Direction:
    """One direction's model, loaded once in a thread on first use."""

    def __init__(self, spec: ModelSpec, root: Path, loader: Loader, clock: Callable[[], float]):
        self.spec = spec
        self._dir = root / spec.dirname
        self._loader = loader
        self._clock = clock
        self._lock = threading.Lock()
        self._loaded: _Loaded | None = None
        self._loading = False
        self._failed_at: float | None = None
        self._failure = ""
        self._run_lock = threading.Lock()

    def _load(self) -> None:
        try:
            loaded = self._loader(self.spec, self._dir)
        except Exception as exc:  # noqa: BLE001 — any failure leaves the search without it
            _log.warning("translate_model_load_failed", model=self.spec.id, reason=str(exc))
            with self._lock:
                self._loading, self._failed_at, self._failure = False, self._clock(), str(exc)
            return
        _log.info("translate_model_ready", model=self.spec.id)
        with self._lock:
            self._loaded, self._loading, self._failed_at = loaded, False, None

    def ready(self, *, wait: bool = False) -> _Loaded:
        """The loaded model; starts loading it (in a thread) and raises
        :class:`TranslatorLoading` when it is not loaded yet, or
        :class:`TranslatorUnavailable` while a failed load waits for its retry."""
        with self._lock:
            if self._loaded is not None:
                return self._loaded
            if self._failed_at is not None and self._clock() - self._failed_at < RETRY_AFTER:
                raise TranslatorUnavailable(
                    f"translation backend not configured (model failed to load: {self._failure})"
                )
            start = not self._loading
            self._loading = True
        if start:
            if wait:
                self._load()
            else:
                threading.Thread(
                    target=self._load, name=f"translate-load-{self.spec.dirname}", daemon=True
                ).start()
        if wait:
            return self.ready()
        raise TranslatorLoading(self.spec.id)

    def translate(self, text: str) -> str:
        loaded = self.ready()
        pieces = loaded.source.encode(text, out_type=str)
        if self.spec.source_prefix:
            pieces = [self.spec.source_prefix, *pieces]
        pieces.append("</s>")
        with self._run_lock:  # one query at a time per model: a short call, little CPU
            result = loaded.model.translate_batch(
                [pieces], beam_size=4, max_decoding_length=MAX_DECODING_LENGTH
            )
        hyp = list(result[0].hypotheses[0]) if result and result[0].hypotheses else []
        return _clean(loaded.target.decode([p for p in hyp if p != "</s>"]))


#: what the models put around a short answer ("Patience.", "« الصلاة »"): no word to search
_EDGE_PUNCTUATION = " \t\n.,;:!?\"'«»“”‘’()[]؟،؛"


def _clean(text: str) -> str:
    """A translation without the punctuation around it."""
    return text.strip(_EDGE_PUNCTUATION)


def _convert(spec: ModelSpec, out: Path) -> None:
    """Convert ``spec``'s pinned repository to CTranslate2 int8 in ``out`` (atomically:
    a crash leaves no half-written model that looks finished)."""
    hub = importlib.import_module("huggingface_hub")
    converters = importlib.import_module("ctranslate2.converters")
    tmp = out.with_name(out.name + ".converting")
    download = out.with_name(out.name + ".download")
    shutil.rmtree(tmp, ignore_errors=True)
    tmp.parent.mkdir(parents=True, exist_ok=True)
    try:
        # public repositories: no token, so a stale one saved on the machine cannot refuse
        # it; into a folder of its own, removed after: the PyTorch weights (300 MB) are
        # only the conversion's input
        snap = hub.snapshot_download(
            spec.repo,
            revision=spec.revision,
            allow_patterns=_SNAPSHOT_FILES,
            token=False,
            cache_dir=str(download),
        )
        converters.TransformersConverter(snap, copy_files=["source.spm", "target.spm"]).convert(
            str(tmp), quantization="int8", force=True
        )
    finally:
        shutil.rmtree(download, ignore_errors=True)
    (tmp / _COMPLETE).write_text(spec.id, encoding="utf-8")
    shutil.rmtree(out, ignore_errors=True)
    tmp.rename(out)


def default_loader(spec: ModelSpec, path: Path) -> _Loaded:
    """Convert the model when ``path`` holds no finished conversion, then load it with
    SentencePiece on the CPU in int8."""
    if not (path / _COMPLETE).exists():
        if importlib.util.find_spec("transformers") is None:
            raise TranslatorUnavailable(
                "translation backend not configured (converting the model needs the search extra)"
            )
        _log.info("translate_model_converting", model=spec.id, revision=spec.revision)
        _convert(spec, path)
    ct2 = importlib.import_module("ctranslate2")
    spm = importlib.import_module("sentencepiece")
    model = ct2.Translator(
        str(path), device="cpu", compute_type="int8", inter_threads=1, intra_threads=2
    )
    return _Loaded(
        model=model,
        source=spm.SentencePieceProcessor(model_file=str(path / "source.spm")),
        target=spm.SentencePieceProcessor(model_file=str(path / "target.spm")),
    )


class QueryTranslators:
    """The translation models of every direction in :data:`MODELS`, each loaded on its
    first query."""

    def __init__(
        self,
        *,
        root: Path | None = None,
        loader: Loader | None = None,
        clock: Callable[[], float] = time.monotonic,
    ) -> None:
        base = (root if root is not None else Storage().models_dir()) / "translate"
        self._directions = {
            pair: _Direction(spec, base, loader or default_loader, clock)
            for pair, spec in MODELS.items()
        }

    def spec(self, source: str, target: str) -> ModelSpec | None:
        d = self._directions.get((source, target))
        return d.spec if d is not None else None

    def translate(self, q: str, source: str, target: str) -> str:
        """``q`` in ``target``; raises :class:`TranslatorLoading` while the model loads."""
        d = self._directions.get((source, target))
        if d is None:
            raise ValueError(f"translate: no model for {source} to {target}")
        return d.translate(q[:MAX_QUERY_CHARS])

    def load(self, source: str, target: str) -> None:
        """Load a direction's model now, in this thread (tests, and a warm-up)."""
        self._directions[(source, target)].ready(wait=True)
