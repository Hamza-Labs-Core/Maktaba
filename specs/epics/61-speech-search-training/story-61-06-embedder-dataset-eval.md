# Story 61.06 — Search-embedder dataset export (synthetic queries + hard negatives) & retrieval eval

> Epic 61 · Phase 2 · Depends on: 61.04 · Gates: 61.07

## Why

Semantic search currently runs generic `intfloat/multilingual-e5-small` (384 dimensions, `query: ` / `passage: ` prefixes). Fine-tuning it on Arabic Islamic lecture passages paired with natural user search queries and hard negatives (topically close passages from other lectures) dramatically improves top-10 retrieval quality on fiqh, tafsir, hadith, and scholar-specific questions.

## Description

### 1. Pluggable Synthetic Query Generator (`pipeline/src/maktaba_pipeline/ml/embedder_dataset.py`)
- Samples clean, informative Arabic transcript passages (single segment or sliding window of 2–3 contiguous segments, ~40–200 words) stratified across libraries/speakers while respecting the held-out eval split (`train_videos ∩ eval_videos == ∅`).
- Generates 1–3 realistic Arabic (and optionally cross-lingual English) search queries per passage using a pluggable LLM provider interface:
  - **`ollama`** (default zero-ToS-risk local provider): calls the local Ollama HTTP API (e.g. `qwen2.5:7b`, Apache 2.0, already in Maktaba's catalog).
  - **`gemini`**: calls the paid Google Gemini API using `GEMINI_API_KEY` from environment/config (never committed to Git or notebooks). Requires `--accept-provider-terms` acknowledging Google's Gemini API Additional Terms of Service.
  - **`openai-compat`**: any OpenAI-compatible `/v1/chat/completions` endpoint using `MAKTABA_LLM_API_KEY`.
- Resumable JSONL checkpointing per passage ID so large generation runs can pause and resume without re-billing or losing progress.

### 2. Hard-Negative Mining
- For each `(query, positive_passage)` pair, mines K hard negatives (default `K = 4`) from *different* videos (and different series where metadata exists):
  - **Lexical candidates**: Arabic-folded BM25 / token-overlap top hits (`text.arabic.fold`).
  - **Dense candidates** (when vectors/embedder are provided): cosine-nearest passages from the baseline `multilingual-e5-small` embedder with a similarity ceiling (`max_neg_sim <= 0.88`) to filter out false negatives (duplicate quotes/verses).
- Outputs Hugging Face / `sentence-transformers` ready layout:
  - `train_triplets.parquet` (`query`, `positive`, `negatives`, `video_id`, `library_id`, `speaker_id`)
  - `eval/queries.jsonl`, `eval/corpus.jsonl`, `eval/qrels.tsv`
  - `manifest.json` (provider, model, counts, eval leakage proof, SHA-256 checksums)

### 3. Retrieval Evaluator (`pipeline/src/maktaba_pipeline/ml/retrieval_eval.py`)
- Pure-Python + NumPy retrieval metrics against `eval/{queries,corpus,qrels}`:
  - `MRR@10`, `NDCG@10`, `Recall@5`, `Recall@10`, `Recall@20`, plus per-library breakdown and worst-query diffs comparing baseline vs candidate embedder.
- Always applies exact `E5Embedder` prefixes (`"query: "` and `"passage: "`) so eval scores match production `maktaba_pipeline.search.semantic`.

### CLI
- `maktaba-pipeline ml export-embedder --out <dir> --provider ollama|gemini|openai-compat --model <name> [--eval-set <name>] [--max-passages 10000] [--hard-negatives 4]`
- `maktaba-pipeline ml eval-embedder --eval-dir <dir> --model <model_or_path> [--baseline-model <model>] [--out report.json]`

## Acceptance Criteria

- Provider abstraction never logs or writes API keys to disk, manifest, or stdout; Gemini refuses to run without `GEMINI_API_KEY` and `--accept-provider-terms`.
- Hard-negative miner never selects passages from the same `video_id` as the positive, respects the similarity ceiling, and enforces `train_videos ∩ eval_videos == ∅`.
- Retrieval evaluator computes exact `MRR@10`, `NDCG@10`, and `Recall@K` verified against known analytical test vectors in `pipeline/tests/ml/test_retrieval_eval.py`.
- All unit tests run offline with mocked provider/embedder fakes.
