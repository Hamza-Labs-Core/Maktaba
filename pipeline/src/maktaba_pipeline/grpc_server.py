"""Pipeline gRPC server (architecture §9.9 / Story 7.18).

The API talks to the pipeline over a small gRPC surface:

- ``Embed(EmbedRequest) -> EmbedResponse`` — embed a text snippet for
  semantic search (Story 5.4), as an e5 query (``"query: "`` prefix).
- ``EmbedTexts({texts}) -> {model, vectors}`` — embed up to 64 texts as e5 passages for
  a plugin's ``compute.embed`` (Epic 54, story 54.21), with the same model semantic search
  uses. Never logs the texts.
- ``SemanticSearch({q, k, library_ids}) -> {hits: [...]}`` — embed the
  query and return the top-k transcript segments from the vector index
  the engine ``index`` stage writes (segment_id, video_id, start_sec,
  end_sec, score), filtered by library when ``library_ids`` is given.
- ``Translate({q, source, target, model}) -> {text, model}`` — translate a search query
  between Arabic and English with a local model (story 5.8, search/translate.py), for
  cross-language keyword search; the API names the model it expects and caches the
  answer. Answers ``translation model loading`` while the model loads (the API searches
  without it). Never logs the query.
- ``ListBackends(Empty) -> BackendList`` — enumerate registered STT
  backends with availability + cost metadata (Story 7.15 AC-4).
- ``ExtractEmbeddedSubtitle(ExtractRequest) -> ExtractResponse`` —
  pull one embedded subtitle stream out of the source container by
  index (Story 4.x / 7.x).

The server is implemented with :mod:`grpcio`'s generic RPC handler
interface. Until the ``shared/proto/pipeline.proto`` source-of-truth
proto file lands (Story 7.18 plan §6), this module ships a stable
JSON-on-the-wire shim: each method's request and response are
JSON-encoded bytes carrying flat dictionaries. The API's typed Go
client matches the wire shape; a future migration can switch to
protobuf without changing the service name or method names.

Operators set ``MAKTABA_PIPELINE_GRPC_ADDR`` (e.g. ``0.0.0.0:50051``)
and the worker daemon starts the server in parallel with the claim
loop.
"""

from __future__ import annotations

import asyncio
import functools
import inspect
import json
import os
import tempfile
import time
import wave
from collections.abc import Awaitable, Callable
from typing import Any

from .engine.paths import to_local
from .log import bind_request_id, get_logger
from .models.service import ModelService
from .stt.protocol import Segment, TranscriptionHints
from .stt.registry import BackendRegistry

__all__ = [
    "PIPELINE_SERVICE_NAME",
    "PipelineService",
    "SemanticSearchFn",
    "TranslateFn",
    "default_search_backends",
    "default_translate_backend",
    "serve_grpc",
]


_log = get_logger()

PIPELINE_SERVICE_NAME = "maktaba.pipeline.v1.Pipeline"

#: ``(query, k, library_ids) -> hits`` (each hit a flat JSON dict)
#: ``(query, k, library_ids, languages) -> hits`` (each hit a flat JSON dict)
SemanticSearchFn = Callable[[str, int, list[str], list[str]], Awaitable[list[dict[str, Any]]]]

#: ``(query, source, target) -> (model id, translation)`` (story 5.8)
TranslateFn = Callable[[str, str, str], Awaitable[tuple[str, str]]]

#: most hits one SemanticSearch call returns
MAX_SEMANTIC_K = 200

#: a plugin's compute.embed call (story 54.21 §1): at most this many texts of at most this
#: many characters (the API checks first; this side holds the same line)
MAX_EMBED_TEXTS = 64
MAX_EMBED_CHARS = 2000

#: ``texts -> (model id, vectors)``: passages embedded with semantic search's model
EmbedTextsFn = Callable[[list[str]], Awaitable[tuple[str, list[list[float]]]]]


#: the in-band error of Embed and SemanticSearch while ``search.semantic`` is off (Epic 51,
#: story 51.06): the API answers as it does with no index, and does not retry
SEMANTIC_OFF = "component_off:search.semantic"


def _semantic_on() -> bool:
    from .components.runner import gate_open

    return gate_open("search.semantic")


def _identity_serializer(value: bytes) -> bytes:
    return value


def _identity_deserializer(value: bytes) -> bytes:
    return value


async def _segment_stream(backend: Any, audio: str, language: str | None) -> Any:
    """Iterate a backend's transcription, tolerating both shapes.

    The canonical caller (``stt.transcribe``) calls
    ``backend.transcribe(...)`` and iterates the result directly, but
    some backends define ``transcribe`` as an async function returning
    the iterator. Awaiting only when needed handles both without the
    caller caring which.
    """
    stream = backend.transcribe(audio, language, TranscriptionHints())
    if inspect.isawaitable(stream):
        stream = await stream
    async for seg in stream:
        yield seg


def _segment_to_dict(seg: Segment) -> dict[str, Any]:
    """Flatten a Segment onto the wire shape the Go client decodes.

    ``final`` is always True here: the JSON shim delivers the whole
    transcript at once, so every segment is final by the time the Go
    client sees it.
    """
    return {
        "seq": seg.seq,
        "start_sec": seg.start_sec,
        "end_sec": seg.end_sec,
        "text": seg.text,
        "speaker": seg.speaker or "",
        "final": True,
    }


@functools.lru_cache(maxsize=1)
def _bundled_sample_path() -> str:
    """Return a path to a 5-second mono 16 kHz WAV sample for STTTest.

    Rather than ship a binary fixture, we synthesise 5 s of silence with
    the stdlib ``wave`` module (no ffmpeg dependency) the first time
    STTTest runs, then cache the path for the process lifetime. The
    sample's purpose is to prove the backend decodes + runs end to end,
    not to assert recognised words, so silence is sufficient.
    """
    fd, path = tempfile.mkstemp(prefix="maktaba_stt_sample_", suffix=".wav")
    os.close(fd)
    frame_rate = 16000
    seconds = 5
    with wave.open(path, "wb") as w:
        w.setnchannels(1)
        w.setsampwidth(2)  # 16-bit PCM
        w.setframerate(frame_rate)
        w.writeframes(b"\x00\x00" * frame_rate * seconds)
    return path


class PipelineService:
    """Pure-Python service implementation used by the gRPC handlers.

    Construct with optional ``embedder`` / ``stt_registry`` / ``subtitle_extractor``
    overrides so unit tests can drive each method without touching the
    real backends.
    """

    def __init__(
        self,
        *,
        embedder: Callable[[str], Awaitable[list[float]]] | None = None,
        stt_registry: BackendRegistry | None = None,
        subtitle_extractor: Callable[[str, int], Awaitable[str]] | None = None,
        transcriber: Callable[[str, str | None], Awaitable[list[dict[str, Any]]]] | None = None,
        model_service: ModelService | None = None,
        plan_preview: Any | None = None,
        semantic: SemanticSearchFn | None = None,
        embed_texts: EmbedTextsFn | None = None,
        translate: TranslateFn | None = None,
    ) -> None:
        self._embedder = embedder
        self._translate = translate
        self._embed_texts = embed_texts
        self._semantic = semantic
        self._stt_registry = stt_registry if stt_registry is not None else BackendRegistry()
        self._subtitle_extractor = subtitle_extractor
        # transcriber overrides the default registry-driven STT walk so
        # unit tests can return canned segments without a model; the
        # default path (``_default_transcribe``) selects a ready backend
        # from ``stt_registry`` and streams its segments.
        self._transcriber = transcriber
        self.model_service = model_service if model_service is not None else ModelService()
        # the control centre's plan preview (engine.plan_preview.PlanPreview); None when this
        # process has no database to plan from
        self._plan_preview = plan_preview

    async def embed(self, payload: dict[str, Any]) -> dict[str, Any]:
        if not _semantic_on():
            return {"error": SEMANTIC_OFF}
        text = payload.get("text")
        if not isinstance(text, str) or not text:
            raise ValueError("embed: text is required")
        if self._embedder is None:
            raise RuntimeError("embedder backend not configured")
        vector = await self._embedder(text)
        return {"vector": list(vector)}

    async def embed_texts(self, payload: dict[str, Any]) -> dict[str, Any]:
        if not _semantic_on():
            return {"error": SEMANTIC_OFF}
        texts = payload.get("texts")
        if not isinstance(texts, list) or not texts or not all(isinstance(t, str) for t in texts):
            raise ValueError("embed_texts: texts is a list of strings")
        if len(texts) > MAX_EMBED_TEXTS or any(len(t) > MAX_EMBED_CHARS for t in texts):
            raise ValueError("embed_texts: at most 64 texts of at most 2000 characters")
        if self._embed_texts is None:
            raise RuntimeError("embedder backend not configured")
        model, vectors = await self._embed_texts(list(texts))
        return {"model": model, "vectors": [list(v) for v in vectors]}

    async def semantic_search(self, payload: dict[str, Any]) -> dict[str, Any]:
        if not _semantic_on():
            return {"error": SEMANTIC_OFF}
        q = payload.get("q")
        if not isinstance(q, str) or not q.strip():
            raise ValueError("semantic_search: q is required")
        k = payload.get("k", 50)
        if isinstance(k, bool) or not isinstance(k, int) or k <= 0:
            raise ValueError("semantic_search: k must be a positive integer")
        libs = payload.get("library_ids") or []
        if not isinstance(libs, list) or not all(isinstance(x, str) for x in libs):
            raise ValueError("semantic_search: library_ids must be a list of strings")
        if self._semantic is None:
            raise RuntimeError("semantic search backend not configured")
        langs = payload.get("languages") or []
        if not isinstance(langs, list) or not all(isinstance(x, str) for x in langs):
            raise ValueError("semantic_search: languages must be a list of strings")
        hits = await self._semantic(q.strip(), min(k, MAX_SEMANTIC_K), list(libs), list(langs))
        return {"hits": hits}

    async def translate(self, payload: dict[str, Any]) -> dict[str, Any]:
        """Story 5.8: a search query in the other library language, by the model the API
        names (its cache key), so a cached translation is always that model's."""
        from .search.translate import (  # noqa: PLC0415 — stdlib only
            MODELS,
            TranslatorLoading,
            TranslatorUnavailable,
        )

        q = payload.get("q")
        if not isinstance(q, str) or not q.strip():
            raise ValueError("translate: q is required")
        source, target, model = payload.get("source"), payload.get("target"), payload.get("model")
        if not isinstance(source, str) or not isinstance(target, str):
            raise ValueError("translate: source and target are ar and en, either way")
        spec = MODELS.get((source, target))
        if spec is None:
            raise ValueError("translate: source and target are ar and en, either way")
        if model != spec.id:
            raise ValueError(f"translate: model {model!r} is not served (this side has {spec.id})")
        if self._translate is None:
            raise RuntimeError("translation backend not configured (search extra not installed)")
        try:
            served, text = await self._translate(q.strip(), source, target)
        except (TranslatorLoading, TranslatorUnavailable) as exc:
            # in-band and unlogged: the load logged once; every search meanwhile asks
            return {"error": str(exc)}
        return {"text": text, "model": served}

    async def list_backends(self, _payload: dict[str, Any]) -> dict[str, Any]:
        rows: list[dict[str, Any]] = []
        health = await self._stt_registry.health_map()
        for name in self._stt_registry.names():
            backend_health = health.get(name)
            backend = self._stt_registry.get(name)
            ready = bool(backend_health.ready) if backend_health is not None else False
            version = backend_health.version if backend_health is not None else ""
            device = backend_health.device if backend_health is not None else ""
            rows.append(
                {
                    "name": name,
                    "available": ready,
                    "version": version,
                    "models": list(getattr(backend, "models", []) or []),
                    "hwaccel": device,
                    "cost_per_minute_usd": float(getattr(backend, "cost_per_minute_usd", 0.0)),
                }
            )
        return {"backends": rows}

    async def extract_embedded_subtitle(self, payload: dict[str, Any]) -> dict[str, Any]:
        path = payload.get("path")
        stream_index = payload.get("stream_index")
        if not isinstance(path, str) or not path:
            raise ValueError("extract_embedded_subtitle: path is required")
        if not isinstance(stream_index, int):
            raise ValueError("extract_embedded_subtitle: stream_index is required")
        if self._subtitle_extractor is None:
            raise RuntimeError("subtitle extractor not configured")
        body = await self._subtitle_extractor(to_local(path), stream_index)
        return {"body": body}

    # --- transcription (Story 3.x / 7.18) -------------------------------
    #
    # ``transcribe`` runs the configured STT backend over an audio
    # source and returns the segments in one flat list. The Go client
    # fans this list into a channel of TranscribeEvent, so the wire
    # stays unary JSON even though the Go surface is "streaming". The
    # ``video_id`` key is accepted as an alias for ``path`` because the
    # Go client passes the id through positionally (same convention
    # ExtractEmbeddedSubtitle uses).

    async def transcribe(self, payload: dict[str, Any]) -> dict[str, Any]:
        path = payload.get("path") or payload.get("video_id")
        if not isinstance(path, str) or not path:
            raise ValueError("transcribe: path is required")
        language = payload.get("language")
        if language is not None and not isinstance(language, str):
            raise ValueError("transcribe: language must be a string")

        if self._transcriber is not None:
            segments = await self._transcriber(to_local(path), language)
        else:
            segments = await self._default_transcribe(to_local(path), language)
        return {"segments": segments}

    async def _default_transcribe(self, path: str, language: str | None) -> list[dict[str, Any]]:
        ready = await self._stt_registry.list_ready()
        if not ready:
            raise RuntimeError("transcribe: no STT backend ready")
        backend = ready[0]
        out: list[dict[str, Any]] = []
        async for seg in _segment_stream(backend, path, language):
            out.append(_segment_to_dict(seg))
        return out

    async def stt_test(self, payload: dict[str, Any]) -> dict[str, Any]:
        """Run a short transcription smoke test (Story 7.x AC-5).

        Picks the named backend (or the first ready one) and runs it
        over a bundled 5-second audio sample, reporting wall latency and
        any text the backend produced. A backend that is registered but
        not ready still gets exercised — the point is to surface a
        configuration/model error to the operator, so we let the
        backend's own failure propagate as the in-band ``{"error": ...}``.
        """
        backend_name = payload.get("backend")
        if backend_name is not None and not isinstance(backend_name, str):
            raise ValueError("stt_test: backend must be a string")

        if backend_name:
            backend = self._stt_registry.get(backend_name)
            if backend is None:
                raise ValueError(f"stt_test: unknown backend {backend_name!r}")
        else:
            ready = await self._stt_registry.list_ready()
            backend = ready[0] if ready else None
            if backend is None:
                raise RuntimeError("stt_test: no STT backend available")

        sample_path = _bundled_sample_path()
        start = time.monotonic()
        texts: list[str] = []
        async for seg in _segment_stream(backend, sample_path, None):
            texts.append(seg.text)
        latency_ms = int((time.monotonic() - start) * 1000)
        return {
            "ok": True,
            "backend": backend.name,
            "latency_ms": latency_ms,
            "sample_text": " ".join(t.strip() for t in texts if t and t.strip()),
            "segments": len(texts),
        }

    # --- model management (Story 7.x) -----------------------------------
    #
    # These delegate to the ModelService. Each returns a flat dict; the
    # Go API's model handler matches the wire shapes. Application errors
    # (unknown model / job, not installed) propagate to _dispatch, which
    # turns them into an in-band {"error": ...}.

    async def list_models(self, _payload: dict[str, Any]) -> dict[str, Any]:
        return {"models": await self.model_service.list_models()}

    async def download_model(self, payload: dict[str, Any]) -> dict[str, Any]:
        model_id = payload.get("id")
        if not isinstance(model_id, str) or not model_id:
            raise ValueError("download_model: id is required")
        job_id = await self.model_service.download_model(model_id)
        return {"job_id": job_id}

    async def download_progress(self, payload: dict[str, Any]) -> dict[str, Any]:
        job_id = payload.get("job_id")
        if not isinstance(job_id, str) or not job_id:
            raise ValueError("download_progress: job_id is required")
        return await self.model_service.download_progress(job_id)

    async def delete_model(self, payload: dict[str, Any]) -> dict[str, Any]:
        model_id = payload.get("id")
        if not isinstance(model_id, str) or not model_id:
            raise ValueError("delete_model: id is required")
        deleted = await self.model_service.delete_model(model_id)
        return {"deleted": deleted}

    async def activate_model(self, payload: dict[str, Any]) -> dict[str, Any]:
        model_id = payload.get("id")
        if not isinstance(model_id, str) or not model_id:
            raise ValueError("activate_model: id is required")
        model_type = payload.get("type")
        type_arg = model_type if isinstance(model_type, str) and model_type else None
        return await self.model_service.activate_model(model_id, type_arg)

    async def test_model(self, payload: dict[str, Any]) -> dict[str, Any]:
        model_id = payload.get("id")
        if not isinstance(model_id, str) or not model_id:
            raise ValueError("test_model: id is required")
        return await self.model_service.test_model(model_id)

    # --- plan preview (control centre) -------------------------------------

    def _preview(self) -> Any:
        if self._plan_preview is None:
            raise RuntimeError("plan preview is not available: this pipeline has no database")
        return self._plan_preview

    async def plan_preview_start(self, payload: dict[str, Any]) -> dict[str, Any]:
        """Start a background preview: ``{"kind": "preview" | "stored"}``."""
        from .engine.plan_preview import PreviewBusy

        try:
            return dict(self._preview().start(str(payload.get("kind") or "preview")))
        except PreviewBusy as exc:
            return {"started": False, "busy": True, "detail": str(exc)}

    async def plan_preview_status(self, _payload: dict[str, Any]) -> dict[str, Any]:
        return dict(self._preview().status())


def _build_generic_handler(service: PipelineService) -> Any:
    """Return a :class:`grpc.GenericRpcHandler` exposing the pipeline RPCs."""

    import grpc  # type: ignore[import-untyped]  # noqa: PLC0415

    async def _embed(request: bytes, ctx: Any) -> bytes:
        return await _dispatch(request, service.embed, ctx)

    async def _embed_texts(request: bytes, ctx: Any) -> bytes:
        return await _dispatch(request, service.embed_texts, ctx)

    async def _semantic_search(request: bytes, ctx: Any) -> bytes:
        return await _dispatch(request, service.semantic_search, ctx)

    async def _translate(request: bytes, ctx: Any) -> bytes:
        return await _dispatch(request, service.translate, ctx)

    async def _list_backends(request: bytes, ctx: Any) -> bytes:
        return await _dispatch(request, service.list_backends, ctx)

    async def _extract(request: bytes, ctx: Any) -> bytes:
        return await _dispatch(request, service.extract_embedded_subtitle, ctx)

    async def _transcribe(request: bytes, ctx: Any) -> bytes:
        return await _dispatch(request, service.transcribe, ctx)

    async def _stt_test(request: bytes, ctx: Any) -> bytes:
        return await _dispatch(request, service.stt_test, ctx)

    async def _list_models(request: bytes, ctx: Any) -> bytes:
        return await _dispatch(request, service.list_models, ctx)

    async def _download_model(request: bytes, ctx: Any) -> bytes:
        return await _dispatch(request, service.download_model, ctx)

    async def _download_progress(request: bytes, ctx: Any) -> bytes:
        return await _dispatch(request, service.download_progress, ctx)

    async def _delete_model(request: bytes, ctx: Any) -> bytes:
        return await _dispatch(request, service.delete_model, ctx)

    async def _activate_model(request: bytes, ctx: Any) -> bytes:
        return await _dispatch(request, service.activate_model, ctx)

    async def _test_model(request: bytes, ctx: Any) -> bytes:
        return await _dispatch(request, service.test_model, ctx)

    async def _plan_preview_start(request: bytes, ctx: Any) -> bytes:
        return await _dispatch(request, service.plan_preview_start, ctx)

    async def _plan_preview_status(request: bytes, ctx: Any) -> bytes:
        return await _dispatch(request, service.plan_preview_status, ctx)

    def _h(fn: Callable[[bytes, Any], Awaitable[bytes]]) -> Any:
        return grpc.unary_unary_rpc_method_handler(
            fn,
            request_deserializer=_identity_deserializer,
            response_serializer=_identity_serializer,
        )

    handlers = {
        "Embed": _h(_embed),
        "EmbedTexts": _h(_embed_texts),
        "SemanticSearch": _h(_semantic_search),
        "Translate": _h(_translate),
        "ListBackends": _h(_list_backends),
        "ExtractEmbeddedSubtitle": _h(_extract),
        "Transcribe": _h(_transcribe),
        "STTTest": _h(_stt_test),
        "ListModels": _h(_list_models),
        "DownloadModel": _h(_download_model),
        "DownloadProgress": _h(_download_progress),
        "DeleteModel": _h(_delete_model),
        "ActivateModel": _h(_activate_model),
        "TestModel": _h(_test_model),
        "PlanPreviewStart": _h(_plan_preview_start),
        "PlanPreviewStatus": _h(_plan_preview_status),
    }
    return grpc.method_handlers_generic_handler(PIPELINE_SERVICE_NAME, handlers)


def request_id_of(ctx: Any) -> str:
    """The request id the API's call carries (``maktaba-request-id`` metadata, Epic 53
    story 53.08); "" when it carries none."""
    try:
        md = ctx.invocation_metadata() if ctx is not None else None
    except Exception:  # noqa: BLE001 - a context without metadata is no failure
        return ""
    for item in md or ():
        key = getattr(item, "key", None)
        value = getattr(item, "value", None)
        if key is None and isinstance(item, tuple) and len(item) == 2:
            key, value = item
        if key == "maktaba-request-id" and isinstance(value, str):
            return value
    return ""


async def _dispatch(
    request: bytes,
    handler: Callable[[dict[str, Any]], Awaitable[dict[str, Any]]],
    ctx: Any = None,
) -> bytes:
    rid = request_id_of(ctx)
    if rid:
        # every line of the call names the request it serves
        with bind_request_id(rid):
            return await _dispatch_bound(request, handler)
    return await _dispatch_bound(request, handler)


async def _dispatch_bound(
    request: bytes,
    handler: Callable[[dict[str, Any]], Awaitable[dict[str, Any]]],
) -> bytes:
    method = getattr(handler, "__name__", "unknown")
    try:
        payload: dict[str, Any] = json.loads(request.decode("utf-8")) if request else {}
    except json.JSONDecodeError as exc:
        _log.warning(
            "grpc_call_failed", method=method, error_type="invalid_request", error=str(exc)
        )
        return json.dumps({"error": f"invalid request: {exc}"}).encode("utf-8")
    try:
        result = await handler(payload)
    except (ValueError, RuntimeError, KeyError) as exc:
        # KeyError covers the model registry/job lookups (UnknownModel,
        # UnknownJob), whose __str__ is already clean (no extra quoting).
        # The error goes back in-band; the log keeps it on this side too (a
        # RuntimeError is a backend failing, so it carries the traceback).
        _log.warning(
            "grpc_call_failed",
            method=method,
            error_type=type(exc).__name__,
            error=str(exc),
            exc_info=isinstance(exc, RuntimeError),
        )
        return json.dumps({"error": str(exc)}).encode("utf-8")
    except Exception:
        _log.exception("grpc_call_raised", method=method)
        raise
    return json.dumps(result).encode("utf-8")


def passages_fn(embedder: Any) -> EmbedTextsFn:
    """``EmbedTexts``'s backend: ``embedder``'s passages (the semantic search model, so a
    plugin's vectors compare with the index's) and its model id."""

    async def embed_texts(texts: list[str]) -> tuple[str, list[list[float]]]:
        return embedder.model_name, await asyncio.to_thread(embedder.embed_passages, texts)

    return embed_texts


def default_search_backends(
    database: Any | None = None,
) -> tuple[Callable[[str], Awaitable[list[float]]] | None, SemanticSearchFn | None, Any]:
    """The real ``Embed`` / ``SemanticSearch`` backends, or ``(None, None, None)`` when
    the optional ``search`` extra is not installed.

    Both use the process-wide embedder (``MAKTABA_EMBED_MODEL``, default
    multilingual-e5-small, ``"query: "`` prefix) and the store the engine ``index``
    stage writes, so query and index vectors always come from the same model. The store
    is ``segment_embeddings`` in ``database`` (search/pgstore.py); without pgvector, or
    with no database, the search answers "backend not configured" and the API then
    searches the words only. The model loads on the first call; the third value is the
    embedder, for warming it up.
    """
    from .search.pgstore import PgVectorStore, resolve_search_model, store_state  # noqa: PLC0415
    from .search.semantic import (  # noqa: PLC0415
        DEFAULT_EMBED_MODEL,
        MODEL_ENV,
        active_embed_model_ref,
        embed_model_fingerprint,
        get_query_embedder,
        search_available,
    )

    if not search_available():
        return None, None, None
    embedder = get_query_embedder()  # the CPU by default: queries never wait for indexing

    async def _query_embedder_for_search() -> Any:
        if database is None:
            return embedder
        fallback_ref = os.getenv(MODEL_ENV, "").strip() or DEFAULT_EMBED_MODEL
        try:
            preferred_ref = await active_embed_model_ref(database, fallback_on_error=True)
            preferred_id = embed_model_fingerprint(preferred_ref)
            fallback_id = embed_model_fingerprint(fallback_ref)
            chosen_id = await resolve_search_model(database, preferred_id, fallback_id)
            if chosen_id == preferred_id:
                return get_query_embedder(preferred_ref)
            return get_query_embedder(fallback_ref)
        except Exception as exc:  # noqa: BLE001 — settings/model errors must not break search
            _log.warning(
                "semantic_search_model_fallback",
                error=f"{type(exc).__name__}: {exc}",
                fallback=fallback_ref,
            )
            return embedder

    async def embed(text: str) -> list[float]:
        emb = await _query_embedder_for_search()
        return await asyncio.to_thread(emb.embed_query, text)

    async def semantic(
        q: str, k: int, library_ids: list[str], languages: list[str]
    ) -> list[dict[str, Any]]:
        if database is None or not (await store_state(database)).ready:
            raise RuntimeError("semantic search backend not configured (no pgvector)")
        if not q.strip() or k <= 0:
            return []
        emb = await _query_embedder_for_search()
        vec = await asyncio.to_thread(emb.embed_query, q)
        pg = PgVectorStore(database, emb.model_name)
        hits = await pg.search(vec, k=k, library_ids=library_ids, languages=languages)
        return [h.to_json() for h in hits]

    return embed, semantic, embedder


def default_translate_backend(translators: Any | None = None) -> TranslateFn | None:
    """``Translate``'s backend (story 5.8), or None when CTranslate2 and SentencePiece are
    not installed. The models load on their first query, in a thread
    (search/translate.py); until then a call answers "loading" at once."""
    from .search.translate import QueryTranslators, translate_available  # noqa: PLC0415

    if translators is None:
        if not translate_available():
            return None
        translators = QueryTranslators()
    tr = translators

    async def translate(q: str, source: str, target: str) -> tuple[str, str]:
        spec = tr.spec(source, target)
        text = await asyncio.to_thread(tr.translate, q, source, target)
        return (spec.id if spec is not None else ""), text

    return translate


async def serve_grpc(
    *,
    addr: str,
    service: PipelineService | None = None,
    max_workers: int = 10,
    database: Any | None = None,
    semantic: bool = True,
) -> tuple[Any, asyncio.Task[None]]:
    """Start the gRPC server bound to ``addr`` (e.g. ``0.0.0.0:50051``).

    ``semantic=False`` (``MAKTABA_PIPELINE_SEMANTIC=off``) leaves ``Embed`` /
    ``SemanticSearch`` unconfigured: the process never opens the search index nor
    loads the embedding model, because another worker (the supervisor's index worker)
    answers them.

    Returns the server handle (call ``.stop(grace=…)`` to shut down)
    and the background task that drives the server. The caller is
    responsible for awaiting both on graceful shutdown.
    """

    import grpc  # noqa: PLC0415

    warm: Any = None
    if service is None:
        plan_preview = None
        if database is not None:
            from .engine.plan_preview import PlanPreview

            plan_preview = PlanPreview(database)
        embed: Callable[[str], Awaitable[list[float]]] | None = None
        search: SemanticSearchFn | None = None
        translate: TranslateFn | None = None
        if not semantic:
            _log.info("pipeline_grpc_semantic_disabled", reason="served by the index worker")
        else:
            embed, search, warm = default_search_backends(database)
            if embed is None:
                _log.info("pipeline_grpc_semantic_disabled", reason="search extra not installed")
            # story 5.8: the search's query translation, beside SemanticSearch (the API asks
            # the process that answers it)
            translate = default_translate_backend()
            if translate is None:
                _log.info("pipeline_grpc_translate_disabled", reason="ctranslate2 not installed")
        service = PipelineService(
            embedder=embed,
            semantic=search,
            plan_preview=plan_preview,
            embed_texts=passages_fn(warm) if warm is not None else None,
            translate=translate,
        )

    server = grpc.aio.server()
    server.add_generic_rpc_handlers((_build_generic_handler(service),))
    server.add_insecure_port(addr)
    await server.start()
    _log.info("pipeline_grpc_started", addr=addr, max_workers=max_workers)

    async def _wait() -> None:
        await server.wait_for_termination()

    task = asyncio.create_task(_wait(), name="pipeline-grpc")
    if warm is not None:
        # load the embedding model now, off the loop, so the first search query does not
        # pay for it (the API gives the semantic leg a short budget)
        asyncio.get_running_loop().create_task(_warm(warm), name="pipeline-grpc-warm")
    return server, task


async def _warm(embedder: Any) -> None:
    try:
        await asyncio.to_thread(embedder.warm)
        _log.info("pipeline_grpc_embedder_ready", model=embedder.model_name)
    except Exception as exc:  # noqa: BLE001 — a failed warm-up surfaces on the first query
        _log.warning("pipeline_grpc_embedder_warm_failed", reason=str(exc))
