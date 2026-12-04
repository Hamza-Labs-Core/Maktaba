"""The SemanticSearch and Embed RPCs over the shared semantic index.

``asyncio.run`` opens a socket pair for its loop, so like the other gRPC suites these are
not ``unit``-marked (the unit tier's netguard forbids sockets).
"""

from __future__ import annotations

import asyncio
import json
import uuid
from typing import Any

import pytest

from maktaba_pipeline import grpc_server
from maktaba_pipeline.grpc_server import PipelineService, _dispatch
from maktaba_pipeline.search import pgstore, semantic
from maktaba_pipeline.search.pgstore import StoreState
from maktaba_pipeline.search.semantic import IndexedSegment, SegmentHit
from tests.search.semantic_fakes import FakeEmbedder, bag_vector


def _segments(tid: uuid.UUID, texts: list[str]) -> list[IndexedSegment]:
    return [
        IndexedSegment(
            segment_id=100 + i,
            transcript_id=tid,
            seq=i,
            start_sec=float(i * 5),
            end_sec=float(i * 5 + 5),
            text=t,
        )
        for i, t in enumerate(texts)
    ]


def _call(service: PipelineService, method: Any, payload: dict[str, Any]) -> dict[str, Any]:
    raw = asyncio.run(_dispatch(json.dumps(payload).encode(), method))
    out: dict[str, Any] = json.loads(raw)
    return out


def test_semantic_search_rpc_returns_hits_and_validates() -> None:
    seen: list[tuple[str, int, list[str], list[str]]] = []

    async def fake(q: str, k: int, libs: list[str], langs: list[str]) -> list[dict[str, Any]]:
        seen.append((q, k, libs, langs))
        return [{"segment_id": 1, "video_id": "v", "start_sec": 0.0, "end_sec": 1.0, "score": 0.9}]

    svc = PipelineService(semantic=fake)
    out = _call(svc, svc.semantic_search, {"q": " صلاة ", "k": 5000, "library_ids": ["L"]})
    assert out["hits"][0]["segment_id"] == 1
    assert seen == [("صلاة", grpc_server.MAX_SEMANTIC_K, ["L"], [])]
    _call(svc, svc.semantic_search, {"q": "x", "languages": ["en"]})
    assert seen[-1][3] == ["en"]
    assert "languages" in _call(svc, svc.semantic_search, {"q": "x", "languages": "en"})["error"]
    assert "q is required" in _call(svc, svc.semantic_search, {"q": ""})["error"]
    assert "k must be" in _call(svc, svc.semantic_search, {"q": "x", "k": 0})["error"]
    assert "library_ids" in _call(svc, svc.semantic_search, {"q": "x", "library_ids": "L"})["error"]
    bare = PipelineService()
    assert "not configured" in _call(bare, bare.semantic_search, {"q": "x"})["error"]


class _FakePg:
    """``PgVectorStore.search`` over a few segments: cosine on the fake embedder's
    vectors, the library and language filters applied before the top k."""

    rows: list[tuple[str, str, str, IndexedSegment]] = []

    def __init__(self, db: Any, model: str) -> None:
        self.db = db

    async def search(
        self,
        vec: list[float],
        *,
        k: int,
        library_ids: list[str] | None = None,
        languages: list[str] | None = None,
    ) -> list[SegmentHit]:
        hits = []
        for video, lib, lang, seg in self.rows:
            if library_ids and lib not in library_ids or languages and lang not in languages:
                continue
            score = sum(a * b for a, b in zip(vec, bag_vector(seg.text), strict=True))
            hits.append(SegmentHit(seg.segment_id, video, seg.start_sec, seg.end_sec, score))
        return sorted(hits, key=lambda h: -h.score)[:k]


class _FakeDb:
    """Minimal DB fake for ``rules.search`` reads during gRPC backend tests."""

    def __init__(self, *, error: Exception | None = None) -> None:
        self.error = error

    async def fetchrow(self, sql: str, *args: Any) -> dict[str, Any] | None:
        if self.error is not None:
            raise self.error
        return None


def test_default_backends_read_postgres(monkeypatch: pytest.MonkeyPatch) -> None:
    monkeypatch.setattr(semantic, "search_available", lambda: False)
    assert grpc_server.default_search_backends() == (None, None, None)

    emb = FakeEmbedder()
    vid, lib = uuid.uuid4(), uuid.uuid4()
    _FakePg.rows = [(str(vid), str(lib), "ar", s) for s in _segments(uuid.uuid4(), ["صوم رمضان"])]

    async def ready(db: Any, *, fresh: bool = False) -> StoreState:
        return StoreState(ready=True)

    monkeypatch.setattr(semantic, "search_available", lambda: True)
    monkeypatch.setattr(semantic, "get_query_embedder", lambda model=None: emb)
    monkeypatch.setattr(pgstore, "store_state", ready)
    monkeypatch.setattr(pgstore, "PgVectorStore", _FakePg)
    embed, search, warm = grpc_server.default_search_backends(_FakeDb())
    assert embed is not None and search is not None and warm is emb
    svc = PipelineService(embedder=embed, semantic=search)
    out = _call(svc, svc.semantic_search, {"q": "صوم رمضان", "k": 3, "library_ids": [str(lib)]})
    assert [h["video_id"] for h in out["hits"]] == [str(vid)]
    # the language filter goes to the store, applied there before the top k
    req = {"q": "صوم رمضان", "k": 3, "library_ids": [str(lib)], "languages": ["en"]}
    assert _call(svc, svc.semantic_search, req)["hits"] == []
    req["languages"] = ["ar", "en"]
    assert len(_call(svc, svc.semantic_search, req)["hits"]) == 1
    vec = _call(svc, svc.embed, {"text": "صوم"})["vector"]
    assert len(vec) > 0 and emb.queries[-1] == "صوم"
    # no database (or no pgvector): the API is told, and searches the words only
    _, nodb, _ = grpc_server.default_search_backends()
    assert nodb is not None
    svc = PipelineService(embedder=embed, semantic=nodb)
    assert "not configured" in _call(svc, svc.semantic_search, {"q": "x"})["error"]


def test_default_backends_fall_back_on_settings_error(monkeypatch: pytest.MonkeyPatch) -> None:
    """Any error reading ``rules.search`` must fall back to env/default, never break search."""
    emb = FakeEmbedder()
    vid, lib = uuid.uuid4(), uuid.uuid4()
    _FakePg.rows = [(str(vid), str(lib), "ar", s) for s in _segments(uuid.uuid4(), ["صوم رمضان"])]

    async def ready(db: Any, *, fresh: bool = False) -> StoreState:
        return StoreState(ready=True)

    monkeypatch.setattr(semantic, "search_available", lambda: True)
    monkeypatch.setattr(semantic, "get_query_embedder", lambda model=None: emb)
    monkeypatch.setattr(pgstore, "store_state", ready)
    monkeypatch.setattr(pgstore, "PgVectorStore", _FakePg)

    embed, search, _ = grpc_server.default_search_backends(_FakeDb(error=RuntimeError("db down")))
    assert embed is not None and search is not None
    svc = PipelineService(embedder=embed, semantic=search)
    out = _call(svc, svc.semantic_search, {"q": "صوم رمضان", "k": 3, "library_ids": [str(lib)]})
    assert [h["video_id"] for h in out["hits"]] == [str(vid)]
    vec = _call(svc, svc.embed, {"text": "صوم"})["vector"]
    assert len(vec) > 0


def test_a_worker_without_the_index_answers_no_semantic_search(
    monkeypatch: pytest.MonkeyPatch,
) -> None:
    """``semantic=False`` (MAKTABA_PIPELINE_SEMANTIC=off, the main worker beside the index
    worker): the server never builds the search backends, so it never loads the model, nor
    the query translation's (story 5.8: ``Translate`` answers not configured)."""

    def backends() -> Any:
        raise AssertionError("the search index must stay closed in this worker")

    def translate_backend(*_: Any) -> Any:
        raise AssertionError("the translation model must stay unloaded in this worker")

    built: list[PipelineService] = []

    class Recording(PipelineService):
        def __init__(self, **kw: Any) -> None:
            super().__init__(**kw)
            built.append(self)

    monkeypatch.setattr(grpc_server, "default_search_backends", backends)
    monkeypatch.setattr(grpc_server, "default_translate_backend", translate_backend)
    monkeypatch.setattr(grpc_server, "PipelineService", Recording)

    async def run() -> None:
        server, task = await grpc_server.serve_grpc(addr="127.0.0.1:0", semantic=False)
        await server.stop(grace=0)
        await task

    asyncio.run(run())
    (svc,) = built
    assert "not configured" in _call(svc, svc.semantic_search, {"q": "x"})["error"]
    tr = {
        "q": "patience",
        "source": "en",
        "target": "ar",
        "model": "Helsinki-NLP/opus-mt-en-ar@ct2-int8",
    }
    assert "not configured" in _call(svc, svc.translate, tr)["error"]
