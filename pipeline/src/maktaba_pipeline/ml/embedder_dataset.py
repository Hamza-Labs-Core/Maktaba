"""Search-embedder synthetic query generator & hard-negative dataset exporter (Story 61.06).

Builds fine-tuning triplets ``(query, positive, negatives)`` plus held-out retrieval
eval files (``eval/queries.jsonl``, ``eval/corpus.jsonl``, ``eval/qrels.tsv``) from
Maktaba lecture passages while strictly enforcing ``train_videos ∩ eval_videos == ∅``.

Pluggable LLM query providers:

- ``ollama`` (default, local HTTP API, zero ToS risk, e.g. ``qwen2.5:7b``)
- ``gemini`` (paid Google Gemini API via ``GEMINI_API_KEY`` env var + explicit
  ``accept_provider_terms=True``; keys are never logged or written to disk)
- ``openai-compat`` (any OpenAI-compatible ``/v1/chat/completions`` endpoint via
  ``MAKTABA_LLM_API_KEY`` env var)
"""

from __future__ import annotations

import hashlib
import importlib
import importlib.util
import json
import math
import os
import urllib.request
from collections import Counter
from collections.abc import Callable, Mapping, Sequence
from dataclasses import dataclass, field
from datetime import UTC, datetime
from pathlib import Path
from typing import Any, Protocol

import numpy as np

from ..text.arabic import fold as arabic_fold
from .asr_dataset import LeakageError

__all__ = [
    "DEFAULT_GEMINI_MODEL",
    "DEFAULT_OLLAMA_MODEL",
    "DEFAULT_PROMPT_TEMPLATE",
    "EmbedderExportConfig",
    "EmbedderExportManifest",
    "GeminiQueryProvider",
    "OllamaQueryProvider",
    "OpenAICompatQueryProvider",
    "Passage",
    "QueryProvider",
    "Triplet",
    "build_provider",
    "export_embedder_dataset",
    "mine_hard_negatives",
    "parse_queries_from_text",
]

DEFAULT_OLLAMA_MODEL = "qwen2.5:7b"
DEFAULT_GEMINI_MODEL = "gemini-2.5-flash"

DEFAULT_PROMPT_TEMPLATE = (
    "You are helping build a search benchmark for an Islamic lecture archive.\n"
    "Given the following Arabic lecture excerpt, write {n_queries} concise, realistic "
    "Arabic search queries that a listener would type to find this exact passage.\n"
    "Return ONLY a JSON array of strings (no markdown fences, no commentary).\n\n"
    "Passage:\n{passage}\n"
)


@dataclass(frozen=True, slots=True)
class Passage:
    """One lecture passage (single segment or sliding window of contiguous segments)."""

    id: str
    video_id: str
    library_id: str
    text: str
    speaker_id: str | None = None
    series_id: str | None = None
    language: str = "ar"
    split: str = "train"  # "train" | "eval"


@dataclass(frozen=True, slots=True)
class Triplet:
    """One training triplet (query, positive passage, list of hard negative passages)."""

    query: str
    positive: str
    negatives: tuple[str, ...]
    passage_id: str
    video_id: str
    library_id: str
    speaker_id: str | None = None


@dataclass(frozen=True, slots=True)
class EmbedderExportConfig:
    provider: str = "ollama"
    model: str = DEFAULT_OLLAMA_MODEL
    queries_per_passage: int = 2
    hard_negatives: int = 4
    max_neg_sim: float = 0.88
    max_passages: int | None = None
    min_words: int = 12
    max_words: int = 250
    output_format: str = "auto"  # "auto" | "parquet" | "jsonl"
    accept_provider_terms: bool = False
    base_url: str | None = None
    timeout_sec: float = 60.0

    def validate(self) -> None:
        if self.provider not in ("ollama", "gemini", "openai-compat"):
            raise ValueError(f"unsupported provider: {self.provider!r}")
        if self.queries_per_passage < 1:
            raise ValueError("queries_per_passage must be >= 1")
        if self.hard_negatives < 0:
            raise ValueError("hard_negatives must be >= 0")
        if not (0.0 < self.max_neg_sim <= 1.0):
            raise ValueError("max_neg_sim must be in (0, 1]")
        if self.output_format not in ("auto", "parquet", "jsonl"):
            raise ValueError(f"invalid output_format: {self.output_format!r}")


@dataclass(frozen=True, slots=True)
class EmbedderExportManifest:
    out_dir: Path
    provider: str
    model: str
    format: str
    train_triplets: int
    eval_queries: int
    eval_corpus: int
    leakage_check_passed: bool
    files: Mapping[str, Mapping[str, Any]] = field(default_factory=dict)

    def as_dict(self) -> dict[str, Any]:
        return {
            "schema_version": 1,
            "kind": "embedder",
            "created_at": datetime.now(UTC).isoformat(),
            "provider": self.provider,
            "model": self.model,
            "format": self.format,
            "counts": {
                "train_triplets": self.train_triplets,
                "eval_queries": self.eval_queries,
                "eval_corpus": self.eval_corpus,
            },
            "leakage_check_passed": self.leakage_check_passed,
            "files": {k: dict(v) for k, v in self.files.items()},
        }


class QueryProvider(Protocol):
    """Generates search queries for a passage."""

    name: str
    model: str

    def generate_queries(self, passage: Passage, n_queries: int) -> list[str]: ...


def parse_queries_from_text(raw: str, max_queries: int) -> list[str]:
    """Parse a JSON list of strings (or newline-separated fallback) from an LLM reply."""
    text = raw.strip()
    if text.startswith("```"):
        lines = [ln for ln in text.splitlines() if not ln.strip().startswith("```")]
        text = "\n".join(lines).strip()
    try:
        parsed = json.loads(text)
        if isinstance(parsed, list):
            cleaned = [str(item).strip() for item in parsed if str(item).strip()]
            return cleaned[:max_queries]
    except json.JSONDecodeError:
        pass
    # Fallback: clean bullet/numbered lines
    out: list[str] = []
    for line in text.splitlines():
        s = line.strip().lstrip("-*•0123456789.) ").strip().strip('"').strip("'")
        if s:
            out.append(s)
        if len(out) >= max_queries:
            break
    return out


HttpPost = Callable[[str, Mapping[str, str], Mapping[str, Any], float], Mapping[str, Any]]


def _default_http_post(
    url: str,
    headers: Mapping[str, str],
    payload: Mapping[str, Any],
    timeout_sec: float,
) -> Mapping[str, Any]:
    body = json.dumps(payload).encode("utf-8")
    req = urllib.request.Request(
        url,
        data=body,
        headers={"Content-Type": "application/json", **dict(headers)},
        method="POST",
    )
    with urllib.request.urlopen(req, timeout=timeout_sec) as resp:  # noqa: S310
        return dict(json.loads(resp.read().decode("utf-8")))


class OllamaQueryProvider:
    """Local Ollama HTTP query generator (zero ToS risk)."""

    name = "ollama"

    def __init__(
        self,
        model: str = DEFAULT_OLLAMA_MODEL,
        *,
        base_url: str | None = None,
        timeout_sec: float = 60.0,
        http_post: HttpPost | None = None,
    ) -> None:
        self.model = model
        self.base_url = (base_url or os.getenv("OLLAMA_HOST") or "http://127.0.0.1:11434").rstrip(
            "/"
        )
        self.timeout_sec = timeout_sec
        self._post = http_post or _default_http_post

    def generate_queries(self, passage: Passage, n_queries: int) -> list[str]:
        prompt = DEFAULT_PROMPT_TEMPLATE.format(n_queries=n_queries, passage=passage.text)
        data = self._post(
            f"{self.base_url}/api/generate",
            {},
            {"model": self.model, "prompt": prompt, "stream": False},
            self.timeout_sec,
        )
        return parse_queries_from_text(str(data.get("response", "")), n_queries)


class GeminiQueryProvider:
    """Paid Google Gemini API query generator.

    Reads ``GEMINI_API_KEY`` from environment only and requires explicit
    ``accept_provider_terms=True`` acknowledging Google's Gemini API Additional Terms.
    Never logs, stores, or embeds the API key in URLs or error messages.
    """

    name = "gemini"

    def __init__(
        self,
        model: str = DEFAULT_GEMINI_MODEL,
        *,
        accept_provider_terms: bool = False,
        base_url: str | None = None,
        timeout_sec: float = 60.0,
        http_post: HttpPost | None = None,
    ) -> None:
        if not accept_provider_terms:
            raise ValueError(
                "Gemini provider requires --accept-provider-terms acknowledging Google's "
                "Gemini API Additional Terms (use paid tier; do not use to train competing "
                "general-purpose models). Or use --provider ollama for local Apache-2.0 models."
            )
        api_key = os.getenv("GEMINI_API_KEY", "").strip()
        if not api_key:
            raise ValueError(
                "GEMINI_API_KEY environment variable is required for --provider gemini"
            )
        self.model = model
        self._api_key = api_key
        self.base_url = (base_url or "https://generativelanguage.googleapis.com/v1beta").rstrip("/")
        self.timeout_sec = timeout_sec
        self._post = http_post or _default_http_post

    def generate_queries(self, passage: Passage, n_queries: int) -> list[str]:
        prompt = DEFAULT_PROMPT_TEMPLATE.format(n_queries=n_queries, passage=passage.text)
        url = f"{self.base_url}/models/{self.model}:generateContent"
        # Pass key in header, never in query string, so URLs never carry secrets.
        data = self._post(
            url,
            {"x-goog-api-key": self._api_key},
            {"contents": [{"parts": [{"text": prompt}]}]},
            self.timeout_sec,
        )
        candidates = data.get("candidates") or []
        text = ""
        if candidates:
            parts = candidates[0].get("content", {}).get("parts") or []
            text = "\n".join(str(p.get("text", "")) for p in parts)
        return parse_queries_from_text(text, n_queries)


class OpenAICompatQueryProvider:
    """Any OpenAI-compatible ``/v1/chat/completions`` endpoint."""

    name = "openai-compat"

    def __init__(
        self,
        model: str,
        *,
        base_url: str | None = None,
        timeout_sec: float = 60.0,
        http_post: HttpPost | None = None,
    ) -> None:
        self.model = model
        self._api_key = os.getenv("MAKTABA_LLM_API_KEY", "").strip()
        self.base_url = (
            base_url or os.getenv("MAKTABA_LLM_BASE_URL") or "http://127.0.0.1:8000/v1"
        ).rstrip("/")
        self.timeout_sec = timeout_sec
        self._post = http_post or _default_http_post

    def generate_queries(self, passage: Passage, n_queries: int) -> list[str]:
        prompt = DEFAULT_PROMPT_TEMPLATE.format(n_queries=n_queries, passage=passage.text)
        headers: dict[str, str] = {}
        if self._api_key:
            headers["Authorization"] = f"Bearer {self._api_key}"
        data = self._post(
            f"{self.base_url}/chat/completions",
            headers,
            {
                "model": self.model,
                "messages": [{"role": "user", "content": prompt}],
                "temperature": 0.3,
            },
            self.timeout_sec,
        )
        choices = data.get("choices") or []
        text = str(choices[0]["message"]["content"]) if choices else ""
        return parse_queries_from_text(text, n_queries)


def build_provider(
    config: EmbedderExportConfig, *, http_post: HttpPost | None = None
) -> QueryProvider:
    """Instantiate the configured synthetic query provider."""
    config.validate()
    if config.provider == "ollama":
        return OllamaQueryProvider(
            model=config.model,
            base_url=config.base_url,
            timeout_sec=config.timeout_sec,
            http_post=http_post,
        )
    if config.provider == "gemini":
        return GeminiQueryProvider(
            model=config.model,
            accept_provider_terms=config.accept_provider_terms,
            base_url=config.base_url,
            timeout_sec=config.timeout_sec,
            http_post=http_post,
        )
    return OpenAICompatQueryProvider(
        model=config.model,
        base_url=config.base_url,
        timeout_sec=config.timeout_sec,
        http_post=http_post,
    )


def _folded_tokens(text: str) -> list[str]:
    return [tok for tok in arabic_fold(text).split() if len(tok) > 1]


def mine_hard_negatives(
    query: str,
    positive: Passage,
    pool: Sequence[Passage],
    *,
    k: int = 4,
    query_vec: Sequence[float] | None = None,
    pool_vectors: Mapping[str, Sequence[float]] | None = None,
    max_neg_sim: float = 0.88,
) -> list[Passage]:
    """Select up to ``k`` hard negatives strictly from *other* videos.

    Combines Arabic-folded BM25-like IDF-weighted token overlap with optional dense
    cosine similarity (when ``query_vec`` and ``pool_vectors`` are provided), dropping
    any candidate whose dense similarity exceeds ``max_neg_sim`` (false-negative guard)
    or whose folded text duplicates the positive.
    """
    if k <= 0 or not pool:
        return []

    eligible = [
        p
        for p in pool
        if p.id != positive.id
        and p.video_id != positive.video_id
        and (not positive.series_id or p.series_id != positive.series_id)
    ]
    if not eligible:
        return []

    pos_folded = arabic_fold(positive.text)
    q_tokens = set(_folded_tokens(query))

    # Build document frequencies over eligible pool for BM25-style weighting.
    df: Counter[str] = Counter()
    doc_tokens: dict[str, list[str]] = {}
    for p in eligible:
        toks = _folded_tokens(p.text)
        doc_tokens[p.id] = toks
        for t in set(toks):
            df[t] += 1
    n_docs = len(eligible)
    avg_len = sum(len(t) for t in doc_tokens.values()) / max(1, n_docs)

    q_arr: np.ndarray | None = None
    if query_vec is not None and pool_vectors:
        arr = np.asarray(query_vec, dtype=np.float32)
        norm = float(np.linalg.norm(arr))
        q_arr = arr / norm if norm > 0 else None

    scored: list[tuple[float, str, Passage]] = []
    for p in eligible:
        if arabic_fold(p.text) == pos_folded:
            continue

        # Dense similarity gate + score
        dense_score = 0.0
        if q_arr is not None and pool_vectors is not None and p.id in pool_vectors:
            p_arr = np.asarray(pool_vectors[p.id], dtype=np.float32)
            p_norm = float(np.linalg.norm(p_arr))
            if p_norm > 0:
                sim = float(np.dot(q_arr, p_arr / p_norm))
                if sim > max_neg_sim:
                    continue
                dense_score = sim

        # BM25 lexical overlap score on Arabic-folded tokens
        toks = doc_tokens[p.id]
        tf = Counter(toks)
        bm25 = 0.0
        k1, b = 1.5, 0.75
        dl = len(toks)
        for t in q_tokens:
            if t not in tf:
                continue
            idf = math.log(1.0 + (n_docs - df[t] + 0.5) / (df[t] + 0.5))
            bm25 += (
                idf * (tf[t] * (k1 + 1.0)) / (tf[t] + k1 * (1.0 - b + b * dl / max(1.0, avg_len)))
            )

        combined = dense_score * 2.0 + bm25
        scored.append((combined, p.id, p))

    scored.sort(key=lambda x: (-x[0], x[1]))
    # Prefer distinct videos among negatives when possible.
    picked: list[Passage] = []
    seen_vids: set[str] = set()
    for _, _, cand in scored:
        if len(picked) >= k:
            break
        if cand.video_id not in seen_vids:
            picked.append(cand)
            seen_vids.add(cand.video_id)
    if len(picked) < k:
        picked_ids = {p.id for p in picked}
        for _, _, cand in scored:
            if len(picked) >= k:
                break
            if cand.id not in picked_ids:
                picked.append(cand)
                picked_ids.add(cand.id)
    return picked


def _sha256_file(path: Path) -> str:
    h = hashlib.sha256()
    with path.open("rb") as f:
        for chunk in iter(lambda: f.read(1 << 20), b""):
            h.update(chunk)
    return h.hexdigest()


def _load_checkpoint(path: Path) -> dict[str, list[str]]:
    if not path.exists():
        return {}
    out: dict[str, list[str]] = {}
    for line in path.read_text(encoding="utf-8").splitlines():
        line = line.strip()
        if not line:
            continue
        row = json.loads(line)
        pid = str(row["passage_id"])
        out[pid] = [str(q) for q in row.get("queries", []) if str(q).strip()]
    return out


def _append_checkpoint(path: Path, passage_id: str, queries: Sequence[str]) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    with path.open("a", encoding="utf-8") as f:
        f.write(
            json.dumps({"passage_id": passage_id, "queries": list(queries)}, ensure_ascii=False)
            + "\n"
        )


def _resolve_format(requested: str) -> str:
    has_pa = importlib.util.find_spec("pyarrow") is not None
    if requested == "parquet":
        if not has_pa:
            raise RuntimeError("output_format='parquet' requires pyarrow")
        return "parquet"
    if requested == "jsonl":
        return "jsonl"
    return "parquet" if has_pa else "jsonl"


def export_embedder_dataset(
    *,
    train_passages: Sequence[Passage],
    eval_passages: Sequence[Passage],
    out_dir: Path,
    provider: QueryProvider,
    config: EmbedderExportConfig | None = None,
    excluded_videos: set[str] | None = None,
    passage_vectors: Mapping[str, Sequence[float]] | None = None,
    query_encoder: Callable[[str], Sequence[float]] | None = None,
) -> EmbedderExportManifest:
    """Generate synthetic queries, mine hard negatives, and write train + eval embedder datasets.

    Resumable: completed ``passage_id -> queries`` pairs are appended to
    ``out_dir / ".checkpoint.jsonl"`` so interrupted runs resume without regenerating
    already-completed passages.
    """
    cfg = config or EmbedderExportConfig(provider=provider.name, model=provider.model)
    cfg.validate()
    fmt = _resolve_format(cfg.output_format)

    eval_vids = {p.video_id for p in eval_passages} | set(excluded_videos or ())
    clean_train = [
        p
        for p in train_passages
        if p.video_id not in eval_vids and cfg.min_words <= len(p.text.split()) <= cfg.max_words
    ]
    if cfg.max_passages is not None:
        clean_train = clean_train[: cfg.max_passages]

    # Fail-closed leakage guard before emitting anything.
    leaked = sorted({p.video_id for p in clean_train} & eval_vids)
    if leaked:
        raise LeakageError(f"embedder train/eval video leakage detected: {leaked[:5]}")

    out_dir.mkdir(parents=True, exist_ok=True)
    ckpt_path = out_dir / ".checkpoint.jsonl"
    cached = _load_checkpoint(ckpt_path)

    def _queries_for(p: Passage) -> list[str]:
        if p.id in cached:
            return cached[p.id]
        qs = provider.generate_queries(p, cfg.queries_per_passage)
        cached[p.id] = qs
        _append_checkpoint(ckpt_path, p.id, qs)
        return qs

    triplets: list[dict[str, Any]] = []
    for pos in clean_train:
        qs = _queries_for(pos)
        for q in qs:
            q_vec = query_encoder(q) if query_encoder is not None else None
            negs = mine_hard_negatives(
                q,
                pos,
                clean_train,
                k=cfg.hard_negatives,
                query_vec=q_vec,
                pool_vectors=passage_vectors,
                max_neg_sim=cfg.max_neg_sim,
            )
            triplets.append(
                {
                    "query": q,
                    "positive": pos.text,
                    "negatives": [n.text for n in negs],
                    "passage_id": pos.id,
                    "video_id": pos.video_id,
                    "library_id": pos.library_id,
                    "speaker_id": pos.speaker_id,
                }
            )

    emitted: dict[str, dict[str, Any]] = {}
    if fmt == "parquet":
        pa = importlib.import_module("pyarrow")
        pq = importlib.import_module("pyarrow.parquet")
        train_path = out_dir / "train_triplets.parquet"
        pq.write_table(pa.Table.from_pylist(triplets), train_path)
    else:
        train_path = out_dir / "train_triplets.jsonl"
        body = "\n".join(json.dumps(t, ensure_ascii=False) for t in triplets)
        train_path.write_text((body + "\n") if body else "", encoding="utf-8")
    emitted[train_path.name] = {
        "sha256": _sha256_file(train_path),
        "size_bytes": train_path.stat().st_size,
    }

    # Eval benchmark directory: queries.jsonl, corpus.jsonl, qrels.tsv
    eval_dir = out_dir / "eval"
    eval_dir.mkdir(parents=True, exist_ok=True)
    eval_queries_rows: list[dict[str, Any]] = []
    qrels_lines: list[str] = ["query_id\tcorpus_id\tscore"]
    q_idx = 0
    for ep in eval_passages:
        qs = _queries_for(ep)
        for q in qs:
            q_idx += 1
            qid = f"q-{q_idx:06d}"
            eval_queries_rows.append(
                {
                    "id": qid,
                    "text": q,
                    "library_id": ep.library_id,
                    "speaker_id": ep.speaker_id,
                    "video_id": ep.video_id,
                }
            )
            qrels_lines.append(f"{qid}\t{ep.id}\t1")

    corpus_rows = [
        {
            "id": ep.id,
            "text": ep.text,
            "video_id": ep.video_id,
            "library_id": ep.library_id,
            "speaker_id": ep.speaker_id,
        }
        for ep in eval_passages
    ]

    queries_path = eval_dir / "queries.jsonl"
    corpus_path = eval_dir / "corpus.jsonl"
    qrels_path = eval_dir / "qrels.tsv"
    queries_path.write_text(
        "\n".join(json.dumps(r, ensure_ascii=False) for r in eval_queries_rows)
        + ("\n" if eval_queries_rows else ""),
        encoding="utf-8",
    )
    corpus_path.write_text(
        "\n".join(json.dumps(r, ensure_ascii=False) for r in corpus_rows)
        + ("\n" if corpus_rows else ""),
        encoding="utf-8",
    )
    qrels_path.write_text("\n".join(qrels_lines) + "\n", encoding="utf-8")

    for p in (queries_path, corpus_path, qrels_path):
        rel = p.relative_to(out_dir).as_posix()
        emitted[rel] = {"sha256": _sha256_file(p), "size_bytes": p.stat().st_size}

    manifest = EmbedderExportManifest(
        out_dir=out_dir,
        provider=provider.name,
        model=provider.model,
        format=fmt,
        train_triplets=len(triplets),
        eval_queries=len(eval_queries_rows),
        eval_corpus=len(corpus_rows),
        leakage_check_passed=True,
        files=dict(sorted(emitted.items())),
    )
    (out_dir / "manifest.json").write_text(
        json.dumps(manifest.as_dict(), ensure_ascii=False, indent=2) + "\n",
        encoding="utf-8",
    )
    return manifest
