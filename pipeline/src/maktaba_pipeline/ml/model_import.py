"""Local custom model verification, installation, and resolver (Epic 61, Story 61.08).

Verifies ``maktaba-model.json`` manifests exported from Google Colab (Story 61.07),
checks SHA-256 and byte size of every declared file (rejecting path traversal, missing
files, or corrupt weights before copying anything), installs into
``<MAKTABA_MODEL_CACHE_DIR>/custom/<slug>/``, and resolves ``custom:<slug>`` references
for :mod:`maktaba_pipeline.stt.engine` and :mod:`maktaba_pipeline.search.semantic`
without touching signed ``shared/components/catalog.toml``.
"""

from __future__ import annotations

import hashlib
import json
import os
import re
import shutil
from collections.abc import Mapping
from dataclasses import dataclass
from pathlib import Path
from typing import Any
from uuid import uuid4

from ..engine.sql import uid

__all__ = [
    "CUSTOM_PREFIX",
    "MANIFEST_FILENAME",
    "MODEL_CACHE_ENV",
    "SLUG_RE",
    "CustomModelManifest",
    "ImportedModel",
    "ModelImportError",
    "custom_models_root",
    "import_custom_model",
    "is_custom_ref",
    "load_and_verify_manifest",
    "persist_custom_model",
    "read_installed_slug",
    "resolve_custom_model_dir",
]

MODEL_CACHE_ENV = "MAKTABA_MODEL_CACHE_DIR"
CUSTOM_PREFIX = "custom:"
MANIFEST_FILENAME = "maktaba-model.json"

SLUG_RE = re.compile(r"^[a-z0-9][a-z0-9._-]{1,62}[a-z0-9]$")

_KIND_RUNTIMES: dict[str, tuple[str, ...]] = {
    "stt": ("ct2", "mlx"),
    "embedding": ("sentence_transformers",),
}


class ModelImportError(RuntimeError):
    """Raised when a custom model bundle fails manifest, checksum, or layout validation."""


@dataclass(frozen=True, slots=True)
class CustomModelManifest:
    schema_version: int
    slug: str
    kind: str
    runtime: str
    base_model: str
    dataset_manifest_sha256: str
    eval_metrics: Mapping[str, Any]
    files: Mapping[str, Mapping[str, Any]]
    sha256_tree: str
    raw: Mapping[str, Any]


@dataclass(frozen=True, slots=True)
class ImportedModel:
    manifest: CustomModelManifest
    install_dir: Path

    @property
    def ref(self) -> str:
        return f"{CUSTOM_PREFIX}{self.manifest.slug}"

    def as_dict(self) -> dict[str, Any]:
        return {
            "ref": self.ref,
            "slug": self.manifest.slug,
            "kind": self.manifest.kind,
            "runtime": self.manifest.runtime,
            "base_model": self.manifest.base_model,
            "install_dir": str(self.install_dir),
            "sha256_tree": self.manifest.sha256_tree,
            "file_count": len(self.manifest.files),
            "eval_metrics": dict(self.manifest.eval_metrics),
        }


def is_custom_ref(model: str | None) -> bool:
    return bool(model and model.strip().startswith(CUSTOM_PREFIX))


def custom_models_root(cache_dir: Path | None = None) -> Path:
    if cache_dir is not None:
        return cache_dir / "custom"
    env_dir = os.getenv(MODEL_CACHE_ENV, "").strip()
    base = Path(env_dir).expanduser() if env_dir else (Path.home() / ".maktaba" / "models")
    return base / "custom"


def _sha256_file(path: Path) -> str:
    h = hashlib.sha256()
    with path.open("rb") as f:
        for chunk in iter(lambda: f.read(1 << 20), b""):
            h.update(chunk)
    return h.hexdigest()


def _safe_rel_path(root: Path, rel: str) -> Path:
    if not rel or rel.startswith(("/", "\\")) or "\x00" in rel:
        raise ModelImportError(f"invalid relative path in manifest: {rel!r}")
    p = Path(rel)
    if p.is_absolute() or ".." in p.parts:
        raise ModelImportError(f"path traversal rejected in manifest: {rel!r}")
    resolved_root = root.resolve()
    candidate = (root / p).resolve()
    try:
        candidate.relative_to(resolved_root)
    except ValueError as exc:
        raise ModelImportError(f"path escapes model directory: {rel!r}") from exc
    return candidate


def _check_runtime_layout(runtime: str, file_keys: set[str]) -> None:
    if runtime == "ct2":
        missing = [f for f in ("config.json", "model.bin") if f not in file_keys]
        if missing:
            raise ModelImportError(f"ct2 model missing required files: {missing}")
    elif runtime == "mlx":
        if "config.json" not in file_keys:
            raise ModelImportError("mlx model missing required file: config.json")
        if not ({"weights.safetensors", "weights.npz"} & file_keys):
            raise ModelImportError("mlx model must include weights.safetensors or weights.npz")
    elif runtime == "sentence_transformers":
        if "config.json" not in file_keys:
            raise ModelImportError("sentence_transformers model missing required file: config.json")
        if not ({"model.safetensors", "pytorch_model.bin"} & file_keys):
            raise ModelImportError(
                "sentence_transformers model must include model.safetensors or pytorch_model.bin"
            )


def load_and_verify_manifest(source_dir: Path) -> CustomModelManifest:
    """Parse ``maktaba-model.json`` and verify every file's SHA-256, size, and runtime layout."""
    manifest_path = source_dir / MANIFEST_FILENAME
    if not manifest_path.is_file():
        raise ModelImportError(f"missing {MANIFEST_FILENAME} in {source_dir}")

    try:
        raw = json.loads(manifest_path.read_text(encoding="utf-8"))
    except (OSError, json.JSONDecodeError) as exc:
        raise ModelImportError(f"invalid {MANIFEST_FILENAME}: {exc}") from exc

    if not isinstance(raw, dict):
        raise ModelImportError(f"{MANIFEST_FILENAME} root must be a JSON object")

    schema_version = raw.get("schema_version")
    if schema_version != 1:
        raise ModelImportError(f"unsupported schema_version: {schema_version!r} (expected 1)")

    slug = str(raw.get("slug", "")).strip()
    if not SLUG_RE.match(slug):
        raise ModelImportError(
            f"invalid slug {slug!r}: must match {SLUG_RE.pattern} (lowercase alnum/._-)"
        )

    kind = str(raw.get("kind", "")).strip()
    runtime = str(raw.get("runtime", "")).strip()
    if kind not in _KIND_RUNTIMES:
        raise ModelImportError(
            f"unsupported kind {kind!r} (expected one of {list(_KIND_RUNTIMES)})"
        )
    if runtime not in _KIND_RUNTIMES[kind]:
        raise ModelImportError(
            f"runtime {runtime!r} incompatible with kind {kind!r} "
            f"(expected one of {_KIND_RUNTIMES[kind]})"
        )

    files = raw.get("files")
    if not isinstance(files, dict) or not files:
        raise ModelImportError("manifest must declare a non-empty 'files' map")

    canonical_lines: list[str] = []
    verified_files: dict[str, dict[str, Any]] = {}
    for rel in sorted(files.keys()):
        meta = files[rel]
        if not isinstance(meta, dict):
            raise ModelImportError(f"file metadata for {rel!r} must be an object")
        want_sha = str(meta.get("sha256", "")).strip().lower()
        if len(want_sha) != 64 or any(c not in "0123456789abcdef" for c in want_sha):
            raise ModelImportError(f"invalid sha256 for {rel!r}: {want_sha!r}")
        want_size = meta.get("size_bytes")
        if not isinstance(want_size, int) or want_size < 0:
            raise ModelImportError(f"invalid size_bytes for {rel!r}: {want_size!r}")

        fp = _safe_rel_path(source_dir, str(rel))
        if not fp.is_file():
            raise ModelImportError(f"declared file missing: {rel}")

        got_size = fp.stat().st_size
        if got_size != want_size:
            raise ModelImportError(
                f"size mismatch for {rel}: got {got_size} bytes, expected {want_size}"
            )
        got_sha = _sha256_file(fp)
        if got_sha != want_sha:
            raise ModelImportError(
                f"SHA-256 mismatch for {rel}: got {got_sha}, expected {want_sha}"
            )

        verified_files[str(rel)] = {"sha256": want_sha, "size_bytes": want_size}
        canonical_lines.append(f"{rel}:{want_sha}:{want_size}")

    _check_runtime_layout(runtime, set(verified_files.keys()))

    sha256_tree = hashlib.sha256("\n".join(canonical_lines).encode("utf-8")).hexdigest()
    return CustomModelManifest(
        schema_version=1,
        slug=slug,
        kind=kind,
        runtime=runtime,
        base_model=str(raw.get("base_model", "")).strip(),
        dataset_manifest_sha256=str(raw.get("dataset_manifest_sha256", "")).strip(),
        eval_metrics=dict(raw.get("eval_metrics") or {}),
        files=verified_files,
        sha256_tree=sha256_tree,
        raw=raw,
    )


def import_custom_model(
    source_dir: Path,
    *,
    cache_dir: Path | None = None,
    overwrite: bool = False,
) -> ImportedModel:
    """Verify ``source_dir`` and copy it atomically into ``<cache_dir>/custom/<slug>/``."""
    manifest = load_and_verify_manifest(source_dir)
    root = custom_models_root(cache_dir)
    dest = root / manifest.slug

    if dest.exists():
        if not overwrite:
            raise ModelImportError(
                f"custom model {manifest.slug!r} already installed at {dest}; pass overwrite=True"
            )
        shutil.rmtree(dest)

    root.mkdir(parents=True, exist_ok=True)
    staging = root / f".{manifest.slug}.staging-{uuid4().hex[:8]}"
    try:
        staging.mkdir(parents=True, exist_ok=False)
        for rel in manifest.files:
            src_file = _safe_rel_path(source_dir, rel)
            dst_file = staging / rel
            dst_file.parent.mkdir(parents=True, exist_ok=True)
            shutil.copy2(src_file, dst_file)
        shutil.copy2(source_dir / MANIFEST_FILENAME, staging / MANIFEST_FILENAME)
        staging.rename(dest)
    except Exception:
        shutil.rmtree(staging, ignore_errors=True)
        raise

    return ImportedModel(manifest=manifest, install_dir=dest)


async def persist_custom_model(db: Any, imported: ImportedModel) -> str:
    """Insert or update ``custom_models`` for an imported model."""
    m = imported.manifest
    model_id = str(uuid4())
    metrics_json = json.dumps(dict(m.eval_metrics), ensure_ascii=False)
    manifest_json = json.dumps(dict(m.raw), ensure_ascii=False)
    row = await db.fetchrow(
        "SELECT id FROM custom_models WHERE slug = $1",
        m.slug,
    )
    if row is not None:
        existing_id = str(row["id"])
        await db.execute(
            "UPDATE custom_models SET kind = $1, runtime = $2, base_model = $3,"
            " local_path = $4, sha256_tree = $5, dataset_manifest_sha256 = $6,"
            " eval_metrics = $7, manifest = $8, updated_at = CURRENT_TIMESTAMP"
            " WHERE id = $9",
            m.kind,
            m.runtime,
            m.base_model,
            str(imported.install_dir),
            m.sha256_tree,
            m.dataset_manifest_sha256 or None,
            metrics_json,
            manifest_json,
            uid(existing_id),
        )
        return existing_id

    await db.execute(
        "INSERT INTO custom_models"
        " (id, slug, kind, runtime, base_model, local_path, sha256_tree,"
        "  dataset_manifest_sha256, status, eval_metrics, manifest)"
        " VALUES ($1, $2, $3, $4, $5, $6, $7, $8, 'imported', $9, $10)",
        uid(model_id),
        m.slug,
        m.kind,
        m.runtime,
        m.base_model,
        str(imported.install_dir),
        m.sha256_tree,
        m.dataset_manifest_sha256 or None,
        metrics_json,
        manifest_json,
    )
    return model_id


def resolve_custom_model_dir(
    ref: str,
    *,
    kind: str | None = None,
    runtime: str | None = None,
    cache_dir: Path | None = None,
) -> Path:
    """Resolve ``custom:<slug>`` to its verified local install directory.

    If ``runtime`` is given (e.g. ``"ct2"`` or ``"mlx"``) and ``<slug>`` is not directly
    present, also checks ``<slug>-<runtime>`` so a single logical setting like
    ``custom:whisper-turbo-ar-v1`` works seamlessly across MLX Macs and CTranslate2 Linux/Windows
    workers.
    """
    raw = ref.strip()
    if not raw.startswith(CUSTOM_PREFIX):
        raise ModelImportError(f"not a custom model ref: {ref!r}")
    slug = raw[len(CUSTOM_PREFIX) :].strip()
    if not SLUG_RE.match(slug):
        raise ModelImportError(f"invalid custom model slug: {slug!r}")

    root = custom_models_root(cache_dir)
    candidates = [root / slug]
    if runtime and not slug.endswith(f"-{runtime}"):
        candidates.append(root / f"{slug}-{runtime}")

    for folder in candidates:
        manifest_file = folder / MANIFEST_FILENAME
        if not manifest_file.is_file():
            continue
        data = json.loads(manifest_file.read_text(encoding="utf-8"))
        if kind and data.get("kind") != kind:
            continue
        if runtime and data.get("runtime") != runtime:
            continue
        return folder

    raise ModelImportError(
        f"custom model {ref!r} (kind={kind}, runtime={runtime}) not found in {root}"
    )


def read_installed_slug(model_path: str) -> str | None:
    """Return the custom slug if ``model_path`` has a valid ``maktaba-model.json``."""
    p = Path(model_path).expanduser()
    manifest_file = p / MANIFEST_FILENAME
    if not manifest_file.is_file():
        return None
    try:
        data = json.loads(manifest_file.read_text(encoding="utf-8"))
    except (OSError, json.JSONDecodeError):
        return None
    slug = str(data.get("slug", "")).strip()
    return slug if SLUG_RE.match(slug) else None
