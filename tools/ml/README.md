# Maktaba ML Training Tooling (Epic 61)

Self-hosted training loop for improving Maktaba's Arabic speech-to-text (`whisper-large-v3-turbo`)
and semantic search (`intfloat/multilingual-e5-small`) models on your own lecture archive using
Google Colab GPUs (A100, L4, or 96 GB G4).

## End-to-End Workflow

### 1. Build a Held-Out Evaluation Set (3–5 hours)
Sample a stratified, speaker/library-balanced evaluation set locked out of every future training run:

```bash
python -m maktaba_pipeline ml eval-sample \
  --name ar-eval-v1 \
  --hours 4.0 \
  --seed 42 \
  --out ar-eval-v1.json \
  --speaker-disjoint
```

Open **`/review/studio`** in the Maktaba web app, select `ar-eval-v1`, listen to each segment, fix
any Arabic errors, and press `Enter` (or `⌘/Ctrl+Enter`) to verify. Use **`/review/similar`** and
**`/review/rules`** to fix recurring names, terms, and Quran/hadith phrases across the library.

### 2. Export Leakage-Proof Training Datasets

**ASR (16 kHz mono FLAC/WAV + HF `datasets`-compatible shards):**
```bash
python -m maktaba_pipeline ml export-asr \
  --out /path/to/GoogleDrive/maktaba-ml/datasets/asr-v1 \
  --train-jsonl train_candidates.jsonl \
  --eval-jsonl eval_verified.jsonl \
  --exclude-manifest ar-eval-v1.json \
  --sources human_verified,whisper_cohere_agree
```

**Search Embedder (synthetic Arabic queries + hard negatives):**
```bash
# Default zero-ToS-risk local provider (Ollama + qwen2.5:7b):
python -m maktaba_pipeline ml export-embedder \
  --out /path/to/GoogleDrive/maktaba-ml/datasets/embedder-v1 \
  --provider ollama \
  --model qwen2.5:7b \
  --exclude-manifest ar-eval-v1.json \
  --train-jsonl train_passages.jsonl \
  --eval-jsonl eval_passages.jsonl

# Or paid Google Gemini API (never commit GEMINI_API_KEY):
GEMINI_API_KEY=... python -m maktaba_pipeline ml export-embedder \
  --out /path/to/GoogleDrive/maktaba-ml/datasets/embedder-v1 \
  --provider gemini \
  --model gemini-2.5-flash \
  --accept-provider-terms \
  --exclude-manifest ar-eval-v1.json \
  --train-jsonl train_passages.jsonl \
  --eval-jsonl eval_passages.jsonl
```

Both exporters verify `train_videos ∩ eval_videos == ∅` fail-closed before writing `manifest.json`.

### 3. Train & Resume on Google Colab
Upload or open one of the checked-in notebooks in Google Colab (select a High-RAM GPU runtime):

- [`notebooks/whisper_turbo_finetune.ipynb`](notebooks/whisper_turbo_finetune.ipynb)
  - Supports `TRAINING_MODE = "lora"` (fast, low VRAM, great for 10–100 h) and `"full"` (best on
    96 GB G4 / A100 with 200+ h).
  - Auto-resumes from the latest Drive checkpoint on reconnect (`get_last_checkpoint`).
  - Evaluates baseline vs fine-tuned on the held-out `eval` split (strict & Arabic-normalized
    WER/CER + per-speaker breakdown).
  - Exports **CTranslate2** (Windows/Linux/CUDA/CPU) and **MLX** (Apple Silicon) artifacts, each
    with a SHA-256-sealed `maktaba-model.json`.
- [`notebooks/embedder_finetune.ipynb`](notebooks/embedder_finetune.ipynb)
  - Fine-tunes `intfloat/multilingual-e5-small` with `"query: "` / `"passage: "` prefixes and
    `CachedMultipleNegativesRankingLoss` over mined hard negatives.
  - Auto-resumes from Drive checkpoints and evaluates `MRR@10`, `NDCG@10`, `Recall@5/10/20`
    against the baseline before exporting a SentenceTransformer folder + `maktaba-model.json`.

### 4. Import, A/B Compare, and Safely Promote
Download the exported model directory from Google Drive and verify/install it locally:

```bash
python -m maktaba_pipeline ml import-model \
  --dir /path/to/downloaded/whisper-turbo-ar-v1-ct2

python -m maktaba_pipeline ml compare \
  --eval-dir /path/to/datasets/asr-v1 \
  --baseline dropbox-dash/faster-whisper-large-v3-turbo \
  --candidate custom:whisper-turbo-ar-v1-ct2
```

Activate only for new videos first (`reprocess_scope: "none"`), then optionally re-transcribe or
re-index a single library after confirming metrics improve on the held-out eval set.

## Validating Notebooks Locally
```bash
python3 tools/ml/validate_notebooks.py
```
