"""Search-embedder synthetic query generator & hard-negative dataset exporter (Story 61.06).

Builds fine-tuning triplets ``(query, positive, negatives)`` plus held-out retrieval
eval files (``eval/queries.jsonl``, ``eval/corpus.jsonl``, ``eval/qrels.tsv``) from
Maktaba lecture passages while strictly enforcing fail-closed leakage checks across
videos, speakers/holdout units, and series.

This module does not import ``numpy`` at module level so CLI startup works in wheel-only
environments without optional ML extras.
"""

from __future__ import annotations

import hashlib
import importlib
import importlib.util
import json
import math
import os
import urllib.request
from collections import Counter, defaultdict
from collections.abc import Callable, Mapping, Sequence
from dataclasses import dataclass, field
from datetime import UTC, datetime
from pathlib import Path
from typing import Any, Protocol

from ..text.arabic import fold as arabic_fold
from .asr_dataset import LeakageError, compute_holdout_digest
from .eval_sample import holdout_unit_for

__all__ = [
    "DEFAULT_GEMINI_MODEL",
    "DEFAULT_OLLAMA_MODEL",
    "DEFAULT_PROMPT_TEMPLATE",
    "EmbedderExportConfig",
    "EmbedderExportManifest",
    "GeminiQueryProvider",
    "HardNegativeIndex",
    "OllamaQueryProvider",
    "OpenAICompatQueryProvider",
    "Passage",
    "QueryProvider",
    "Triplet",
    "assert_no_embedder_leakage",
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
    voiceprint_speaker_id: str | None = None
    channel_id: str | None = None
    series_id: str | None = None
    language: str = "ar"
    split: str = "train"  # "train" | "eval"

    @property
    def holdout_unit(self) -> str:
        return holdout_unit_for(
            library_id=self.library_id,
            voiceprint_speaker_id=self.voiceprint_speaker_id,
            channel_id=self.channel_id,
        )

    def speaker_keys(self) -> set[str]:
        keys: set[str] = set()
        if self.speaker_id:
            keys.add(self.speaker_id)
        if self.voiceprint_speaker_id:
            keys.add(self.voiceprint_speaker_id)
        return keys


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
    exclude_eval_speakers: bool = True
    allow_no_holdout: bool = False
    output_format: str = "auto"  # "auto" | "parquet" | "jsonl"
    accept_provider_terms: bool = False
    base_url: str | None = None
    timeout_sec: float = 60.0
    eval_set_ids: tuple[str, ...] = ()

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
    eval_set_ids_excluded: tuple[str, ...]
    holdout_count: int
    holdout_sha256: str
    no_holdout: bool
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
            "eval_set_ids_excluded": list(self.eval_set_ids_excluded),
            "holdout_count": self.holdout_count,
            "holdout_sha256": self.holdout_sha256,
            "no_holdout": self.no_holdout,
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
        from .. import offline

        if offline.offline():
            raise offline.Offline(
                "Gemini provider refused: MAKTABA_OFFLINE is on (no outbound call); "
                "use --provider ollama"
            )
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


def _normalize_vec(vec: Sequence[float]) -> tuple[float, ...] | None:
    vals = [float(x) for x in vec]
    norm = math.sqrt(sum(x * x for x in vals))
    if norm <= 0.0:
        return None
    inv = 1.0 / norm
    return tuple(x * inv for x in vals)


def _dot(a: tuple[float, ...], b: tuple[float, ...]) -> float:
    return sum(x * y for x, y in zip(a, b, strict=True))


class HardNegativeIndex:
    """Precomputed inverted index + IDF statistics for sub-quadratic hard-negative mining.

    Folds and tokenizes the candidate pool exactly once, builds an inverted index from
    folded tokens to passage indices, and scores only candidates sharing at least one
    query term (falling back deterministically to the first ``k`` eligible non-overlapping
    passages only when lexical postings yield fewer than ``k`` candidates).
    """

    def __init__(
        self,
        pool: Sequence[Passage],
        *,
        pool_vectors: Mapping[str, Sequence[float]] | None = None,
    ) -> None:
        self._pool: tuple[Passage, ...] = tuple(pool)
        self._folded_text: list[str] = []
        self._tfs: list[dict[str, int]] = []
        self._doc_lens: list[int] = []
        self._postings: dict[str, list[int]] = defaultdict(list)
        self._df: Counter[str] = Counter()
        self._norm_vecs: dict[int, tuple[float, ...]] = {}

        total_len = 0
        for idx, p in enumerate(self._pool):
            folded = arabic_fold(p.text)
            toks = [tok for tok in folded.split() if len(tok) > 1]
            tf = dict(Counter(toks))
            self._folded_text.append(folded)
            self._tfs.append(tf)
            self._doc_lens.append(len(toks))
            total_len += len(toks)
            for term in tf:
                self._postings[term].append(idx)
                self._df[term] += 1
            if pool_vectors and p.id in pool_vectors:
                nv = _normalize_vec(pool_vectors[p.id])
                if nv is not None:
                    self._norm_vecs[idx] = nv

        self._n_docs = len(self._pool)
        self._avg_len = total_len / max(1, self._n_docs)
        self._idfs: dict[str, float] = {
            term: math.log(1.0 + (self._n_docs - freq + 0.5) / (freq + 0.5))
            for term, freq in self._df.items()
        }
        # Stable fallback ordering by passage id for queries with zero term overlap
        self._id_order: list[int] = sorted(range(self._n_docs), key=lambda i: self._pool[i].id)

    def _is_eligible(self, idx: int, positive: Passage, pos_folded: str) -> bool:
        p = self._pool[idx]
        if p.id == positive.id or p.video_id == positive.video_id:
            return False
        if positive.series_id and p.series_id == positive.series_id:
            return False
        return self._folded_text[idx] != pos_folded

    def mine(
        self,
        query: str,
        positive: Passage,
        *,
        k: int = 4,
        query_vec: Sequence[float] | None = None,
        max_neg_sim: float = 0.88,
    ) -> list[Passage]:
        if k <= 0 or self._n_docs == 0:
            return []

        pos_folded = arabic_fold(positive.text)
        q_tokens = set(_folded_tokens(query))
        q_norm_vec = _normalize_vec(query_vec) if query_vec is not None else None

        # Gather only candidates sharing at least one folded query term via inverted index.
        candidate_indices: set[int] = set()
        for t in q_tokens:
            postings = self._postings.get(t)
            if postings:
                candidate_indices.update(postings)

        k1, b = 1.5, 0.75
        avg_len = max(1.0, self._avg_len)
        scored: list[tuple[float, str, Passage]] = []
        rejected_dense: set[int] = set()

        for idx in candidate_indices:
            if not self._is_eligible(idx, positive, pos_folded):
                continue
            p = self._pool[idx]

            dense_score = 0.0
            if q_norm_vec is not None and idx in self._norm_vecs:
                sim = _dot(q_norm_vec, self._norm_vecs[idx])
                if sim > max_neg_sim:
                    rejected_dense.add(idx)
                    continue
                dense_score = sim

            tf = self._tfs[idx]
            dl = self._doc_lens[idx]
            denom_base = k1 * (1.0 - b + b * dl / avg_len)
            bm25 = 0.0
            for t in q_tokens:
                freq = tf.get(t, 0)
                if freq:
                    bm25 += self._idfs[t] * (freq * (k1 + 1.0)) / (freq + denom_base)

            scored.append((dense_score * 2.0 + bm25, p.id, p))

        scored.sort(key=lambda x: (-x[0], x[1]))

        picked: list[Passage] = []
        seen_vids: set[str] = set()
        picked_ids: set[str] = set()

        for _, _, cand in scored:
            if len(picked) >= k:
                break
            if cand.video_id not in seen_vids:
                picked.append(cand)
                seen_vids.add(cand.video_id)
                picked_ids.add(cand.id)

        if len(picked) < k:
            for _, _, cand in scored:
                if len(picked) >= k:
                    break
                if cand.id not in picked_ids:
                    picked.append(cand)
                    picked_ids.add(cand.id)

        # If lexical overlap yielded fewer than k candidates (e.g. short synthetic query),
        # deterministically scan only until k eligible candidates are filled (O(k), not O(N)).
        if len(picked) < k:
            for idx in self._id_order:
                if len(picked) >= k:
                    break
                if idx in candidate_indices or idx in rejected_dense:
                    continue
                if not self._is_eligible(idx, positive, pos_folded):
                    continue
                cand = self._pool[idx]
                if cand.id in picked_ids:
                    continue
                if (
                    q_norm_vec is not None
                    and idx in self._norm_vecs
                    and _dot(q_norm_vec, self._norm_vecs[idx]) > max_neg_sim
                ):
                    continue
                picked.append(cand)
                picked_ids.add(cand.id)

        return picked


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
    """Select up to ``k`` hard negatives strictly from *other* videos and series."""
    index = HardNegativeIndex(pool, pool_vectors=pool_vectors)
    return index.mine(
        query,
        positive,
        k=k,
        query_vec=query_vec,
        max_neg_sim=max_neg_sim,
    )


def assert_no_embedder_leakage(
    train_passages: Sequence[Passage],
    eval_passages: Sequence[Passage],
    *,
    excluded_videos: set[str] | None = None,
    excluded_speakers: set[str] | None = None,
    excluded_holdout_units: set[str] | None = None,
    excluded_series: set[str] | None = None,
    exclude_eval_speakers: bool = True,
) -> None:
    """Fail-closed leakage check across videos, speakers/holdout units, and series."""
    eval_vids = {p.video_id for p in eval_passages} | set(excluded_videos or ())
    leaked_vids = sorted({p.video_id for p in train_passages} & eval_vids)
    if leaked_vids:
        raise LeakageError(f"embedder train/eval video leakage detected: {leaked_vids[:5]}")

    eval_series = {p.series_id for p in eval_passages if p.series_id} | set(excluded_series or ())
    if eval_series:
        leaked_series = sorted({p.series_id for p in train_passages if p.series_id} & eval_series)
        if leaked_series:
            raise LeakageError(f"embedder train/eval series leakage detected: {leaked_series[:5]}")

    if exclude_eval_speakers:
        eval_spks: set[str] = set(excluded_speakers or ())
        for p in eval_passages:
            eval_spks.update(p.speaker_keys())
        train_spks: set[str] = set()
        for p in train_passages:
            train_spks.update(p.speaker_keys())
        leaked_spks = sorted(train_spks & eval_spks)
        if leaked_spks:
            raise LeakageError(f"embedder train/eval speaker leakage detected: {leaked_spks[:5]}")

        excl_units = set(excluded_holdout_units or ())
        if excl_units:
            leaked_units = sorted({p.holdout_unit for p in train_passages} & excl_units)
            if leaked_units:
                raise LeakageError(
                    f"embedder train/eval holdout-unit leakage detected: {leaked_units[:5]}"
                )


def _sha256_file(path: Path) -> str:
    h = hashlib.sha256()
    with path.open("rb") as f:
        for chunk in iter(lambda: f.read(1 << 20), b""):
            h.update(chunk)
    return h.hexdigest()


CheckpointKey = tuple[str, str, int, str]


def _load_checkpoint(path: Path) -> dict[CheckpointKey, list[str]]:
    if not path.exists():
        return {}
    out: dict[CheckpointKey, list[str]] = {}
    for line in path.read_text(encoding="utf-8").splitlines():
        line = line.strip()
        if not line:
            continue
        row = json.loads(line)
        queries = [str(q).strip() for q in row.get("queries", []) if str(q).strip()]
        if not queries:
            # Never load empty (parse-failure) entries so interrupted runs retry them.
            continue
        provider_name = str(row.get("provider", ""))
        model_name = str(row.get("model", ""))
        qpp = int(row.get("queries_per_passage", 0))
        pid = str(row["passage_id"])
        if provider_name and model_name and qpp > 0:
            out[(provider_name, model_name, qpp, pid)] = queries
    return out


def _append_checkpoint(
    path: Path,
    *,
    provider: str,
    model: str,
    queries_per_passage: int,
    passage_id: str,
    queries: Sequence[str],
) -> None:
    cleaned = [str(q).strip() for q in queries if str(q).strip()]
    if not cleaned:
        return
    path.parent.mkdir(parents=True, exist_ok=True)
    with path.open("a", encoding="utf-8") as f:
        f.write(
            json.dumps(
                {
                    "provider": provider,
                    "model": model,
                    "queries_per_passage": queries_per_passage,
                    "passage_id": passage_id,
                    "queries": cleaned,
                },
                ensure_ascii=False,
            )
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


def _embedder_parquet_schema(pa: Any) -> Any:
    return pa.schema(
        [
            pa.field("query", pa.string(), nullable=False),
            pa.field("positive", pa.string(), nullable=False),
            pa.field("negatives", pa.list_(pa.string()), nullable=False),
            pa.field("passage_id", pa.string(), nullable=False),
            pa.field("video_id", pa.string(), nullable=False),
            pa.field("library_id", pa.string(), nullable=False),
            pa.field("speaker_id", pa.string(), nullable=True),
        ]
    )


def export_embedder_dataset(
    *,
    train_passages: Sequence[Passage],
    eval_passages: Sequence[Passage],
    out_dir: Path,
    provider: QueryProvider,
    config: EmbedderExportConfig | None = None,
    excluded_videos: set[str] | None = None,
    excluded_speakers: set[str] | None = None,
    excluded_holdout_units: set[str] | None = None,
    excluded_series: set[str] | None = None,
    passage_vectors: Mapping[str, Sequence[float]] | None = None,
    query_encoder: Callable[[str], Sequence[float]] | None = None,
) -> EmbedderExportManifest:
    """Generate synthetic queries, mine hard negatives, and write train + eval embedder datasets.

    Resumable: non-empty query generations are checkpointed in
    ``out_dir / ".checkpoint.jsonl"`` keyed by
    ``(provider, model, queries_per_passage, passage_id)``. Empty parse-failure results are
    never persisted so retries regenerate them.
    """
    cfg = config or EmbedderExportConfig(provider=provider.name, model=provider.model)
    cfg.validate()
    fmt = _resolve_format(cfg.output_format)

    eval_vids = {p.video_id for p in eval_passages} | set(excluded_videos or ())
    eval_spks: set[str] = set(excluded_speakers or ())
    for ep in eval_passages:
        eval_spks.update(ep.speaker_keys())
    eval_units = set(excluded_holdout_units or ())
    eval_series = {p.series_id for p in eval_passages if p.series_id} | set(excluded_series or ())

    holdout_count, holdout_sha256 = compute_holdout_digest(
        video_ids=eval_vids,
        speaker_ids=eval_spks if cfg.exclude_eval_speakers else (),
        holdout_units=eval_units if cfg.exclude_eval_speakers else (),
        series_ids=eval_series,
    )
    no_holdout = holdout_count == 0
    if no_holdout and not cfg.allow_no_holdout:
        raise LeakageError(
            "no holdout source provided: supply --eval-jsonl or --exclude-manifest, "
            "or pass --no-holdout explicitly"
        )

    clean_train: list[Passage] = []
    for p in train_passages:
        if p.video_id in eval_vids:
            continue
        if eval_series and p.series_id and p.series_id in eval_series:
            continue
        if cfg.exclude_eval_speakers:
            if p.speaker_keys() & eval_spks:
                continue
            if eval_units and p.holdout_unit in eval_units:
                continue
        if not (cfg.min_words <= len(p.text.split()) <= cfg.max_words):
            continue
        clean_train.append(p)
    if cfg.max_passages is not None:
        clean_train = clean_train[: cfg.max_passages]

    # Fail-closed leakage guard before emitting anything.
    assert_no_embedder_leakage(
        clean_train,
        eval_passages,
        excluded_videos=excluded_videos,
        excluded_speakers=excluded_speakers,
        excluded_holdout_units=excluded_holdout_units,
        excluded_series=excluded_series,
        exclude_eval_speakers=cfg.exclude_eval_speakers,
    )

    out_dir.mkdir(parents=True, exist_ok=True)
    ckpt_path = out_dir / ".checkpoint.jsonl"
    cached = _load_checkpoint(ckpt_path)

    def _queries_for(p: Passage) -> list[str]:
        key: CheckpointKey = (provider.name, provider.model, cfg.queries_per_passage, p.id)
        if key in cached:
            return cached[key]
        qs = [q.strip() for q in provider.generate_queries(p, cfg.queries_per_passage) if q.strip()]
        if qs:
            cached[key] = qs
            _append_checkpoint(
                ckpt_path,
                provider=provider.name,
                model=provider.model,
                queries_per_passage=cfg.queries_per_passage,
                passage_id=p.id,
                queries=qs,
            )
        return qs

    # Precompute folded tokens, DF, and inverted index ONCE for the entire pool.
    neg_index = HardNegativeIndex(clean_train, pool_vectors=passage_vectors)

    triplets: list[dict[str, Any]] = []
    for pos in clean_train:
        qs = _queries_for(pos)
        for q in qs:
            q_vec = query_encoder(q) if query_encoder is not None else None
            negs = neg_index.mine(
                q,
                pos,
                k=cfg.hard_negatives,
                query_vec=q_vec,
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
        pq.write_table(
            pa.Table.from_pylist(triplets, schema=_embedder_parquet_schema(pa)),
            train_path,
        )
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

    for p_file in (queries_path, corpus_path, qrels_path):
        rel = p_file.relative_to(out_dir).as_posix()
        emitted[rel] = {"sha256": _sha256_file(p_file), "size_bytes": p_file.stat().st_size}

    manifest = EmbedderExportManifest(
        out_dir=out_dir,
        provider=provider.name,
        model=provider.model,
        format=fmt,
        train_triplets=len(triplets),
        eval_queries=len(eval_queries_rows),
        eval_corpus=len(corpus_rows),
        eval_set_ids_excluded=cfg.eval_set_ids,
        holdout_count=holdout_count,
        holdout_sha256=holdout_sha256,
        no_holdout=no_holdout,
        leakage_check_passed=not no_holdout,
        files=dict(sorted(emitted.items())),
    )
    (out_dir / "manifest.json").write_text(
        json.dumps(manifest.as_dict(), ensure_ascii=False, indent=2) + "\n",
        encoding="utf-8",
    )
    return manifest
