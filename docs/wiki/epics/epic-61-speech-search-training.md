# Epic 61 — Speech & Search Model Training Pipeline

> **Status:** spec (2026-12-03). **Source:** [`specs/epics/61-speech-search-training/`](../../../specs/epics/61-speech-search-training/README.md).
> **Anchors:** [Epic 52](epic-52-transcript-word-review.md) (word flags, `transcript_edits`, undo, batch undo, `carry_over`, `/stream/clip`) · [Epic 51](epic-51-configurable-components.md) (signed `catalog.toml`, `MAKTABA_MODEL_CACHE_DIR`) · [Epic 43](../../../specs/epics/43-pgvector-search/README.md) (`segment_embeddings`, `E5Embedder`) · [Epic 03](epic-03-transcription.md) (MLX/CTranslate2 Whisper and Cohere second listen).

## Goal

Give Maktaba a complete, privacy-preserving closed loop to improve its Arabic speech-to-text (`whisper-large-v3-turbo`) and semantic search (`intfloat/multilingual-e5-small`) models on a home library's own data, training on external GPUs (Google Colab) with resumable Google Drive checkpoints, objective held-out evaluation, and safe local import and A/B verification before switching.

## Key decisions

| | |
|---|---|
| Reuse Epic 52 | Every manual, studio, bulk-similar, and auto-rule edit writes to `transcript_edits` via `transcript.ApplyEdit`, keeping `word_data`, `transcripts.revision`, `Undo`, `UndoBatch`, `carry_over`, `subtitle_gen`, and single-segment `index` unified |
| Eval set first | A deterministic stratified 3–5 h held-out Arabic eval set (`eval_sets` / `eval_items`) is sampled and human-verified first; strict & Arabic-normalized WER/CER and retrieval MRR@10/NDCG@10/Recall@10 measure every model change |
| Hard leakage guard | ASR and embedder exporters mechanically assert `train_videos ∩ eval_videos == ∅` (and optionally `train_speakers ∩ eval_speakers == ∅`) and record the proof in `manifest.json` |
| Learned rules | Scoped `correction_rules` (`speaker > channel > library > global`) with `suggest` or `auto_apply` apply automatically to newly transcribed videos alongside corpus-wide exact/folded/fuzzy bulk fix |
| Licensing & privacy | Private media and fine-tuned weights stay strictly local / private Drive; ASR rows tag `label_source` (`human_verified`, `whisper_cohere_agree`, `cohere_relabel`); embedder query generation supports local Ollama (`qwen2.5:7b`) alongside paid-tier Gemini (`GEMINI_API_KEY` via env only + explicit terms acknowledgement) |
| Resumable Colab | Checked-in notebooks under `tools/ml/notebooks/` checkpoint to Google Drive, auto-resume after disconnects, evaluate baseline vs tuned on the held-out set, and emit CTranslate2, MLX, and SentenceTransformer artifacts with `maktaba-model.json` SHA-256 manifests |
| Signed catalog intact | Custom trained models install into `<MAKTABA_MODEL_CACHE_DIR>/custom/<slug>/` and register in `custom_models` without mutating `shared/components/catalog.toml`; promotion defaults to `reprocess_scope: "none"` after A/B `eval_runs` verification |

## Stories

| # | Story | Phase |
|---|---|---|
| 61.01 | [Data model & migration slot 0242 for ML training and correction rules](../../../specs/epics/61-speech-search-training/story-61-01-ml-training-schema.md) | 1 |
| 61.02 | [Listen-and-Correct Studio: 30 s segment clips, eval verification API & RTL workbench](../../../specs/epics/61-speech-search-training/story-61-02-listen-correct-studio.md) | 1 |
| 61.03 | [Find Similar Everywhere & Learned Correction Rules](../../../specs/epics/61-speech-search-training/story-61-03-similar-correction-rules.md) | 1 |
| 61.04 | [Stratified held-out eval sampler & Arabic WER/CER scoring](../../../specs/epics/61-speech-search-training/story-61-04-eval-sampler-metrics.md) | 2 |
| 61.05 | [ASR training dataset export (human + pseudo-label agreement, leakage-proof)](../../../specs/epics/61-speech-search-training/story-61-05-asr-dataset-export.md) | 2 |
| 61.06 | [Search-embedder dataset export (synthetic queries + hard negatives) & retrieval eval](../../../specs/epics/61-speech-search-training/story-61-06-embedder-dataset-eval.md) | 2 |
| 61.07 | [Resumable Google Colab training notebooks (Whisper Turbo & E5 Embedder)](../../../specs/epics/61-speech-search-training/story-61-07-colab-notebooks.md) | 3 |
| 61.08 | [Model import back, custom model resolver, A/B comparison & safe switchover](../../../specs/epics/61-speech-search-training/story-61-08-model-import-ab.md) | 3 |

## Where it will live (the developer view)

| Part | Where |
|---|---|
| Schema & migration | `shared/db/migrations/0242_ml_training.sql` (+ `.sqlite.sql`), `SchemaRev = 242` |
| Segment clips | `streaming/internal/handlers/clip.go` |
| Review Studio, Similar, Rules & ML API | `api/internal/handlers/review/`, `api/internal/handlers/ml/` |
| Review Studio, Similar & Rules UI | `web/src/pages/review/Studio.tsx`, `Similar.tsx`, `Rules.tsx` |
| Dataset export, metrics, rules & import CLI | `pipeline/src/maktaba_pipeline/ml/`, `pipeline/src/maktaba_pipeline/transcript/rules.py` |
| Custom model resolvers | `pipeline/src/maktaba_pipeline/stt/engine.py`, `pipeline/src/maktaba_pipeline/search/semantic.py` |
| Colab notebooks & validator | `tools/ml/notebooks/`, `tools/ml/validate_notebooks.py` |
