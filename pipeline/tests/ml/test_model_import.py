"""Unit tests for custom model verification, installation, and resolution (Story 61.08)."""

from __future__ import annotations

import hashlib
import json
from pathlib import Path
from typing import Any

import pytest

from maktaba_pipeline.ml.model_import import (
    MANIFEST_FILENAME,
    MODEL_CACHE_ENV,
    ModelImportError,
    import_custom_model,
    load_and_verify_manifest,
    persist_custom_model,
    resolve_custom_model_dir,
)
from maktaba_pipeline.search.semantic import E5Embedder, embed_model
from maktaba_pipeline.stt import engine


def _make_bundle(
    root: Path,
    *,
    slug: str = "whisper-ar-v1-ct2",
    kind: str = "stt",
    runtime: str = "ct2",
    extra_files: dict[str, bytes] | None = None,
) -> Path:
    root.mkdir(parents=True, exist_ok=True)
    files_data = (
        extra_files
        if extra_files is not None
        else (
            {"config.json": b'{"arch":"whisper"}', "model.bin": b"CT2WEIGHTS"}
            if runtime == "ct2"
            else (
                {"config.json": b'{"arch":"whisper"}', "weights.safetensors": b"MLXWEIGHTS"}
                if runtime == "mlx"
                else {"config.json": b'{"arch":"bert"}', "model.safetensors": b"E5WEIGHTS"}
            )
        )
    )
    manifest_files: dict[str, dict[str, Any]] = {}
    for rel, raw in files_data.items():
        fp = root / rel
        fp.parent.mkdir(parents=True, exist_ok=True)
        fp.write_bytes(raw)
        manifest_files[rel] = {
            "sha256": hashlib.sha256(raw).hexdigest(),
            "size_bytes": len(raw),
        }
    manifest = {
        "schema_version": 1,
        "slug": slug,
        "kind": kind,
        "runtime": runtime,
        "base_model": "openai/whisper-large-v3-turbo"
        if kind == "stt"
        else "intfloat/multilingual-e5-small",
        "dataset_manifest_sha256": "a" * 64,
        "eval_metrics": {"wer_norm": 0.08},
        "files": manifest_files,
    }
    (root / MANIFEST_FILENAME).write_text(
        json.dumps(manifest, ensure_ascii=False, indent=2), encoding="utf-8"
    )
    return root


def test_import_and_resolve_ct2_mlx_and_embedder_models(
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
    )

    imp_ct2 = import_custom_model(ct2_src)
    imp_mlx = import_custom_model(mlx_src)
    imp_emb = import_custom_model(emb_src)

    assert imp_ct2.install_dir == cache / "custom" / "whisper-ar-v1-ct2"
    assert imp_mlx.install_dir == cache / "custom" / "whisper-ar-v1-mlx"
    assert imp_emb.install_dir == cache / "custom" / "e5-ar-v1"

    # Base logical slug resolves automatically to the worker's runtime!
    assert engine.model_for(engine.CT2, "custom:whisper-ar-v1") == str(imp_ct2.install_dir)
    assert engine.model_for(engine.MLX, "custom:whisper-ar-v1") == str(imp_mlx.install_dir)
    assert engine.fingerprint_model(str(imp_ct2.install_dir)) == "custom:whisper-ar-v1-ct2"
    assert engine.fingerprint_model("custom:whisper-ar-v1") == "custom:whisper-ar-v1"

    # Embedder resolution via MAKTABA_EMBED_MODEL and E5Embedder
    monkeypatch.setenv("MAKTABA_EMBED_MODEL", "custom:e5-ar-v1")
    assert embed_model() == str(imp_emb.install_dir)
    emb = E5Embedder("custom:e5-ar-v1")
    assert emb.model_name == str(imp_emb.install_dir)

    # Re-importing without overwrite fails cleanly
    with pytest.raises(ModelImportError, match="already installed"):
        import_custom_model(ct2_src)
    imp_ct2_over = import_custom_model(ct2_src, overwrite=True)
    assert imp_ct2_over.manifest.sha256_tree == imp_ct2.manifest.sha256_tree


def test_import_rejects_corruption_traversal_bad_slug_and_missing_weights(tmp_path: Path) -> None:
    # 1. Corrupted weights
    corrupt = _make_bundle(tmp_path / "corrupt")
    (corrupt / "model.bin").write_bytes(b"TAMPERED!!")
    with pytest.raises(ModelImportError, match="SHA-256 mismatch|size mismatch"):
        load_and_verify_manifest(corrupt)

    # 2. Path traversal in manifest
    trav = _make_bundle(tmp_path / "trav")
    m = json.loads((trav / MANIFEST_FILENAME).read_text(encoding="utf-8"))
    m["files"]["../escape.bin"] = {"sha256": "0" * 64, "size_bytes": 1}
    (trav / MANIFEST_FILENAME).write_text(json.dumps(m), encoding="utf-8")
    with pytest.raises(ModelImportError, match="path traversal"):
        load_and_verify_manifest(trav)

    # 3. Invalid slug
    bad_slug = _make_bundle(tmp_path / "bad-slug", slug="BAD/SLUG!!")
    with pytest.raises(ModelImportError, match="invalid slug"):
        load_and_verify_manifest(bad_slug)

    # 4. Missing required runtime weight file
    no_weights = _make_bundle(
        tmp_path / "no-weights",
        slug="whisper-no-bin",
        kind="stt",
        runtime="ct2",
        extra_files={"config.json": b"{}"},
    )
    with pytest.raises(ModelImportError, match="missing required files"):
        load_and_verify_manifest(no_weights)

    # 5. Missing custom ref
    with pytest.raises(ModelImportError, match="not found"):
        resolve_custom_model_dir("custom:does-not-exist", cache_dir=tmp_path / "empty-cache")


@pytest.mark.asyncio
async def test_persist_custom_model_inserts_and_updates(tmp_path: Path) -> None:
    src = _make_bundle(tmp_path / "src")
    imported = import_custom_model(src, cache_dir=tmp_path / "cache")

    class FakeDB:
        def __init__(self) -> None:
            self.rows: dict[str, str] = {}
            self.calls: list[str] = []

        async def fetchrow(self, sql: str, *args: Any) -> Any:
            slug = args[0]
            if slug in self.rows:
                return {"id": self.rows[slug]}
            return None

        async def execute(self, sql: str, *args: Any) -> None:
            self.calls.append(sql)
            if sql.startswith("INSERT INTO custom_models"):
                self.rows[str(args[1])] = str(args[0])

    db = FakeDB()
    id1 = await persist_custom_model(db, imported)
    id2 = await persist_custom_model(db, imported)
    assert id1 == id2
    assert any(s.startswith("INSERT INTO custom_models") for s in db.calls)
    assert any(s.startswith("UPDATE custom_models") for s in db.calls)
