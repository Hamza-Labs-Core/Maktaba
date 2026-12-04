"""Unit tests for custom model verification, install, activation, and resolution (Story 61.08)."""

from __future__ import annotations

import hashlib
import json
import sqlite3
from pathlib import Path
from typing import Any
from uuid import UUID, uuid4

import pytest

from maktaba_pipeline.engine.graph import Subject
from maktaba_pipeline.ml.db import connect_ml_db
from maktaba_pipeline.ml.model_import import (
    MANIFEST_FILENAME,
    MODEL_CACHE_ENV,
    ModelImportError,
    import_custom_model,
    load_and_verify_manifest,
    persist_custom_model,
    resolve_custom_model_dir,
)
from maktaba_pipeline.search.pgstore import PgVectorStore, resolve_search_model
from maktaba_pipeline.search.semantic import (
    E5Embedder,
    active_embed_model_ref,
    embed_model,
    embed_model_fingerprint,
)
from maktaba_pipeline.stt import engine

_REPO_ROOT = Path(__file__).resolve().parents[3]
_MIGRATION_0242_SQLITE = _REPO_ROOT / "shared/db/migrations/0242_ml_training.sqlite.sql"


def _init_real_0242_sqlite(db_path: Path) -> None:
    conn = sqlite3.connect(db_path)
    conn.execute("PRAGMA foreign_keys = ON")
    conn.executescript(
        """
        CREATE TABLE app_settings (
            key TEXT PRIMARY KEY,
            value TEXT NOT NULL,
            updated_at TEXT,
            updated_by TEXT
        );
        CREATE TABLE libraries (
            id TEXT PRIMARY KEY,
            name TEXT NOT NULL UNIQUE,
            root_path TEXT NOT NULL DEFAULT '/lib',
            settings TEXT NOT NULL DEFAULT '{}'
        );
        CREATE TABLE videos (
            id TEXT PRIMARY KEY,
            library_id TEXT NOT NULL,
            content_hash TEXT NOT NULL DEFAULT 'h',
            path TEXT NOT NULL DEFAULT '/v.mp4',
            filename TEXT NOT NULL DEFAULT 'v.mp4',
            title TEXT,
            size_bytes INTEGER NOT NULL DEFAULT 100,
            mtime TEXT NOT NULL DEFAULT '2026-01-01T00:00:00Z',
            duration_sec REAL,
            poster_path TEXT,
            metadata TEXT NOT NULL DEFAULT '{}',
            state TEXT NOT NULL DEFAULT 'discovered',
            detected_language TEXT DEFAULT 'ar'
        );
        CREATE TABLE video_audio_tracks (
            video_id TEXT NOT NULL,
            stream_index INTEGER NOT NULL,
            language TEXT,
            is_default INTEGER NOT NULL DEFAULT 0
        );
        CREATE TABLE transcripts (
            id TEXT PRIMARY KEY,
            video_id TEXT NOT NULL,
            is_active INTEGER NOT NULL DEFAULT 1,
            revision INTEGER NOT NULL DEFAULT 0,
            created_at TEXT NOT NULL DEFAULT '2026-01-01T00:00:00Z'
        );
        CREATE TABLE transcript_segments (
            id INTEGER PRIMARY KEY AUTOINCREMENT,
            transcript_id TEXT NOT NULL,
            seq INTEGER NOT NULL,
            start_sec REAL NOT NULL,
            end_sec REAL NOT NULL,
            text TEXT NOT NULL
        );
        """
    )
    text = _MIGRATION_0242_SQLITE.read_text(encoding="utf-8")
    up_section = text.split("-- +goose Down", 1)[0]
    for block in up_section.split("-- +goose StatementBegin")[1:]:
        stmt = block.split("-- +goose StatementEnd", 1)[0].strip()
        if stmt:
            conn.executescript(stmt)
    conn.commit()
    conn.close()


def _make_bundle(
    root: Path,
    *,
    slug: str = "whisper-ar-v1-ct2",
    kind: str = "stt",
    runtime: str = "ct2",
    embedding_dim: int | None = 384,
    extra_files: dict[str, bytes] | None = None,
) -> Path:
    root.mkdir(parents=True, exist_ok=True)
    if extra_files is not None:
        files_data = extra_files
    elif runtime == "ct2":
        files_data = {"config.json": b'{"arch":"whisper"}', "model.bin": b"CT2WEIGHTS"}
    elif runtime == "mlx":
        files_data = {"config.json": b'{"arch":"whisper"}', "weights.safetensors": b"MLXWEIGHTS"}
    else:
        cfg_obj: dict[str, Any] = {"arch": "bert"}
        if embedding_dim is not None:
            cfg_obj["hidden_size"] = embedding_dim
        files_data = {
            "config.json": json.dumps(cfg_obj).encode("utf-8"),
            "model.safetensors": b"E5WEIGHTS",
        }
    manifest_files: dict[str, dict[str, Any]] = {}
    for rel, raw in files_data.items():
        fp = root / rel
        fp.parent.mkdir(parents=True, exist_ok=True)
        fp.write_bytes(raw)
        manifest_files[rel] = {
            "sha256": hashlib.sha256(raw).hexdigest(),
            "size_bytes": len(raw),
        }
    manifest: dict[str, Any] = {
        "schema_version": 1,
        "slug": slug,
        "name": f"Model {slug}",
        "kind": kind,
        "runtime": runtime,
        "base_model": (
            "openai/whisper-large-v3-turbo" if kind == "stt" else "intfloat/multilingual-e5-small"
        ),
        "dataset_manifest_sha256": "a" * 64,
        "eval_metrics": {"wer_norm": 0.08},
        "files": manifest_files,
    }
    if kind == "embedding" and embedding_dim is not None:
        manifest["embedding_dim"] = embedding_dim
    (root / MANIFEST_FILENAME).write_text(
        json.dumps(manifest, ensure_ascii=False, indent=2), encoding="utf-8"
    )
    return root


def test_import_and_resolve_ct2_mlx_shared_base_fingerprint_and_embedder_identity(
    tmp_path: Path, monkeypatch: pytest.MonkeyPatch
) -> None:
    cache = tmp_path / "cache"
    monkeypatch.setenv(MODEL_CACHE_ENV, str(cache))

    ct2_src = _make_bundle(
        tmp_path / "src-ct2", slug="whisper-ar-v1-ct2", kind="stt", runtime="ct2"
    )
    mlx_src = _make_bundle(
        tmp_path / "src-mlx", slug="whisper-ar-v1-mlx", kind="stt", runtime="mlx"
    )
    emb_src = _make_bundle(
        tmp_path / "src-emb",
        slug="e5-ar-v1",
        kind="embedding",
        runtime="sentence_transformers",
        embedding_dim=384,
    )

    imp_ct2 = import_custom_model(ct2_src)
    imp_mlx = import_custom_model(mlx_src)
    imp_emb = import_custom_model(emb_src)

    assert imp_ct2.install_dir == cache / "custom" / "whisper-ar-v1-ct2"
    assert imp_mlx.install_dir == cache / "custom" / "whisper-ar-v1-mlx"
    assert imp_emb.install_dir == cache / "custom" / "e5-ar-v1"
    assert imp_emb.manifest.embedding_dim == 384

    # Base logical slug resolves automatically to the worker's runtime, and BOTH engines
    # share the EXACT SAME canonical base STT fingerprint!
    ct2_path = engine.model_for(engine.CT2, "custom:whisper-ar-v1")
    mlx_path = engine.model_for(engine.MLX, "custom:whisper-ar-v1")
    assert ct2_path == str(imp_ct2.install_dir)
    assert mlx_path == str(imp_mlx.install_dir)
    assert engine.fingerprint_model(ct2_path) == "custom:whisper-ar-v1"
    assert engine.fingerprint_model(mlx_path) == "custom:whisper-ar-v1"
    assert engine.fingerprint_model("custom:whisper-ar-v1-ct2") == "custom:whisper-ar-v1"
    assert engine.fingerprint_model("custom:whisper-ar-v1-mlx") == "custom:whisper-ar-v1"

    # Embedder resolution & portable fingerprint custom:<slug>@<sha256_tree> (never absolute path!)
    monkeypatch.setenv("MAKTABA_EMBED_MODEL", "custom:e5-ar-v1")
    assert embed_model() == str(imp_emb.install_dir)
    expected_fp = f"custom:e5-ar-v1@{imp_emb.manifest.sha256_tree}"
    assert embed_model_fingerprint("custom:e5-ar-v1") == expected_fp
    assert embed_model_fingerprint(str(imp_emb.install_dir)) == expected_fp
    emb = E5Embedder("custom:e5-ar-v1")
    assert emb.model_path == str(imp_emb.install_dir)
    assert emb.model_name == expected_fp

    # Re-importing without overwrite fails cleanly; overwrite swaps atomically
    with pytest.raises(ModelImportError, match="already installed"):
        import_custom_model(ct2_src)
    imp_ct2_over = import_custom_model(ct2_src, overwrite=True)
    assert imp_ct2_over.manifest.sha256_tree == imp_ct2.manifest.sha256_tree


def test_import_rejects_pickle_wrong_dim_corruption_traversal_and_bad_slug(
    tmp_path: Path,
) -> None:
    # 1. Reject pytorch_model.bin pickle weights (safetensors only!)
    pickle_emb = _make_bundle(
        tmp_path / "pickle-emb",
        slug="e5-pickle-v1",
        kind="embedding",
        runtime="sentence_transformers",
        extra_files={
            "config.json": b'{"hidden_size":384}',
            "pytorch_model.bin": b"PICKLEBYTES",
        },
    )
    with pytest.raises(ModelImportError, match="safetensors required|rejected"):
        load_and_verify_manifest(pickle_emb)

    # 2. Reject wrong embedding_dim (must be 384 to match halfvec(384))
    wrong_dim = _make_bundle(
        tmp_path / "wrong-dim",
        slug="e5-dim-768",
        kind="embedding",
        runtime="sentence_transformers",
        embedding_dim=768,
    )
    with pytest.raises(ModelImportError, match="384"):
        load_and_verify_manifest(wrong_dim)

    # 3. Reject missing embedding_dim
    no_dim = _make_bundle(
        tmp_path / "no-dim",
        slug="e5-no-dim",
        kind="embedding",
        runtime="sentence_transformers",
        embedding_dim=None,
    )
    with pytest.raises(ModelImportError, match="384"):
        load_and_verify_manifest(no_dim)

    # 4. Corrupted weights
    corrupt = _make_bundle(tmp_path / "corrupt")
    (corrupt / "model.bin").write_bytes(b"TAMPERED!!")
    with pytest.raises(ModelImportError, match="SHA-256 mismatch|size mismatch"):
        load_and_verify_manifest(corrupt)

    # 5. Path traversal in manifest
    trav = _make_bundle(tmp_path / "trav")
    m = json.loads((trav / MANIFEST_FILENAME).read_text(encoding="utf-8"))
    m["files"]["../escape.bin"] = {"sha256": "0" * 64, "size_bytes": 1}
    (trav / MANIFEST_FILENAME).write_text(json.dumps(m), encoding="utf-8")
    with pytest.raises(ModelImportError, match="path traversal"):
        load_and_verify_manifest(trav)

    # 6. Invalid slug
    bad_slug = _make_bundle(tmp_path / "bad-slug", slug="BAD/SLUG!!")
    with pytest.raises(ModelImportError, match="invalid slug"):
        load_and_verify_manifest(bad_slug)

    # 7. Missing required runtime weight file
    no_weights = _make_bundle(
        tmp_path / "no-weights",
        slug="whisper-no-bin",
        kind="stt",
        runtime="ct2",
        extra_files={"config.json": b"{}"},
    )
    with pytest.raises(ModelImportError, match="missing required files"):
        load_and_verify_manifest(no_weights)

    # 8. Missing custom ref
    with pytest.raises(ModelImportError, match="not found"):
        resolve_custom_model_dir("custom:does-not-exist", cache_dir=tmp_path / "empty-cache")


@pytest.mark.asyncio
async def test_persist_custom_model_real_0242_schema_and_active_overwrite_guard(
    tmp_path: Path,
) -> None:
    db_path = tmp_path / "models.sqlite"
    _init_real_0242_sqlite(db_path)
    src = _make_bundle(tmp_path / "src")
    imported = import_custom_model(src, cache_dir=tmp_path / "cache")

    db = await connect_ml_db(f"sqlite:///{db_path}", read_only=False)
    try:
        id1 = await persist_custom_model(db, imported)
        row = await db.fetchrow(
            "SELECT id, slug, name, status, activated_at FROM custom_models WHERE id = $1",
            id1,
        )
        assert row is not None
        assert row["name"] == "Model whisper-ar-v1-ct2"
        assert row["status"] == "imported"

        # Mark evaluated then overwrite -> resets status back to imported & clears activated_at
        await db.execute(
            "UPDATE custom_models SET status = 'evaluated', activated_at = '2026-12-01T00:00:00Z'"
            " WHERE id = $1",
            id1,
        )
        id2 = await persist_custom_model(db, imported, overwrite=True)
        assert id2 == id1
        row2 = await db.fetchrow(
            "SELECT status, activated_at FROM custom_models WHERE id = $1", id1
        )
        assert row2["status"] == "imported"
        assert row2["activated_at"] is None

        # Mark active -> overwriting MUST be refused!
        await db.execute("UPDATE custom_models SET status = 'active' WHERE id = $1", id1)
        with pytest.raises(ModelImportError, match="cannot overwrite active"):
            await persist_custom_model(db, imported, overwrite=True)
    finally:
        await db.close()


@pytest.mark.asyncio
async def test_activation_settings_wire_transcribe_and_index_end_to_end(
    tmp_path: Path, monkeypatch: pytest.MonkeyPatch
) -> None:
    """Activating rules.transcription.custom_model / rules.search.custom_embed_model in
    app_settings changes both transcribe and index fingerprints without env vars."""
    from maktaba_fp_semantic_search.stages import index as index_stage
    from maktaba_fp_transcription.stages import transcribe as transcribe_stage

    cache = tmp_path / "cache"
    monkeypatch.setenv(MODEL_CACHE_ENV, str(cache))
    monkeypatch.delenv("MAKTABA_STT_MODEL", raising=False)
    monkeypatch.delenv("MAKTABA_EMBED_MODEL", raising=False)

    ct2_src = _make_bundle(tmp_path / "src-ct2", slug="whisper-e2e-ct2", kind="stt", runtime="ct2")
    mlx_src = _make_bundle(tmp_path / "src-mlx", slug="whisper-e2e-mlx", kind="stt", runtime="mlx")
    emb_src = _make_bundle(
        tmp_path / "src-emb",
        slug="e5-e2e",
        kind="embedding",
        runtime="sentence_transformers",
        embedding_dim=384,
    )
    import_custom_model(ct2_src, cache_dir=cache)
    import_custom_model(mlx_src, cache_dir=cache)
    imp_emb = import_custom_model(emb_src, cache_dir=cache)

    db_path = tmp_path / "e2e.sqlite"
    _init_real_0242_sqlite(db_path)
    db = await connect_ml_db(f"sqlite:///{db_path}", read_only=False)
    try:
        lib_id, vid, tid = str(uuid4()), str(uuid4()), str(uuid4())
        await db.execute("INSERT INTO libraries (id, name) VALUES ($1, 'L')", lib_id)
        await db.execute(
            "INSERT INTO videos (id, library_id, content_hash, size_bytes)"
            " VALUES ($1, $2, 'abc', 100)",
            vid,
            lib_id,
        )
        await db.execute(
            "INSERT INTO transcripts (id, video_id, is_active) VALUES ($1, $2, 1)", tid, vid
        )

        # Baseline fingerprints with default settings
        v_subject = Subject("video", UUID(vid))
        tr_before = await transcribe_stage.input_fingerprint(db, v_subject)
        idx_before = await index_stage.input_fingerprint(db, v_subject)
        assert tr_before is not None and idx_before is not None

        # Activate custom STT and custom embedder in app_settings (exact format Handler writes)
        await db.execute(
            "INSERT INTO app_settings (key, value) VALUES ($1, $2), ($3, $4)",
            "rules.transcription",
            json.dumps({"custom_model": "custom:whisper-e2e"}),
            "rules.search",
            json.dumps({"custom_embed_model": "custom:e5-e2e"}),
        )

        assert await active_embed_model_ref(db) == "custom:e5-e2e"
        tr_after = await transcribe_stage.input_fingerprint(db, v_subject)
        idx_after = await index_stage.input_fingerprint(db, v_subject)
        assert tr_after != tr_before
        assert idx_after != idx_before

        # Moving the cache to another directory keeps index_stage fingerprint IDENTICAL
        # because the fingerprint uses custom:<slug>@<sha256_tree>, never absolute path!
        cache2 = tmp_path / "cache-other-machine"
        import_custom_model(emb_src, cache_dir=cache2)
        monkeypatch.setenv(MODEL_CACHE_ENV, str(cache2))
        idx_other_machine = await index_stage.input_fingerprint(db, v_subject)
        assert idx_other_machine == idx_after
        assert (
            embed_model_fingerprint("custom:e5-e2e")
            == f"custom:e5-e2e@{imp_emb.manifest.sha256_tree}"
        )
    finally:
        from maktaba_pipeline.stt.placement import TranscriptionConfig

        transcribe_stage._RULES = TranscriptionConfig()
        await db.close()


@pytest.mark.asyncio
async def test_resolve_search_model_keeps_old_vectors_until_coverage_and_caches(
    monkeypatch: pytest.MonkeyPatch,
) -> None:
    from maktaba_pipeline.search import pgstore

    pgstore.forget_state()
    clock = [100.0]
    monkeypatch.setattr(pgstore, "_clock", lambda: clock[0])

    class _CoverageDB:
        def __init__(self, counts: dict[str, int]) -> None:
            self.counts = counts
            self.queries = 0
            self.deleted_batches: list[tuple[str, int]] = []

        async def fetchrow(self, sql: str, *args: Any) -> dict[str, int]:
            self.queries += 1
            preferred, fallback = str(args[0]), str(args[1])
            return {
                "preferred": self.counts.get(preferred, 0),
                "fallback": self.counts.get(fallback, 0),
            }

        async def execute(self, sql: str, *args: Any) -> str:
            if "DELETE FROM segment_embeddings" in sql:
                keep_model, limit = str(args[0]), int(args[1])
                self.deleted_batches.append((keep_model, limit))
                removed = 0
                for m in list(self.counts):
                    if m != keep_model:
                        removed += self.counts.pop(m)
                return f"DELETE {removed}"
            return "OK"

    # During rollout with (segment_id, model) coexistence: 10 new alongside all 100 old ->
    # keep serving old model so 0 videos disappear!
    db = _CoverageDB({"custom:e5@sha": 10, "intfloat/multilingual-e5-small": 100})
    chosen = await resolve_search_model(
        db, "custom:e5@sha", "intfloat/multilingual-e5-small", min_coverage=0.95
    )
    assert chosen == "intfloat/multilingual-e5-small"
    assert db.queries == 1

    # Second call within MODEL_RESOLVE_TTL_SEC uses cache (0 extra DB scans)
    clock[0] += 10.0
    chosen_cached = await resolve_search_model(
        db, "custom:e5@sha", "intfloat/multilingual-e5-small", min_coverage=0.95
    )
    assert chosen_cached == "intfloat/multilingual-e5-small"
    assert db.queries == 1

    # Pruning before cutover deletes NOTHING
    assert (
        await pgstore.prune_superseded_models(
            db, "custom:e5@sha", "intfloat/multilingual-e5-small", min_coverage=0.95
        )
        == 0
    )
    assert db.deleted_batches == []

    # Backfill reaches 96/100 alongside old rows; once cache TTL expires, switch completes
    db.counts["custom:e5@sha"] = 96
    clock[0] += pgstore.MODEL_RESOLVE_TTL_SEC + 1.0
    chosen2 = await resolve_search_model(
        db, "custom:e5@sha", "intfloat/multilingual-e5-small", min_coverage=0.95
    )
    assert chosen2 == "custom:e5@sha"
    assert db.queries == 2

    # After cutover, pruning reclaims old-model rows
    pruned = await pgstore.prune_superseded_models(
        db, "custom:e5@sha", "intfloat/multilingual-e5-small", min_coverage=0.95
    )
    assert pruned == 100
    assert db.deleted_batches == [("custom:e5@sha", 10_000)]

    # Verify PgVectorStore.search SQL explicitly filters by model
    seen_sql: list[tuple[str, tuple[Any, ...]]] = []

    class _Tx:
        async def __aenter__(self) -> None:
            return None

        async def __aexit__(self, *_: Any) -> None:
            return None

    class _CaptureDB:
        def transaction(self) -> _Tx:
            return _Tx()

        async def execute(self, sql: str, *args: Any) -> None:
            return None

        async def fetch(self, sql: str, *args: Any) -> list[Any]:
            seen_sql.append((sql, args))
            return []

    await PgVectorStore(_CaptureDB(), "custom:e5@sha").search([0.1, 0.2], k=5)
    assert len(seen_sql) == 1
    assert "model = $3" in seen_sql[0][0]
    assert seen_sql[0][1][2] == "custom:e5@sha"
    pgstore.forget_state()


@pytest.mark.asyncio
async def test_transcribe_worker_without_custom_stt_model_defers_and_declines_placement(
    tmp_path: Path, monkeypatch: pytest.MonkeyPatch
) -> None:
    """A worker lacking the active custom STT model declines placement via unavailable()
    and defers any already-claimed job via JobDeferred instead of failing."""
    from maktaba_fp_transcription.stages import transcribe as transcribe_stage

    from maktaba_pipeline.engine.context import JobDeferred
    from maktaba_pipeline.engine.graph import Subject
    from maktaba_pipeline.stt import engine as stt_engine
    from maktaba_pipeline.stt.placement import TranscriptionConfig

    monkeypatch.setenv(MODEL_CACHE_ENV, str(tmp_path / "empty-cache"))
    monkeypatch.setattr(stt_engine, "current", lambda: stt_engine.CT2)
    monkeypatch.setattr(transcribe_stage.importlib.util, "find_spec", lambda name: object())
    monkeypatch.setattr(
        transcribe_stage,
        "_RULES",
        TranscriptionConfig(custom_model="custom:not-installed-here"),
    )

    why = transcribe_stage.unavailable()
    assert why is not None and "not installed" in why

    # Claimed job hitting input_fingerprint raises JobDeferred (no failure)
    db_path = tmp_path / "missing_stt.sqlite"
    _init_real_0242_sqlite(db_path)
    db = await connect_ml_db(f"sqlite:///{db_path}", read_only=False)
    try:
        lib_id, vid = str(uuid4()), str(uuid4())
        await db.execute("INSERT INTO libraries (id, name) VALUES ($1, 'L')", lib_id)
        await db.execute(
            "INSERT INTO videos (id, library_id, content_hash, size_bytes)"
            " VALUES ($1, $2, 'abc', 100)",
            vid,
            lib_id,
        )
        await db.execute(
            "INSERT INTO app_settings (key, value) VALUES ($1, $2)",
            "rules.transcription",
            json.dumps({"custom_model": "custom:not-installed-here"}),
        )
        with pytest.raises(JobDeferred, match="custom speech model not installed"):
            await transcribe_stage.input_fingerprint(db, Subject("video", UUID(vid)))
    finally:
        transcribe_stage._RULES = TranscriptionConfig()
        await db.close()
