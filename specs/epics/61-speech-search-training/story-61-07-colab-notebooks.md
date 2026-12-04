# Story 61.07 — Resumable Google Colab training notebooks (Whisper Turbo & E5 Embedder)

> Epic 61 · Phase 3 · Depends on: 61.05, 61.06 · Gates: 61.08

## Why

Training Whisper large-v3 turbo and `multilingual-e5-small` requires high-VRAM GPUs (such as Colab's A100/L4/G4 96 GB instances), and Colab runtimes can disconnect at any time. Checked-in, validated, resumable notebooks guarantee repeatable runs, automatic Drive checkpoint recovery, objective held-out evaluation at the end of every run, and exact export formats compatible with both Maktaba's Apple Silicon (MLX) and Windows/Linux (CTranslate2) workers.

## Description

Create `tools/ml/` (registered cleanly in `.github/ci-paths.yml` and verified by `tools/ci/ci_paths.py guard`):

### 1. Whisper Large-v3 Turbo Notebook (`tools/ml/notebooks/whisper_turbo_finetune.ipynb`)
- Configuration cell (Colab form parameters): Drive dataset path, Drive run/checkpoint output path, `TRAINING_MODE = "lora" | "full"`, `LORA_R`, `LEARNING_RATE`, `BATCH_SIZE`, `GRAD_ACCUM`, `SAVE_STEPS`, `EVAL_STEPS`, `MODEL_SLUG`.
- Mounts Google Drive, loads `manifest.json` and verifies `leakage_check_passed == true` + shard SHA-256s before training starts.
- Loads `openai/whisper-large-v3-turbo` in bf16 (with gradient checkpointing); applies `peft.LoraConfig` (`q_proj, k_proj, v_proj, out_proj`) in `lora` mode or full weights in `full` mode.
- Uses Hugging Face `Seq2SeqTrainer` with `save_total_limit=3` on Drive and automatic `get_last_checkpoint(OUTPUT_DIR)` resume so any interrupted run picks up cleanly on restart.
- Evaluates baseline `openai/whisper-large-v3-turbo` and the best fine-tuned checkpoint on the held-out eval split using the exact same Arabic normalization (`strict` & `arabic_normalized` WER/CER + per-speaker breakdown).
- Merges LoRA adapters (if `lora`), saves merged Hugging Face weights, and exports:
  - **CTranslate2** (`ct2-transformers-converter --quantization float16`) with `maktaba-model.json` (`runtime: "ct2"`);
  - **MLX** (`weights.safetensors` + `config.json` layout compatible with `mlx-whisper`) with `maktaba-model.json` (`runtime: "mlx"`).
- Every `maktaba-model.json` records `slug`, `kind: "stt"`, `base_model`, `dataset_manifest_sha256`, `eval_metrics`, and per-file SHA-256 + byte sizes.

### 2. Search Embedder Notebook (`tools/ml/notebooks/embedder_finetune.ipynb`)
- Configuration cell: Drive dataset path, Drive run/checkpoint output path, `BASE_MODEL = "intfloat/multilingual-e5-small"`, `BATCH_SIZE`, `MINI_BATCH_SIZE`, `EPOCHS`, `LEARNING_RATE`, `SAVE_STEPS`, `MODEL_SLUG`.
- Mounts Google Drive, verifies `manifest.json` (`leakage_check_passed == true`).
- Formats queries with `"query: "` and positives/hard negatives with `"passage: "` matching `maktaba_pipeline.search.semantic`.
- Trains with `sentence_transformers.SentenceTransformerTrainer` + `CachedMultipleNegativesRankingLoss` (supports large effective batches and explicit hard negatives) with Drive checkpointing + automatic `resume_from_checkpoint` detection.
- Evaluates baseline vs fine-tuned model with `InformationRetrievalEvaluator` (`MRR@10`, `NDCG@10`, `Recall@5/10/20`) on `eval/{queries,corpus,qrels}`.
- Exports the fine-tuned SentenceTransformer directory + `maktaba-model.json` (`kind: "embedding"`, `runtime: "sentence_transformers"`) with per-file SHA-256 hashes.

### 3. Documentation & CI Validation (`tools/ml/README.md`, `tools/ml/validate_notebooks.py`, tests)
- `tools/ml/README.md`: end-to-end guide (export → Drive sync → Colab run & resume → download artifact → `maktaba-pipeline ml import-model` → A/B compare → activate).
- `tools/ml/validate_notebooks.py` + pytest suite: validates nbformat 4 schema, strips/parses every Python code cell (handling IPython magics `%`/`!`) via `ast.parse`, asserts zero committed secrets/API keys/personal Drive IDs, verifies Drive checkpoint resume logic and `maktaba-model.json` emitter cells are present.

## Acceptance Criteria

- Both `.ipynb` files are valid nbformat 4 JSON with clean empty outputs (no leaked runtime logs or paths).
- `validate_notebooks.py` passes in CI, and `tools/ci/ci_paths.py guard` passes with zero uncovered files.
- Both notebooks include Drive checkpoint auto-resume, baseline-vs-tuned held-out eval, and `maktaba-model.json` SHA-256 manifest generation.
