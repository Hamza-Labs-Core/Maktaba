# Story 61.08 — Model import back, custom model resolver, A/B comparison & safe switchover

> Epic 61 · Phase 3 · Depends on: 61.01, 61.04, 61.06, 61.07

## Why

Once a fine-tuned Whisper or embedder artifact comes back from Google Colab, Maktaba needs a safe, verifiable way to install it locally, test it side by side against the current production model on the held-out eval set, select it cleanly across MLX/CTranslate2/SentenceTransformer workers without editing the signed `shared/components/catalog.toml`, and trigger scoped re-transcription or re-embedding only when ready.

## Description

### 1. Local Custom Model Import & Verification (`pipeline/src/maktaba_pipeline/ml/model_import.py`)
- `maktaba-pipeline ml import-model <source_dir>`:
  - Reads and validates `maktaba-model.json` (`schema == 1`, valid `slug`, `kind`, `runtime`, non-empty `files`).
  - Verifies SHA-256 and byte size of every file listed in `files` (rejecting path traversal, missing files, or mismatched digests before copying anything).
  - Verifies runtime layout integrity:
    - `ct2`: `model.bin` and `config.json` present;
    - `mlx`: `config.json` and (`weights.safetensors` or `weights.npz`) present;
    - `sentence_transformers`: `config.json` and (`model.safetensors` or `pytorch_model.bin`) present.
  - Installs into `<MAKTABA_MODEL_CACHE_DIR>/custom/<slug>/` (default `~/.maktaba/models/custom/<slug>/`), computes deterministic `sha256_tree`, and inserts/updates the `custom_models` row.

### 2. Custom Model Resolution in Pipeline (`stt/engine.py`, `search/semantic.py`)
- Adds a clean resolver helper for `custom:<slug>` references:
  - Looks up `<MAKTABA_MODEL_CACHE_DIR>/custom/<slug>/` (with verified `maktaba-model.json` marker) and returns the local folder path to `stt/ct2.py`, `stt/batched.py`, and `search/semantic.py`.
  - `stt/engine.fingerprint_model("custom:<slug>")` preserves the distinct slug so switching to a fine-tuned model distinguishes transcripts in `transcripts.model` and fingerprints cleanly, while keeping `shared/components/catalog.toml` and `tools/release/cmd/pin-models` completely untouched.
  - Note: existing human edits are preserved automatically on re-transcription via `pipeline/src/maktaba_pipeline/transcript/edits.py` (`carry_over`).

### 3. A/B Evaluation & Safe Switchover (`pipeline/src/maktaba_pipeline/ml/compare.py`, `api/internal/handlers/ml/`)
- `maktaba-pipeline ml compare --eval-set <name> --baseline <model_ref> --candidate <custom:slug>`:
  - Evaluates both models on the frozen eval set (ASR WER/CER or retrieval MRR@10/NDCG@10/Recall@10), stores both runs and the linked `baseline_run_id` in `eval_runs`, prints a side-by-side summary table with per-stratum deltas and top improvements/regressions, and marks `custom_models.status = 'evaluated'`.
- Go API (`api/internal/handlers/ml/`): home-admin only:
  - `GET /api/ml/models`: lists `custom_models` + latest `eval_runs` summary.
  - `POST /api/ml/models`: registers a verified custom model manifest.
  - `GET /api/ml/eval-runs`: lists stored A/B comparisons (`?eval_set=`).
  - `POST /api/ml/models/{id}/activate`: sets the custom model active in `custom_models` and writes the active model preference into `app_settings` (`rules.transcription.custom_model` or `rules.search.custom_embed_model`), with explicit `reprocess_scope` (`"none"` default | `"library"` with `library_id` | `"videos"` with `video_ids[]`) so activating a model NEVER triggers an unintended full-library re-transcription.

## Acceptance Criteria

- `import-model` rejects corrupted files, missing weights, invalid slugs, or path traversal in `maktaba-model.json`.
- `stt/engine.py` and `search/semantic.py` resolve `custom:<slug>` to the verified local directory without altering `catalog.toml`.
- `compare` persists side-by-side `eval_runs` metrics and deltas for both ASR and retrieval eval sets.
- `POST /api/ml/models/{id}/activate` defaults to `reprocess_scope: "none"`, only enqueues scoped jobs when explicitly requested, and records activation cleanly.
- Go and Python unit/integration tests pass in the same PR.
