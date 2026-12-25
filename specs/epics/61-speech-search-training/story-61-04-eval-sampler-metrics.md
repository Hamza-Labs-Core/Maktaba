# Story 61.04 — Stratified held-out eval sampler & Arabic WER/CER scoring

> Epic 61 · Phase 2 · Depends on: 61.01 · Gates: 61.05, 61.06, 61.07, 61.08

## Why

Without a balanced, held-out, human-verified Arabic evaluation set, model fine-tuning cannot distinguish real gains from overfitting to one speaker or library. Because top speakers can account for thousands of hours while smaller channels have only dozens, naive random sampling skews evaluation toward one voice.

## Description

### 1. Arabic-aware ASR Metrics (`pipeline/src/maktaba_pipeline/ml/metrics.py`)
- Pure-Python, deterministic WER and CER evaluator (zero external ML dependencies so it runs everywhere in CI):
  - **Normalization modes**:
    - `strict`: Unicode NFC, collapse whitespace, strip ASCII/Arabic punctuation (`.,!?;:،؛؟()«»"-`), preserve hamza, ta-marbuta, ya/alef-maqsura, and harakat differences where present.
    - `arabic_normalized`: reuses `maktaba_pipeline.text.arabic.fold` (strips harakat, tatweel, bidi controls; unifies `أ/إ/آ/ٱ → ا`, `ة → ه`, `ى/ئ/ی → ي`, `ؤ → و`, `ک → ك`; Latin digits; strips punctuation).
  - Exact Levenshtein alignment returning `substitutions`, `deletions`, `insertions`, `ref_words`, `wer`, `ref_chars`, `cer`.
  - Overall aggregate, per-stratum (`speaker_id` / `library_id`) breakdown, and ranked sample diffs (largest WER changes between a baseline and candidate hypothesis).

### 2. Stratified Eval Sampler (`pipeline/src/maktaba_pipeline/ml/eval_sample.py`)
- Deterministic seeded sampler targeting a configurable duration (default `4.0` hours, range `3.0–5.0` hours):
  - Groups candidate active transcripts by stratum (`speaker` when diarized/attributed, falling back to `library_id` / channel).
  - Applies square-root or capped-uniform allocation across top strata so no single scholar dominates the eval set while every major voice is represented.
  - Selects whole videos into the eval holdout first, then samples clean segments (`3.0 <= duration_sec <= 25.0`, non-empty Arabic text, `no_speech_prob < 0.5`) from those videos so the entire video is cleanly locked out of training sets.
  - Supports `--speaker-disjoint` (locks `speaker_ids` in `eval_sets`) as well as default video-disjoint holdout (locks `video_ids` in `eval_sets`, useful when measuring in-speaker improvement on recurring scholars).
  - Persists to `eval_sets` + `eval_items` (or writes a local JSON snapshot when run in offline/fixture mode).

### 3. CLI (`pipeline/src/maktaba_pipeline/ml/cli.py`, wired under `maktaba-pipeline ml`)
- `maktaba-pipeline ml eval-sample --name <name> --hours 4.0 --seed 42 [--speaker-disjoint] [--max-per-stratum-share 0.15]`
- `maktaba-pipeline ml eval-asr --ref <eval_dir_or_set> --hyp <hyp.jsonl> [--baseline <base.jsonl>] [--out report.json]`

## Acceptance Criteria

- `arabic_normalized` WER/CER treats harakat, tatweel, hamza variants (`أ/إ/آ/ا`), `ة/ه`, `ى/ي`, and Arabic punctuation as equivalent; `strict` catches those differences accurately.
- Sampler is 100% deterministic for a fixed seed, respects per-stratum caps, filters out short/long/silent segments, and locks all selected `video_ids` (and `speaker_ids` when `--speaker-disjoint`) on `eval_sets`.
- Unit tests in `pipeline/tests/ml/test_metrics.py` and `pipeline/tests/ml/test_eval_sample.py` cover edge cases (empty refs, Arabic diacritics, Persian look-alikes `ی/ک`, imbalanced strata, determinism).
