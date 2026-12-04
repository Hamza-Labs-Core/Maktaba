"""Local custom model verification, installation, and resolver (Epic 61, Story 61.08).

Verifies ``maktaba-model.json`` manifests exported from Google Colab (Story 61.07),
checks SHA-256 and byte size of every declared file (rejecting path traversal, pickle
weights such as ``pytorch_model.bin``, wrong embedding dimensions, missing files, or
corrupt weights before touching the cache), installs atomically into
``<MAKTABA_MODEL_CACHE_DIR>/custom/<slug>/``, and resolves ``custom:<slug>`` references
for :mod:`maktaba_pipeline.stt.engine` and offline embedder evaluation in
:mod:`maktaba_pipeline.ml.compare` without touching signed
``shared/components/catalog.toml``.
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
    "EXPECTED_EMBEDDING_DIM",
    "MANIFEST_FILENAME",
    "MODEL_CACHE_ENV",
    "SLUG_RE",
    "CustomModelManifest",
    "ImportedModel",
    "ModelImportError",
    "canonical_stt_slug",
    "compute_sha256_tree",
    "custom_models_root",
    "import_custom_model",
    "is_custom_ref",
    "load_and_verify_manifest",
    "persist_custom_model",
    "read_installed_model_identity",
    "read_installed_slug",
    "resolve_custom_model_dir",
]

MODEL_CACHE_ENV = "MAKTABA_MODEL_CACHE_DIR"
CUSTOM_PREFIX = "custom:"
MANIFEST_FILENAME = "maktaba-model.json"
EXPECTED_EMBEDDING_DIM = 384

SLUG_RE = re.compile(r"^[a-z0-9][a-z0-9._-]{1,62}[a-z0-9]$")

_KIND_RUNTIMES: dict[str, tuple[str, ...]] = {
    "stt": ("ct2", "mlx"),
    "embedding": ("sentence_transformers",),
}

_PICKLE_EXTS = (".pkl", ".pickle", ".pt", ".pth")


class ModelImportError(RuntimeError):
    """Raised when a custom model bundle fails manifest, checksum, or layout validation."""


@dataclass(frozen=True, slots=True)
class CustomModelManifest:
    schema_version: int
    slug: str
    name: str
    kind: str
    runtime: str
    base_model: str
    dataset_manifest_sha256: str
    eval_metrics: Mapping[str, Any]
    files: Mapping[str, Mapping[str, Any]]
    sha256_tree: str
    embedding_dim: int | None
    raw: Mapping[str, Any]


@dataclass(frozen=True, slots=True)
class ImportedModel:
    manifest: CustomModelManifest
    install_dir: Path

    @property
    def ref(self) -> str:
        return f"{CUSTOM_PREFIX}{self.manifest.slug}"

    def as_dict(self) -> dict[str, Any]:
        out: dict[str, Any] = {
            "ref": self.ref,
            "slug": self.manifest.slug,
            "name": self.manifest.name,
            "kind": self.manifest.kind,
            "runtime": self.manifest.runtime,
            "base_model": self.manifest.base_model,
            "install_dir": str(self.install_dir),
            "sha256_tree": self.manifest.sha256_tree,
            "file_count": len(self.manifest.files),
            "eval_metrics": dict(self.manifest.eval_metrics),
        }
        if self.manifest.embedding_dim is not None:
            out["embedding_dim"] = self.manifest.embedding_dim
        return out


def is_custom_ref(model: str | None) -> bool:
    return bool(model and model.strip().startswith(CUSTOM_PREFIX))


def canonical_stt_slug(slug: str) -> str:
    """Shared base STT slug across engines: strips trailing ``-ct2`` / ``-mlx`` runtime tag."""
    s = slug.strip()
    for suffix in ("-ct2", "-mlx"):
        if s.endswith(suffix) and len(s) > len(suffix) + 2:
            return s[: -len(suffix)]
    return s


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


def compute_sha256_tree(files: Mapping[str, Mapping[str, Any]]) -> str:
    canonical_lines = [
        f"{rel}:{str(files[rel]['sha256']).strip().lower()}:{int(files[rel]['size_bytes'])}"
        for rel in sorted(files.keys())
    ]
    return hashlib.sha256("\n".join(canonical_lines).encode("utf-8")).hexdigest()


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
    for rel in sorted(file_keys):
        low = rel.lower()
        if low.endswith(_PICKLE_EXTS):
            raise ModelImportError(
                f"unsafe pickle weight file rejected: {rel!r} (export safetensors instead)"
            )
        if runtime != "ct2" and (low.endswith(".bin") or Path(low).name == "pytorch_model.bin"):
            raise ModelImportError(
                f"pytorch/pickle binary weight file rejected: {rel!r} (safetensors required)"
            )

    if runtime == "ct2":
        missing = [f for f in ("config.json", "model.bin") if f not in file_keys]
        if missing:
            raise ModelImportError(f"ct2 model missing required files: {missing}")
    elif runtime == "mlx":
        if "config.json" not in file_keys:
            raise ModelImportError("mlx model missing required file: config.json")
        if "weights.safetensors" not in file_keys:
            raise ModelImportError("mlx model must include weights.safetensors")
    elif runtime == "sentence_transformers":
        if "config.json" not in file_keys:
            raise ModelImportError("sentence_transformers model missing required file: config.json")
        if "model.safetensors" not in file_keys:
            raise ModelImportError(
                "sentence_transformers model must include model.safetensors (safetensors only)"
            )


def _check_embedding_dim(source_dir: Path, raw: Mapping[str, Any]) -> int:
    """Enforce ``embedding_dim == 384`` (matching ``segment_embeddings.embedding halfvec(384)``)."""
    manifest_dim: int | None = None
    if "embedding_dim" in raw and raw["embedding_dim"] is not None:
        val = raw["embedding_dim"]
        if isinstance(val, bool) or not isinstance(val, int):
            raise ModelImportError(f"invalid embedding_dim in manifest: {val!r}")
        manifest_dim = val

    config_dim: int | None = None
    cfg_path = source_dir / "config.json"
    if cfg_path.is_file():
        try:
            cfg = json.loads(cfg_path.read_text(encoding="utf-8"))
        except (OSError, json.JSONDecodeError) as exc:
            raise ModelImportError(f"invalid config.json: {exc}") from exc
        if isinstance(cfg, dict):
            hs = cfg.get("hidden_size")
            if isinstance(hs, int) and not isinstance(hs, bool):
                config_dim = hs

    if manifest_dim is not None and config_dim is not None and manifest_dim != config_dim:
        raise ModelImportError(
            f"embedding_dim mismatch: manifest={manifest_dim} "
            f"vs config.json hidden_size={config_dim}"
        )

    dim = manifest_dim if manifest_dim is not None else config_dim
    if dim is None:
        raise ModelImportError(
            f"embedding model must declare embedding_dim={EXPECTED_EMBEDDING_DIM} "
            f"(in {MANIFEST_FILENAME} or config.json hidden_size)"
        )
    if dim != EXPECTED_EMBEDDING_DIM:
        raise ModelImportError(
            f"unsupported embedding_dim={dim}: segment_embeddings requires "
            f"halfvec({EXPECTED_EMBEDDING_DIM})"
        )
    return dim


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

    name = str(raw.get("name", "")).strip() or slug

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

    verified_files: dict[str, dict[str, Any]] = {}
    for rel in sorted(files.keys()):
        meta = files[rel]
        if not isinstance(meta, dict):
            raise ModelImportError(f"file metadata for {rel!r} must be an object")
        want_sha = str(meta.get("sha256", "")).strip().lower()
        if len(want_sha) != 64 or any(c not in "0123456789abcdef" for c in want_sha):
            raise ModelImportError(f"invalid sha256 for {rel!r}: {want_sha!r}")
        want_size = meta.get("size_bytes")
        if not isinstance(want_size, int) or isinstance(want_size, bool) or want_size < 0:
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

    _check_runtime_layout(runtime, set(verified_files.keys()))

    embedding_dim: int | None = None
    if kind == "embedding":
        embedding_dim = _check_embedding_dim(source_dir, raw)

    sha256_tree = compute_sha256_tree(verified_files)
    enriched_raw = dict(raw)
    enriched_raw.setdefault("name", name)
    if embedding_dim is not None:
        enriched_raw["embedding_dim"] = embedding_dim

    return CustomModelManifest(
        schema_version=1,
        slug=slug,
        name=name,
        kind=kind,
        runtime=runtime,
        base_model=str(raw.get("base_model", "")).strip(),
        dataset_manifest_sha256=str(raw.get("dataset_manifest_sha256", "")).strip(),
        eval_metrics=dict(raw.get("eval_metrics") or {}),
        files=verified_files,
        sha256_tree=sha256_tree,
        embedding_dim=embedding_dim,
        raw=enriched_raw,
    )


def import_custom_model(
    source_dir: Path,
    *,
    cache_dir: Path | None = None,
    overwrite: bool = False,
) -> ImportedModel:
    """Verify ``source_dir`` and swap it atomically into ``<cache_dir>/custom/<slug>/``."""
    manifest = load_and_verify_manifest(source_dir)
    root = custom_models_root(cache_dir)
    dest = root / manifest.slug

    if dest.exists() and not overwrite:
        raise ModelImportError(
            f"custom model {manifest.slug!r} already installed at {dest}; pass overwrite=True"
        )

    root.mkdir(parents=True, exist_ok=True)
    staging = root / f".{manifest.slug}.staging-{uuid4().hex[:8]}"
    backup: Path | None = None
    try:
        staging.mkdir(parents=True, exist_ok=False)
        for rel in manifest.files:
            src_file = _safe_rel_path(source_dir, rel)
            dst_file = staging / rel
            dst_file.parent.mkdir(parents=True, exist_ok=True)
            shutil.copy2(src_file, dst_file)
        shutil.copy2(source_dir / MANIFEST_FILENAME, staging / MANIFEST_FILENAME)

        if dest.exists():
            backup = root / f".{manifest.slug}.old-{uuid4().hex[:8]}"
            dest.rename(backup)
        try:
            staging.rename(dest)
        except Exception:
            if backup is not None and backup.exists() and not dest.exists():
                backup.rename(dest)
            raise
    except Exception:
        shutil.rmtree(staging, ignore_errors=True)
        raise
    else:
        if backup is not None and backup.exists():
            shutil.rmtree(backup, ignore_errors=True)

    return ImportedModel(manifest=manifest, install_dir=dest)


async def ensure_slug_not_active(db: Any, slug: str) -> None:
    """Raise :class:`ModelImportError` if ``slug`` is currently active in ``custom_models``."""
    row = await db.fetchrow("SELECT status FROM custom_models WHERE slug = $1", slug)
    if row is not None and str(row["status"]) == "active":
        raise ModelImportError(
            f"cannot overwrite active custom model {slug!r}; activate another model first"
        )


async def persist_custom_model(
    db: Any,
    imported: ImportedModel,
    *,
    overwrite: bool = False,
) -> str:
    """Insert or update ``custom_models`` matching migration 0242 columns.

    Refuses to overwrite an ``active`` slug; when overwriting a non-active slug, resets
    ``status`` to ``'imported'`` and clears ``activated_at`` so stale evaluation/activation
    state is never carried over to new weights.
    """
    m = imported.manifest
    model_id = str(uuid4())
    manifest_json = json.dumps(dict(m.raw), ensure_ascii=False)

    async with db.transaction():
        row = await db.fetchrow(
            "SELECT id, status FROM custom_models WHERE slug = $1",
            m.slug,
        )
        if row is not None:
            if str(row["status"]) == "active":
                raise ModelImportError(
                    f"cannot overwrite active custom model {m.slug!r}; activate another model first"
                )
            if not overwrite:
                raise ModelImportError(
                    f"custom model {m.slug!r} already exists in database; pass overwrite=True"
                )
            existing_id = str(row["id"])
            await db.execute(
                "UPDATE custom_models"
                " SET kind = $1, runtime = $2, name = $3, base_model = $4,"
                "     local_path = $5, manifest = $6, sha256_tree = $7,"
                "     status = 'imported', activated_at = NULL"
                " WHERE id = $8",
                m.kind,
                m.runtime,
                m.name,
                m.base_model,
                str(imported.install_dir),
                manifest_json,
                m.sha256_tree,
                uid(existing_id),
            )
            return existing_id

        await db.execute(
            "INSERT INTO custom_models"
            " (id, slug, kind, runtime, name, base_model, local_path, manifest, sha256_tree,"
            "  status)"
            " VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, 'imported')",
            uid(model_id),
            m.slug,
            m.kind,
            m.runtime,
            m.name,
            m.base_model,
            str(imported.install_dir),
            manifest_json,
            m.sha256_tree,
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


def read_installed_model_identity(
    ref_or_path: str,
    *,
    kind: str | None = None,
    runtime: str | None = None,
    cache_dir: Path | None = None,
) -> tuple[str, str] | None:
    """Return ``(slug, sha256_tree)`` for a ``custom:<slug>`` ref or local model directory."""
    raw = (ref_or_path or "").strip()
    if not raw:
        return None
    if raw.startswith(CUSTOM_PREFIX):
        try:
            folder = resolve_custom_model_dir(raw, kind=kind, runtime=runtime, cache_dir=cache_dir)
        except ModelImportError:
            return None
    else:
        folder = Path(raw).expanduser()
    manifest_file = folder / MANIFEST_FILENAME
    if not manifest_file.is_file():
        return None
    try:
        data = json.loads(manifest_file.read_text(encoding="utf-8"))
    except (OSError, json.JSONDecodeError):
        return None
    slug = str(data.get("slug", "")).strip()
    files = data.get("files")
    if not SLUG_RE.match(slug) or not isinstance(files, dict) or not files:
        return None
    try:
        tree = compute_sha256_tree(files)
    except (KeyError, TypeError, ValueError):
        return None
    return slug, tree
