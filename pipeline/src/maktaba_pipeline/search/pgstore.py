"""Semantic search's vectors in Postgres: ``segment_embeddings`` (pgvector, Epic 43).

One row per transcript segment: its e5 vector as ``halfvec(384)``, its video, library and
language; an HNSW index (cosine) answers the nearest ones. Slot 0152 creates the table
where the ``vector`` extension is installed (``ensure_segment_embeddings()``, called
again at every start: a later start with pgvector creates what was deferred).

Search, the index stage and ``chapter_infer`` read and write only this table (Chroma was
retired in story 43.5). Without pgvector the semantic leg is off: the API falls back to
full-text search, as on SQLite, which has no ``segment_embeddings``.

``semantic_store_state`` says whether the one-time copy of the Chroma vectors (story
43.3) is done: ``chroma`` while it is not. A home that updates with it not done finishes
it (``search/chroma_copy.py``, run by the supervisor, which then gives every worker
``MAKTABA_CHROMA_COPY=pending``): while both hold, :attr:`StoreState.copying` is true and
nothing indexes a video again for want of its vectors (they are on their way). The copy
writes ``postgres`` when it is done, as the release before did. A home with no Chroma
folder left (the supervisor runs no copy) indexes again what has no vectors.
"""

from __future__ import annotations

import os
import time
import weakref
from collections.abc import Sequence
from dataclasses import dataclass
from typing import Any
from uuid import UUID

from ..log import get_logger
from .semantic import IndexedSegment, SegmentHit, StoredVector

__all__ = [
    "DIMENSIONS",
    "MODEL_RESOLVE_TTL_SEC",
    "STATE_TTL_SEC",
    "PgVectorStore",
    "StoreState",
    "forget_state",
    "prepare",
    "prune_superseded_models",
    "resolve_search_model",
    "store_state",
]

#: the vectors' size (``halfvec(384)``: multilingual-e5-small)
DIMENSIONS = 384

#: how long a read of ``semantic_store_state`` is kept
STATE_TTL_SEC = 30.0

#: how long :func:`resolve_search_model` caches its rollout model choice (avoids full
#: scans of ``segment_embeddings`` on every search/embed request while a custom embedder
#: is active)
MODEL_RESOLVE_TTL_SEC = 60.0

#: HNSW candidates per query (pgvector's default is 40, its most 1000)
EF_SEARCH = 100
EF_SEARCH_MAX = 1000

_log = get_logger()

#: the state cache's clock (tests move it)
_clock = time.monotonic


#: the supervisor's word that this start runs the Chroma copy (story 43.5)
COPY_ENV = "MAKTABA_CHROMA_COPY"

#: One copy at a time per database. Also visible to a full node on a separate connection.
COPY_LOCK_KEY = 0x43_03_C0_9E


async def copy_lock_held(db: Any) -> bool:
    # A single bigint advisory key is stored as its high and low 32 bits in
    # classid and objid, with objsubid=1. This key fits in the low half.
    return bool(
        await db.fetchval(
            "SELECT EXISTS (SELECT 1 FROM pg_catalog.pg_locks"
            " WHERE locktype = 'advisory' AND granted AND mode = 'ExclusiveLock'"
            " AND database = (SELECT oid FROM pg_catalog.pg_database"
            " WHERE datname = current_database())"
            " AND classid = 0 AND objid = $1::oid AND objsubid = 1)",
            COPY_LOCK_KEY,
        )
    )


@dataclass(frozen=True, slots=True)
class StoreState:
    """Whether ``segment_embeddings`` can be used (pgvector installed, the table made),
    and whether the copy of the Chroma vectors is under way here (``copying``: nothing is
    indexed again for want of vectors meanwhile)."""

    ready: bool = False
    copying: bool = False


_STATE: weakref.WeakKeyDictionary[Any, tuple[float, StoreState]] = weakref.WeakKeyDictionary()
_MODEL_CHOICE: weakref.WeakKeyDictionary[Any, dict[tuple[str, str, float], tuple[float, str]]] = (
    weakref.WeakKeyDictionary()
)


def forget_state() -> None:
    """Drop the cached reads (tests, and after :func:`prepare` changed the row)."""
    _STATE.clear()
    _MODEL_CHOICE.clear()


async def store_state(db: Any, *, fresh: bool = False) -> StoreState:
    """The store's state, at most :data:`STATE_TTL_SEC` old. SQLite, or a database
    older than slot 0152: not ready (no semantic search)."""
    if getattr(db, "dialect", "") != "postgres":
        return StoreState()
    now = _clock()
    hit = _STATE.get(db)
    if hit is not None and not fresh and now - hit[0] < STATE_TTL_SEC:
        return hit[1]
    try:
        # the statement the semantic-search plugin is granted (its store column unused)
        row = await db.fetchrow(
            "SELECT semantic_store_ready() AS ready,"
            " (SELECT store FROM semantic_store_state LIMIT 1) AS store"
        )
    except Exception as exc:  # noqa: BLE001 - before slot 0152: no semantic store
        _log.debug("semantic_store_state_unread", error=f"{type(exc).__name__}: {exc}")
        state = StoreState()
    else:
        store = str(row["store"] or "") if row is not None else ""
        state = StoreState(
            ready=bool(row["ready"]) if row is not None else False,
            copying=store == "chroma" and os.environ.get(COPY_ENV, "") == "pending",
        )
    _STATE[db] = (now, state)
    return state


async def prepare(db: Any) -> StoreState:
    """At a home worker's start: create what pgvector allows (slot 0152's deferred part)
    and grant the semantic-search plugin's role the table."""
    if getattr(db, "dialect", "") != "postgres":
        return StoreState()
    try:
        await db.fetchval("SELECT ensure_segment_embeddings()")
    except Exception as exc:  # noqa: BLE001 - before slot 0152, or no right to: as it is
        _log.warning("semantic_store_ensure_failed", error=f"{type(exc).__name__}: {exc}")
        return await store_state(db, fresh=True)
    await _grant_plugin_role(db)
    return await store_state(db, fresh=True)


#: tv.maktaba.semantic-search's role (Epic 54 wave 3): its roles migration grants the tables
#: that exist; segment_embeddings comes later, with pgvector, so it is granted here
PLUGIN_ROLE = "maktaba_fp_semantic_search"


async def _grant_plugin_role(db: Any) -> None:
    try:
        if await db.fetchval(
            "SELECT to_regclass('public.segment_embeddings') IS NOT NULL"
            " AND EXISTS (SELECT 1 FROM pg_roles WHERE rolname = $1)",
            PLUGIN_ROLE,
        ):
            await db.execute(
                f"GRANT SELECT, INSERT, UPDATE, DELETE ON segment_embeddings TO {PLUGIN_ROLE}"
            )
    except Exception as exc:  # noqa: BLE001 - not ours to grant: the stage runs in-process
        _log.warning("semantic_store_grant_failed", error=f"{type(exc).__name__}: {exc}")


def _literal(vec: Sequence[float]) -> str:
    """A pgvector text literal: ``[0.1,0.2,...]``."""
    return "[" + ",".join(repr(float(x)) for x in vec) + "]"


def _parse(text: str) -> list[float]:
    body = text.strip()[1:-1]
    return [float(x) for x in body.split(",")] if body else []


def _uuids(values: Sequence[str] | None) -> list[str] | None:
    """The valid ids of a filter (None: no filter); an id that is not a UUID matches
    nothing."""
    if not values:
        return None
    out: list[str] = []
    for v in values:
        try:
            out.append(str(UUID(str(v))))
        except ValueError:
            continue
    return out


class PgVectorStore:
    """``segment_embeddings`` for one embedding model, over the pipeline's database."""

    def __init__(self, db: Any, model: str) -> None:
        self.db = db
        self.model = model

    async def write_vectors(
        self,
        *,
        video_id: UUID | str,
        library_id: UUID | str,
        chunk: Sequence[IndexedSegment],
        vectors: Sequence[Sequence[float]],
        language: str | None = None,
    ) -> int:
        """Upsert one embedded batch in one statement; a segment deleted meanwhile is
        skipped. The number written."""
        if not chunk:
            return 0
        for v in vectors:
            if len(v) != DIMENSIONS:
                raise ValueError(
                    f"{self.model} gives {len(v)}-number vectors; segment_embeddings holds "
                    f"{DIMENSIONS}"
                )
        status = await self.db.execute(
            "INSERT INTO segment_embeddings"
            " (segment_id, video_id, library_id, language, model, embedding)"
            " SELECT u.segment_id, $1::uuid, $2::uuid, $3, $4, u.embedding::halfvec"
            " FROM unnest($5::bigint[], $6::text[]) AS u(segment_id, embedding)"
            " JOIN transcript_segments s ON s.id = u.segment_id"
            " ON CONFLICT (segment_id, model) DO UPDATE SET video_id = EXCLUDED.video_id,"
            " library_id = EXCLUDED.library_id, language = EXCLUDED.language,"
            " embedding = EXCLUDED.embedding",
            str(video_id),
            str(library_id),
            language or None,
            self.model,
            [int(s.segment_id) for s in chunk],
            [_literal(v) for v in vectors],
        )
        try:
            return int(str(status).rsplit(" ", 1)[-1])
        except ValueError:
            return len(chunk)

    async def delete_segments(self, segment_ids: Sequence[int]) -> None:
        if segment_ids:
            await self.db.execute(
                "DELETE FROM segment_embeddings WHERE segment_id = ANY($1::bigint[])",
                [int(i) for i in segment_ids],
            )

    async def delete_video(self, video_id: UUID | str) -> None:
        await self.db.execute(
            "DELETE FROM segment_embeddings WHERE video_id = $1::uuid", str(video_id)
        )

    async def keep_only(self, video_id: UUID | str, segment_ids: Sequence[int]) -> int:
        """Delete the video's vectors for ``self.model`` except those of ``segment_ids``
        (its other transcripts', its blank segments'); leaves other models' vectors intact
        during an embedder rollout. Returns the number deleted."""
        status = await self.db.execute(
            "DELETE FROM segment_embeddings WHERE video_id = $1::uuid"
            " AND model = $2 AND segment_id <> ALL($3::bigint[])",
            str(video_id),
            self.model,
            [int(i) for i in segment_ids],
        )
        try:
            return int(str(status).rsplit(" ", 1)[-1])
        except ValueError:
            return 0

    async def prune_other_models(self, *, batch_size: int = 10_000) -> int:
        """Delete up to ``batch_size`` rows belonging to models other than ``self.model``.

        Only called after a rollout switch to ``self.model`` is complete so superseded
        models are reclaimed in bounded batches without ever removing vectors still
        needed by live search queries.
        """
        limit = max(1, int(batch_size))
        status = await self.db.execute(
            "DELETE FROM segment_embeddings WHERE ctid IN ("
            " SELECT ctid FROM segment_embeddings WHERE model <> $1 LIMIT $2)",
            self.model,
            limit,
        )
        try:
            return int(str(status).rsplit(" ", 1)[-1])
        except ValueError:
            return 0

    async def has_vectors(self, video_id: UUID | str, transcript_id: UUID | str) -> bool:
        """Every non-blank segment of ``transcript_id`` has its vector for ``self.model``."""
        got = await self.db.fetchval(
            "SELECT (SELECT count(*) FROM segment_embeddings e"
            " JOIN transcript_segments s ON s.id = e.segment_id"
            " WHERE e.video_id = $1::uuid AND s.transcript_id = $2::uuid AND e.model = $3)"
            " >= (SELECT count(*) FROM transcript_segments s"
            " WHERE s.transcript_id = $2::uuid AND btrim(s.text) <> '')",
            str(video_id),
            str(transcript_id),
            self.model,
        )
        return bool(got)

    async def video_vectors(
        self, video_id: UUID | str, transcript_id: UUID | str | None = None
    ) -> list[StoredVector]:
        """The video's vectors for ``self.model`` (only ``transcript_id``'s when given)."""
        sql = (
            "SELECT e.segment_id, s.transcript_id, s.seq, s.start_sec, s.end_sec, s.text,"
            " e.embedding::text AS embedding"
            " FROM segment_embeddings e JOIN transcript_segments s ON s.id = e.segment_id"
            " WHERE e.video_id = $1::uuid AND e.model = $2"
        )
        args: list[Any] = [str(video_id), self.model]
        if transcript_id is not None:
            sql += " AND s.transcript_id = $3::uuid"
            args.append(str(transcript_id))
        rows = await self.db.fetch(sql + " ORDER BY s.seq", *args)
        return [
            StoredVector(
                segment_id=int(r["segment_id"]),
                transcript_id=str(r["transcript_id"]),
                seq=int(r["seq"]),
                start_sec=float(r["start_sec"]),
                end_sec=float(r["end_sec"]),
                text=str(r["text"] or ""),
                embedding=_parse(str(r["embedding"])),
            )
            for r in rows
        ]

    async def model_coverage(self) -> tuple[int, int]:
        """Return ``(rows_for_self_model, total_distinct_segments)`` in ``segment_embeddings``."""
        row = await self.db.fetchrow(
            "SELECT count(*) FILTER (WHERE model = $1) AS matched,"
            " count(DISTINCT segment_id) AS total"
            " FROM segment_embeddings",
            self.model,
        )
        if row is None:
            return 0, 0
        return int(row["matched"] or 0), int(row["total"] or 0)

    async def search(
        self,
        query_vec: Sequence[float],
        *,
        k: int = 50,
        library_ids: Sequence[str] | None = None,
        languages: Sequence[str] | None = None,
    ) -> list[SegmentHit]:
        """The ``k`` segments nearest to ``query_vec`` (score = cosine similarity), strictly
        filtered to ``self.model`` so rollout never mixes incompatible vector spaces."""
        if k <= 0 or not query_vec:
            return []
        libs = _uuids(library_ids)
        langs = [str(x) for x in (languages or []) if str(x)] or None
        if libs is not None and not libs:
            return []
        where: list[str] = ["model = $3"]
        args: list[Any] = [_literal(query_vec), int(k), self.model]
        if libs is not None:
            args.append(libs)
            where.append(f"library_id = ANY(${len(args)}::uuid[])")
        if langs is not None:
            args.append(langs)
            where.append(f"language = ANY(${len(args)}::text[])")
        sql = (
            "WITH nn AS (SELECT segment_id, video_id,"
            " embedding <=> $1::text::halfvec AS dist FROM segment_embeddings"
            " WHERE " + " AND ".join(where) + " ORDER BY embedding <=> $1::text::halfvec LIMIT $2)"
            " SELECT nn.segment_id, nn.video_id, nn.dist, s.start_sec, s.end_sec, s.text"
            " FROM nn JOIN transcript_segments s ON s.id = nn.segment_id ORDER BY nn.dist"
        )
        async with self.db.transaction():
            await self.db.execute(
                "SELECT set_config('hnsw.ef_search', $1, true),"
                " set_config('hnsw.iterative_scan', 'relaxed_order', true)",
                str(min(EF_SEARCH_MAX, max(EF_SEARCH, int(k)))),
            )
            rows = await self.db.fetch(sql, *args)
        return [
            SegmentHit(
                segment_id=int(r["segment_id"]),
                video_id=str(r["video_id"]),
                start_sec=float(r["start_sec"]),
                end_sec=float(r["end_sec"]),
                score=1.0 - float(r["dist"]),
                text=str(r["text"] or ""),
            )
            for r in rows
        ]


def _cached_model_choice(db: Any, cache_key: tuple[str, str, float], now: float) -> str | None:
    try:
        bucket = _MODEL_CHOICE.get(db)
    except TypeError:
        return None
    if bucket is None:
        return None
    hit = bucket.get(cache_key)
    if hit is not None and now - hit[0] < MODEL_RESOLVE_TTL_SEC:
        return hit[1]
    return None


def _store_model_choice(
    db: Any, cache_key: tuple[str, str, float], now: float, chosen: str
) -> None:
    try:
        bucket = _MODEL_CHOICE.get(db)
        if bucket is None:
            bucket = {}
            _MODEL_CHOICE[db] = bucket
        bucket[cache_key] = (now, chosen)
    except TypeError:
        pass


async def resolve_search_model(
    db: Any,
    preferred_model: str,
    fallback_model: str,
    *,
    min_coverage: float = 0.95,
    fresh: bool = False,
) -> str:
    """Choose which model's vector space to search during an embedder rollout.

    Keeps serving ``fallback_model`` (filtered to its own vectors) while ``preferred_model``
    is still backfilling alongside it under the ``(segment_id, model)`` key, switching
    queries to ``preferred_model`` once its row count meets ``min_coverage`` of
    ``fallback_model`` or no ``fallback_model`` vectors remain. Never mixes two vector
    spaces, and caches the decision for :data:`MODEL_RESOLVE_TTL_SEC` so search requests
    do not repeatedly scan ``segment_embeddings``.
    """
    if preferred_model == fallback_model:
        return preferred_model
    now = _clock()
    cache_key = (preferred_model, fallback_model, float(min_coverage))
    if not fresh:
        cached = _cached_model_choice(db, cache_key, now)
        if cached is not None:
            return cached
    row = await db.fetchrow(
        "SELECT count(*) FILTER (WHERE model = $1) AS preferred,"
        " count(*) FILTER (WHERE model = $2) AS fallback"
        " FROM segment_embeddings",
        preferred_model,
        fallback_model,
    )
    preferred = int(row["preferred"] or 0) if row is not None else 0
    fallback = int(row["fallback"] or 0) if row is not None else 0
    if fallback == 0 or (preferred / fallback) >= min_coverage:
        chosen = preferred_model
    else:
        chosen = fallback_model
    _store_model_choice(db, cache_key, now, chosen)
    return chosen


async def prune_superseded_models(
    db: Any,
    preferred_model: str,
    fallback_model: str,
    *,
    min_coverage: float = 0.95,
    batch_size: int = 10_000,
) -> int:
    """Reclaim up to ``batch_size`` old-model rows once ``preferred_model`` is active.

    Does nothing while ``resolve_search_model`` still serves ``fallback_model``.
    """
    chosen = await resolve_search_model(
        db, preferred_model, fallback_model, min_coverage=min_coverage
    )
    if chosen != preferred_model:
        return 0
    return await PgVectorStore(db, preferred_model).prune_other_models(batch_size=batch_size)
