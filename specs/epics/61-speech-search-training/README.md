# Epic 61: Speech & Search Model Training Pipeline

> **Status:** spec (2026-12-03). **Where:** `shared/db/migrations/` (slot 0242), `api/internal/handlers/review/`, `api/internal/handlers/ml/`, `streaming/internal/handlers/clip.go`, `web/src/pages/review/`, `pipeline/src/maktaba_pipeline/ml/`, `pipeline/src/maktaba_pipeline/transcript/rules.py`, `pipeline/src/maktaba_pipeline/stt/engine.py`, `pipeline/src/maktaba_pipeline/search/semantic.py`, and `tools/ml/notebooks/`.
>
> **Builds on:**
> - [Epic 52](../52-transcript-word-review/README.md) (word flags, `transcript_edits` with code-point spans, undo, batch undo, `carry_over`, `vocabulary`, `vocab_pairs`, `/stream/clip`, `/review` queue, `WordPicker`);
> - [Epic 51](../51-configurable-components/README.md) (the signed component catalog `shared/components/catalog.toml`, `model.*` assets, `MAKTABA_MODEL_CACHE_DIR`);
> - [Epic 43](../43-pgvector-search/README.md) (pgvector `segment_embeddings` and `E5Embedder` in `pipeline/src/maktaba_pipeline/search/semantic.py`);
> - [Epic 03](../03-transcription/README.md) (MLX and CTranslate2 batched Whisper engines and the Cohere Arabic second-listen stage).
>
> **Wiki:** [epic-61-speech-search-training.md](../../../docs/wiki/epics/epic-61-speech-search-training.md).

## 1. Why

Maktaba transcribes tens of thousands of hours of Arabic lectures and indexes tens of millions of segments for semantic and keyword search. General-purpose models (`whisper-large-v3-turbo` and `intfloat/multilingual-e5-small`) miss recurring speaker names, scholarly terminology, Quranic and hadith phrasing, and dialectal pronunciations across channels with heavy per-speaker repetition.

Improving both models on a home library's own data requires a complete closed loop:

1. **Human correction at segment speed:** reviewers listen to exact segment or word-range audio synced with RTL Arabic text, edit and verify segments, and persist durable, attributed, undoable edits.
2. **Multiply every fix across the library:** once a recurring mistake is corrected, find exact, Arabic-normalized, and fuzzy occurrences across all active transcripts (not only open `word_flags`), audition and bulk-apply in one undoable batch, and promote high-confidence fixes into scoped correction rules (`speaker`, `channel`, `library`, `global`) for future transcripts.
3. **Leakage-proof datasets and objective evaluation:** build a stratified, human-verified held-out evaluation set (3–5 hours balanced across speakers/libraries) first, compute Arabic-normalized WER/CER and retrieval metrics (MRR@10, NDCG@10, Recall@10), and export Hugging Face `datasets`-compatible training sets (human-verified + Whisper/Cohere agreement pseudo-labels for ASR; synthetic queries + hard negatives for search embeddings) to a Google Drive-syncable folder while strictly excluding eval-set videos (and optionally speakers).
4. **Resumable cloud GPU training:** self-contained Google Colab notebooks for fine-tuning Whisper large-v3 turbo (LoRA or full fine-tune) and `multilingual-e5-small` from Drive checkpoints that survive session interruptions, evaluate against the held-out eval set, and export ready-to-run artifacts (CTranslate2, MLX, SentenceTransformer) with SHA-256 manifests.
5. **Safe import back and A/B verification:** import trained artifacts into Maktaba's local custom-model registry without mutating the signed built-in `catalog.toml`, compare candidate vs active models side by side on the held-out eval set, and only then promote and run scoped re-transcription or re-embedding (preserving human edits via `carry_over`).

## 2. What exists on `main`, and the gaps

Verified on `origin/main` at `cacee5913` (2026-12-03).

| Area | What already exists | Gap |
|---|---|---|
| Durable edits & undo | `api/internal/transcript/edit.go` (`ApplyEdit`, `Undo`, `UndoBatch`), `transcript_edits` (slot 0187), `worddata.Edit`, `transcripts.revision`, automatic `subtitle_gen` + single-segment `index` enqueue, `pipeline/src/maktaba_pipeline/transcript/edits.py` (`carry_over`) | No segment-level verification state (`verified` even when zero edits are needed for ground-truth eval/train rows). |
| Audio clips | `streaming/internal/handlers/clip.go` (`GET /stream/clip/{video_id}?track=N&start=S&end=E&sig=...`), AAC/Opus ffmpeg cut + 500 MB LRU cache, `MaxClipSec = 12.0`; `GET /api/review/flags/{id}/clip` | Capped at 12 s (Whisper segments run up to 30 s); no route to sign a clip for an arbitrary transcript segment or time range. |
| Review UI | `/review` (`web/src/pages/review/Review.tsx`, `ClipPlayer.tsx`, `WordPanel.tsx`, `keys.ts`) with physical `KeyboardEvent.code` shortcuts and RTL `<bdi>`; `WordPicker` in `VideoDetail.tsx` | `/review` only reviews flagged single words; `WordPicker` has no inline synced audio player, no full-segment edit mode, and no continuous segment-by-segment eval studio. |
| Bulk apply & learning | `ApplyToSameKey` in `POST /api/review/flags/{id}/resolve` applies to other open `word_flags` with the exact same folded key; `vocab_pairs` puts `meant` first in `word_check` candidates and feeds `vocabulary` after 3 uses (driving Whisper's derived `initial_prompt`) | Does not search across unflagged `transcript_segments`; no fuzzy/phrase matching; no audio preview per match in bulk review; no scoped `correction_rules` (`speaker`, `channel`, `library`, `global`) with explicit `suggest` vs `auto_apply` behavior on new transcripts. |
| Evaluation | `pipeline/src/maktaba_pipeline/word_review/eval/` evaluates `word_check` flag precision/recall on small `.hyp.json`/`.ref.txt` clips; `GET /api/review/corrections/export` exports a flat CSV of edits | No stratified held-out eval set manager; no Arabic-normalized WER/CER scorer; no retrieval evaluator (MRR@10, NDCG@10, Recall@10); no human-verified reference corpus yet. |
| Dataset export | `pipeline/src/maktaba_pipeline/text/arabic.py` (`light`, `fold`), `audio_cache` 16 kHz WAVs, `relisten_attempts` (Cohere second listen), `word_data` flags (`HEARD_DIFFERENTLY`, `INSERTED`, `QURAN`), `segment_embeddings` | No 16 kHz mono clip exporter to HF Parquet/manifest layout; no Whisper/Cohere agreement pseudo-label miner; no eval leakage guard; no synthetic query + hard-negative generator for embedder training. |
| Cloud training | None | No Colab notebooks for Whisper large-v3 turbo (LoRA/full) or `multilingual-e5-small` with Drive checkpoint resume, eval reporting, and CT2/MLX/SentenceTransformer export. |
| Model selection & import | `shared/components/catalog.toml` pins built-in `model.*` entries via `tools/release/cmd/pin-models`; `stt/ct2.py`, `stt/batched.py`, and `search/semantic.py` already accept local directory paths via `MAKTABA_STT_MODEL` / `MAKTABA_EMBED_MODEL`; `api/internal/handlers/models/` exposes static fallback catalog | No `custom_models` DB registry, no SHA-256 manifest verifier on import, no `custom:<slug>` resolver in STT/embedder settings, no stored A/B `eval_runs` comparison, and no safe scoped re-transcribe/re-embed trigger. |

## 3. Goals & Non-Goals

### Goals

1. **Build directly on Epic 52:** reuse `transcript_edits`, `word_flags`, `ApplyEdit`, `Undo`, `UndoBatch`, `carry_over`, `text.arabic.fold`, and `/stream/clip` — never introduce a parallel edit ledger.
2. **Eval set first:** produce a stratified, leakage-locked 3–5 hour Arabic eval set before any model training begins so every model change is measured objectively.
3. **Fast, RTL-correct, keyboard-first review:** physical `KeyboardEvent.code` shortcuts work identically on Arabic and Latin keyboards; audio stays synced to the active segment or word span.
4. **Zero silent leakage:** training exports mechanically assert that `train_videos ∩ eval_videos == ∅` (and optionally `train_speakers ∩ eval_speakers == ∅`), recording the proof in `manifest.json`.
5. **Resumable Colab workflows:** training runs checkpoint every N steps to Google Drive, resume cleanly after disconnects, evaluate on the held-out eval set, and emit verifiable artifacts for both Apple Silicon (MLX) and CUDA/CPU (CTranslate2).
6. **Signed catalog stays pure:** custom fine-tuned models register in `custom_models` under `<MAKTABA_MODEL_CACHE_DIR>/custom/<slug>/` with SHA-256 verification and never mutate `shared/components/catalog.toml`.
7. **Scoped, reversible promotion:** A/B eval deltas are stored before switching; promoting a model never triggers an unrequested full-library re-transcription.

### Non-Goals

- **No in-server GPU training:** all fine-tuning runs on external GPUs (Google Colab) via exported datasets and Drive sync; the home server never trains weights.
- **No automatic public publishing:** datasets, transcripts, audio clips, and fine-tuned weights remain private unless an explicit release decision is recorded separately.
- **No replacement of Epic 52's word-check signals:** Epic 61 extends Epic 52 with segment studio review, corpus-wide similar search, correction rules, dataset export, training notebooks, and custom model import.
- **No changes to native mobile/TV apps in this epic:** the training and review studio is a home-admin web and CLI workflow.

## 4. Privacy, Licensing & Governance

| Asset / Service | License / Terms | Policy in Maktaba |
|---|---|---|
| Library audio & transcripts | Private household / channel media | **Strictly private.** Never committed to Git, never uploaded to public Hugging Face repos, and only written to an admin-chosen local export folder (e.g. a private Google Drive sync directory). |
| `openai/whisper-large-v3-turbo` (`mlx-community/whisper-large-v3-turbo`, `dropbox-dash/faster-whisper-large-v3-turbo`) | MIT | Permissive for fine-tuning and local deployment. |
| `intfloat/multilingual-e5-small` | MIT | Permissive for fine-tuning and local deployment. |
| `CohereLabs/cohere-transcribe-arabic-07-2026` | Apache 2.0 (gated Hugging Face repository requiring license acceptance) | Check the current Hugging Face model card and any Cohere Acceptable Use Policy terms before training on teacher outputs or redistributing derived weights. Every exported ASR sample tags its `label_source` (`human_verified`, `whisper_cohere_agree`, `cohere_relabel`) so training runs can filter by provenance (e.g. `--sources human_verified,whisper_cohere_agree` or human-only). |
| Google Gemini API (synthetic query generation) | Google Gemini API Additional Terms of Service | **Two mandatory safeguards:** (1) Always use a **paid** API tier / Google Cloud billing project so private library transcripts are not used to train Google models; supply `GEMINI_API_KEY` via environment variable only, never in repo files or notebooks. (2) Gemini's Additional Terms restrict using API outputs to develop models that compete with Google services. Because a fine-tuned domain embedder may fall under a broad interpretation of that clause, the embedder dataset generator also supports **local open-weight LLMs via Ollama** (such as `qwen2.5:7b`, Apache 2.0, already in Maktaba's catalog) and any OpenAI-compatible endpoint as zero-ToS-risk alternatives, and requires an explicit `--accept-provider-terms` flag when selecting `gemini`. |
| Fine-tuned weights | Derived from private data + base model | Kept strictly in private Drive and local `<MAKTABA_MODEL_CACHE_DIR>/custom/`; never pushed publicly without an explicit decision. |

## 5. Data Model Changes (Migration Slot `0242`)

One additive migration (`shared/db/migrations/0242_ml_training.sql` and `.sqlite.sql` twin; `SchemaRev` raised from `241` to `242` across API, streaming, and pipeline; `MANIFEST.md` and `api/internal/cluster/copy_tables_pg_test.go` updated; `maktaba_worker` grants added).

### Tables

1. **`correction_rules`** (replicated in node copies; no secrets):
   - `id UUID PRIMARY KEY`
   - `scope TEXT NOT NULL CHECK (scope IN ('global', 'library', 'channel', 'speaker'))`
   - `scope_id UUID` (`NULL` iff `scope = 'global'`; references `libraries.id`, `youtube_channels.id` / collection id, or `speakers.id` logically)
   - `owner TEXT GENERATED ALWAYS AS (COALESCE(scope_id::text, '')) STORED`
   - `language TEXT NOT NULL DEFAULT 'ar'`
   - `wrong TEXT NOT NULL`, `wrong_key TEXT NOT NULL` (Arabic-folded key matching `review.Key` / `text.arabic.fold`)
   - `right_text TEXT NOT NULL`
   - `match_mode TEXT NOT NULL DEFAULT 'folded' CHECK (match_mode IN ('exact', 'folded'))`
   - `action TEXT NOT NULL DEFAULT 'suggest' CHECK (action IN ('suggest', 'auto_apply'))`
   - `enabled BOOLEAN NOT NULL DEFAULT true`
   - `hits INTEGER NOT NULL DEFAULT 0`
   - `created_by UUID`, `created_at TIMESTAMPTZ NOT NULL DEFAULT now()`, `updated_at TIMESTAMPTZ NOT NULL DEFAULT now()`
   - `UNIQUE (scope, owner, language, wrong_key, match_mode)`

2. **`eval_sets`** (replicated in node copies):
   - `id UUID PRIMARY KEY`
   - `name TEXT NOT NULL UNIQUE`
   - `kind TEXT NOT NULL CHECK (kind IN ('asr', 'retrieval'))`
   - `language TEXT NOT NULL DEFAULT 'ar'`
   - `status TEXT NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'active', 'frozen'))`
   - `config JSONB NOT NULL DEFAULT '{}'` (target hours, min/max duration, strata weights, seed, speaker-disjoint flag)
   - `video_ids UUID[] NOT NULL DEFAULT '{}'` (locked holdout video IDs)
   - `speaker_ids UUID[] NOT NULL DEFAULT '{}'` (locked holdout speaker IDs when speaker-disjoint)
   - `created_by UUID`, `created_at TIMESTAMPTZ NOT NULL DEFAULT now()`, `frozen_at TIMESTAMPTZ`

3. **`eval_items`** (replicated in node copies):
   - `id UUID PRIMARY KEY`
   - `eval_set_id UUID NOT NULL REFERENCES eval_sets(id) ON DELETE CASCADE`
   - `video_id UUID NOT NULL`, `transcript_id UUID NOT NULL`, `segment_seq INTEGER NOT NULL`
   - `start_sec REAL NOT NULL`, `end_sec REAL NOT NULL`
   - `speaker_id UUID`, `library_id UUID NOT NULL`
   - `split TEXT NOT NULL DEFAULT 'eval' CHECK (split IN ('eval', 'train'))`
   - `original_text TEXT NOT NULL`, `ref_text TEXT`
   - `status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'verified', 'skipped'))`
   - `verified_by UUID`, `verified_at TIMESTAMPTZ`
   - `edit_count INTEGER NOT NULL DEFAULT 0`
   - `metadata JSONB NOT NULL DEFAULT '{}'`
   - `UNIQUE (eval_set_id, transcript_id, segment_seq)`

4. **`custom_models`** (replicated in node copies; paths point to relative slugs under `<MAKTABA_MODEL_CACHE_DIR>/custom/<slug>`):
   - `id UUID PRIMARY KEY`
   - `slug TEXT NOT NULL UNIQUE` (`^[a-z0-9][a-z0-9._-]{1,62}$`)
   - `kind TEXT NOT NULL CHECK (kind IN ('stt', 'embedding'))`
   - `runtime TEXT NOT NULL CHECK (runtime IN ('mlx', 'ct2', 'sentence_transformers'))`
   - `name TEXT NOT NULL`, `base_model TEXT NOT NULL`
   - `local_path TEXT NOT NULL`
   - `manifest JSONB NOT NULL DEFAULT '{}'`
   - `sha256_tree TEXT NOT NULL`
   - `status TEXT NOT NULL DEFAULT 'imported' CHECK (status IN ('imported', 'evaluated', 'active', 'archived'))`
   - `created_at TIMESTAMPTZ NOT NULL DEFAULT now()`, `activated_at TIMESTAMPTZ`

5. **`eval_runs`** (replicated in node copies):
   - `id UUID PRIMARY KEY`
   - `eval_set_id UUID NOT NULL REFERENCES eval_sets(id) ON DELETE CASCADE`
   - `model_ref TEXT NOT NULL` (catalog model id or `custom:<slug>`)
   - `custom_model_id UUID REFERENCES custom_models(id) ON DELETE SET NULL`
   - `baseline_run_id UUID REFERENCES eval_runs(id) ON DELETE SET NULL`
   - `metrics JSONB NOT NULL DEFAULT '{}'` (WER, CER, normalized WER/CER, S/I/D; or MRR@10, NDCG@10, Recall@5/10/20)
   - `per_stratum JSONB NOT NULL DEFAULT '{}'` (per-speaker / per-library breakdown)
   - `sample_diffs JSONB NOT NULL DEFAULT '[]'` (top improvements and regressions)
   - `created_at TIMESTAMPTZ NOT NULL DEFAULT now()`

## 6. API Surface (Home Admin Only)

All routes sit behind home-admin authentication (`review.gate` / `authmw.RequireAdmin`) and return RFC 9457 problems on errors.

| Method & Path | Story | Purpose |
|---|---|---|
| `GET /api/videos/{id}/transcript/segments/{seq}/clip` | 61.02 | Signed clip URL for a segment (up to 30 s) or explicit `?start=&end=` word range |
| `GET /api/review/eval-sets` | 61.02 | List eval sets with verification counts and total audio hours |
| `POST /api/review/eval-sets` | 61.02 | Create a draft eval set (metadata + explicit or sampled items) |
| `GET /api/review/eval-sets/{id}/items` | 61.02 | Paginated items in an eval set (filter by `status`, `library`, `speaker`) |
| `POST /api/review/eval-sets/{id}/items/{itemId}/verify` | 61.02 | Verify or skip a segment; if text changed, applies a durable `transcript_edits` row via `transcript.ApplyEdit` |
| `POST /api/review/similar/search` | 61.03 | Search across active transcripts (`exact`, `folded`, `fuzzy`, `word_flags`) returning matches with context and signed clip URLs |
| `POST /api/review/similar/apply` | 61.03 | Apply selected similar matches in one `batch_id` via `ApplyEdit`; reversible with `POST /api/review/batches/{id}/undo` |
| `GET /api/review/rules` | 61.03 | List learned `correction_rules` (filter by `scope`, `language`, `enabled`, `q`) |
| `POST /api/review/rules` | 61.03 | Create a correction rule |
| `PUT /api/review/rules/{id}` | 61.03 | Update a correction rule (`right_text`, `action`, `enabled`, `match_mode`) |
| `DELETE /api/review/rules/{id}` | 61.03 | Delete a correction rule |
| `GET /api/ml/models` | 61.08 | List registered `custom_models` with latest `eval_runs` metrics |
| `POST /api/ml/models` | 61.08 | Register a verified local custom model manifest |
| `POST /api/ml/models/{id}/activate` | 61.08 | Activate a custom model for `stt` or `embedding` with optional scoped re-run (`none`, `library`, `videos`) |
| `GET /api/ml/eval-runs` | 61.08 | List stored A/B evaluation runs and deltas |

## 7. CLI Surface (`maktaba-pipeline ml ...`)

| Command | Story | Purpose |
|---|---|---|
| `maktaba-pipeline ml eval-sample` | 61.04 | Deterministically sample a stratified 3–5 h held-out eval set across speakers/libraries and persist to `eval_sets` / `eval_items` |
| `maktaba-pipeline ml eval-asr` | 61.04 | Score any transcript set or ASR model against a verified eval set (strict & Arabic-normalized WER/CER, per-stratum breakdown) |
| `maktaba-pipeline ml export-asr` | 61.05 | Export 16 kHz mono clips + HF Parquet shards + `manifest.json` from human-verified and Whisper/Cohere agreement segments, asserting zero eval leakage |
| `maktaba-pipeline ml export-embedder` | 61.06 | Generate synthetic query→passage pairs (`ollama` / `gemini` / `openai-compat`) + hard negatives, export Parquet/JSONL + `manifest.json` |
| `maktaba-pipeline ml eval-embedder` | 61.06 | Score any embedding model on the held-out retrieval eval set (MRR@10, NDCG@10, Recall@5/10/20) |
| `maktaba-pipeline ml import-model` | 61.08 | Verify `maktaba-model.json` + SHA-256 of every file, install under `<MAKTABA_MODEL_CACHE_DIR>/custom/<slug>/`, register in `custom_models` |
| `maktaba-pipeline ml compare` | 61.08 | Run baseline vs candidate model on an eval set and persist side-by-side results in `eval_runs` |

## 8. Dataset & Artifact Contracts

### ASR Export Layout (Hugging Face `datasets`-compatible)

```
<export_dir>/
  manifest.json            # schema_version, created_at, sources, total_hours, splits,
                           # eval_set_ids_excluded, leakage_check_passed, file_sha256s
  dataset_info.json        # HF datasets feature metadata (audio 16 kHz mono + text + metadata)
  data/
    train-00000-of-0000N.parquet
    eval-00000-of-00001.parquet
  audio/                   # optional when --embed-audio=false (16 kHz mono FLAC/WAV)
    <video_id>_<seq>.flac
```

Each Parquet row carries: `id`, `audio` (`{bytes, path}` or relative path), `text`, `original_text`, `duration_sec`, `video_id`, `library_id`, `speaker_id`, `language`, `label_source` (`human_verified` | `whisper_cohere_agree` | `cohere_relabel`), `split` (`train` | `eval`).

### Embedder Export Layout

```
<export_dir>/
  manifest.json            # schema_version, provider, model, eval_set_ids_excluded, leakage_check_passed, file_sha256s
  train_triplets.parquet   # query, positive, negatives (list[str]), video_id, library_id, speaker_id
  eval/
    queries.jsonl          # {id, text}
    corpus.jsonl           # {id, text, video_id, segment_seq}
    qrels.tsv              # query_id \t corpus_id \t score
```

### Custom Model Manifest (`maktaba-model.json`)

```json
{
  "schema": 1,
  "slug": "whisper-turbo-ar-v1",
  "kind": "stt",
  "runtime": "ct2",
  "name": "Whisper Turbo Arabic v1",
  "base_model": "openai/whisper-large-v3-turbo",
  "dataset_manifest_sha256": "...",
  "eval_metrics": { "wer_norm": 0.082, "cer_norm": 0.031, "baseline_wer_norm": 0.134 },
  "files": [
    { "path": "config.json", "sha256": "...", "size": 2263 },
    { "path": "model.bin", "sha256": "...", "size": 1617884929 }
  ]
}
```

## 9. Stories & Delivery Phases

| Story | Phase | Summary |
|---|---|---|
| [61.01](story-61-01-ml-training-schema.md) | 1 | Data model & migration slot `0242`: `correction_rules`, `eval_sets`, `eval_items`, `custom_models`, `eval_runs` |
| [61.02](story-61-02-listen-correct-studio.md) | 1 | Listen-and-Correct Studio: 30 s segment clips, eval-set verification API, keyboard-first RTL web workbench |
| [61.03](story-61-03-similar-correction-rules.md) | 1 | Find Similar Everywhere (exact/folded/fuzzy/flags) with audio preview + batch apply/undo + scoped `correction_rules` in API, pipeline, and web |
| [61.04](story-61-04-eval-sampler-metrics.md) | 2 | Stratified held-out eval sampler (3–5 h) and Arabic-aware WER/CER scorer (`strict` & `arabic_normalized`) |
| [61.05](story-61-05-asr-dataset-export.md) | 2 | ASR training dataset exporter: human-verified + Whisper/Cohere agreement pseudo-labels, 16 kHz mono audio, HF Parquet + leakage proof |
| [61.06](story-61-06-embedder-dataset-eval.md) | 2 | Search-embedder dataset exporter (Ollama/Gemini/OpenAI-compat synthetic queries + hard negatives) & retrieval evaluator (MRR/NDCG/Recall) |
| [61.07](story-61-07-colab-notebooks.md) | 3 | Resumable Google Colab notebooks for Whisper large-v3 turbo (LoRA & full) and `multilingual-e5-small` with Drive checkpoints, eval, and CT2/MLX/ST export |
| [61.08](story-61-08-model-import-ab.md) | 3 | Custom model import with SHA-256 verification, `custom:<slug>` pipeline resolver, A/B eval comparison, and safe scoped STT switchover |
| [61.09](story-61-09-embedder-rollout.md) | 4 | Zero-drop custom search-embedder rollout via lazy `segment_embeddings_next` side table, dual-write indexing, per-video backfill coverage, and atomic cutover |

## 10. Acceptance Criteria

1. A home admin can open any eval set or video in the Listen-and-Correct Studio, play exact segment audio at 0.75×/1×/1.25× with physical keyboard shortcuts in Arabic layout, edit RTL text, save durable `transcript_edits`, undo, and mark segments verified.
2. After fixing a recurring term, the reviewer can search across active transcripts (exact, Arabic-folded, fuzzy, and open flags), audition audio clips per match, apply in one undoable batch, and save a scoped correction rule that applies to future transcripts.
3. `maktaba-pipeline ml eval-sample` produces a deterministic stratified eval set; `eval-asr` reports strict and Arabic-normalized WER/CER overall and per stratum.
4. `maktaba-pipeline ml export-asr` produces a valid HF `datasets` Parquet export with 16 kHz mono audio and fails closed if any eval-set video (or locked eval speaker) appears in training rows.
5. `maktaba-pipeline ml export-embedder` generates query→passage pairs with hard negatives using either local Ollama or an environment-supplied Gemini API key (never committed) and `eval-embedder` scores MRR@10, NDCG@10, and Recall@10.
6. Both Colab notebooks pass automated JSON/nbformat, Python AST syntax, and no-secrets checks in CI, resume from Drive checkpoints, evaluate against the held-out eval set, and emit `maktaba-model.json`.
7. `maktaba-pipeline ml import-model` rejects corrupted or mismatched SHA-256 files, installs valid models under `<MAKTABA_MODEL_CACHE_DIR>/custom/<slug>/`, `compare` records A/B deltas in `eval_runs`, and `stt/engine.py` + `search/semantic.py` resolve `custom:<slug>` without modifying `catalog.toml`.
