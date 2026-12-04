# Story 61.05 — ASR training dataset export (human + pseudo-label agreement, leakage-proof)

> Epic 61 · Phase 2 · Depends on: 61.04 · Gates: 61.07

## Why

Human-verified segments provide gold supervision, while segments where Whisper large-v3 turbo and the Cohere Arabic second listen independently agree provide hundreds to thousands of hours of clean domain-specific Arabic audio without manual transcription cost. Both must be packaged cleanly at 16 kHz mono in a Hugging Face `datasets`-compatible format with mechanical guarantees against eval-set leakage.

## Description

### Pipeline Exporter (`pipeline/src/maktaba_pipeline/ml/asr_dataset.py`)
1. **Source selection** (`--sources`, default `human_verified,whisper_cohere_agree`):
   - `human_verified`: segments verified in `eval_items` (`split='train'`) or edited in `transcript_edits` (`undone_at IS NULL`) whose videos are not in any held-out `eval` set.
   - `whisper_cohere_agree`: segments from transcripts that completed `second_listen` (`relisten_attempts` succeeded) where:
     - Whisper and Cohere agree completely after `text.arabic.fold` (normalized WER = 0.0, or ≤ configurable `--max-agreement-wer`, default `0.0`);
     - `avg_logprob >= --min-avg-logprob` (default `-0.4`) and `no_speech_prob <= --max-no-speech` (default `0.3`);
     - No open `word_flags` exist on that segment;
     - Duration is within `[1.0, 30.0]` s (Whisper's native window).
   - `cohere_relabel` (opt-in only, disabled by default): segments where Cohere replaced Whisper words, explicitly tagged with `label_source = "cohere_relabel"` for license/provenance filtering.
2. **Hard leakage guard (fail-closed)**:
   - Loads every `video_id` (and when `--exclude-eval-speakers`, every `speaker_id`) from all active/frozen `eval_sets` (plus any explicit `--exclude-manifest` file).
   - Drops any candidate training row matching a held-out video (or locked eval speaker), and runs a post-assembly assertion that `train_videos ∩ eval_videos == ∅` (and `train_speakers ∩ eval_speakers == ∅` when enabled). Fails non-zero before writing `manifest.json` if violated.
3. **Audio cutting**:
   - Extracts exact `[start_sec, end_sec]` segments at **16 kHz, mono, 16-bit PCM** (`FLAC` or `WAV`) via `ffmpeg` from `audio_cache` (preferred) or source media file.
   - Optional dry-run / metadata-only mode and injectable cutter seam for fast offline unit tests.
4. **Hugging Face `datasets`-compatible output**:
   - Writes sharded Parquet files (`data/train-00000-of-0000N.parquet`, `data/eval-00000-of-00001.parquet`) with standard columns (`id`, `audio`, `text`, `original_text`, `duration_sec`, `video_id`, `library_id`, `speaker_id`, `language`, `label_source`, `split`), `dataset_info.json`, and `manifest.json` (total hours per split/source, speaker counts, `eval_set_ids_excluded`, `leakage_check_passed: true`, SHA-256 of every emitted file).
   - Destination directory can be any local path (such as a Google Drive-synced folder).

### CLI
- `maktaba-pipeline ml export-asr --out <dir> [--eval-set <name>] [--sources human_verified,whisper_cohere_agree] [--max-hours 200] [--audio-format flac|wav] [--embed-audio] [--exclude-eval-speakers]`

## Acceptance Criteria

- Exported Parquet shards load directly via `pyarrow.parquet` (and `datasets.load_dataset("parquet", data_files=...)`) with matching schema and non-empty audio/text.
- Leakage guard rejects any attempt to include an eval-set video (or locked eval speaker) in `train`, and records the verification proof in `manifest.json`.
- Whisper/Cohere agreement filter accurately compares normalized Arabic text and excludes segments with open `word_flags` or out-of-range duration/confidence.
- Unit tests in `pipeline/tests/ml/test_asr_dataset.py` run offline with synthetic audio/DB fixtures and zero external network calls.
