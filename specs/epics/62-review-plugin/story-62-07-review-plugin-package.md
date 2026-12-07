# Story 62.07 — The tv.maktaba.review package, and word_check moves into it

> Epic 62 · Phase 3 · Slot 0247 · Depends on: 62.01, 62.05, 54.26, 54.48 · Needed by: 62.08, 62.09, 62.10, 62.11

## Why

Review needs one owner that the Components and Plugins pages switch on and off. The
`review.words` component exists (`shared/components/catalog.toml:315-326`) but names no
plugin, and its stage `word_check` is a core stage
(`pipeline/src/maktaba_pipeline/engine/stages/registry.py:45`).

## Description

### 1. The folder `plugins/first-party/review/`

`manifest.toml` (README §8.4), `statements.toml`, `queries/*.sql`, `parity.toml`,
`i18n/en.json` and `i18n/ar.json`, `src/maktaba_fp_review/`, `tests/`, built by
`tools/plugins/bundle.py`. Screens, actions and host ops come in 62.08 and 62.09.

### 2. The word_check move (a wave, as 54.28 to 54.36)

- `word_check.py` and `maktaba_pipeline/word_review/` are imported by
  `src/maktaba_fp_review/stages/word_check.py`; the core entry leaves `CORE_MODULES`.
- The stage keeps its name, so queued rows carry over. The edge
  `second_listen → word_check` in `plugins/first-party/transcription/manifest.toml:68`
  stays (cross-plugin edges by stage name); `shared/plugins/graph.golden.json` changes only
  the stage's owner.
- `db.read` includes `processing_done_subjects`, which the backfill reads
  (`word_check.py:277`).
- `review.words` gains `plugin = "tv.maktaba.review"` in both catalogs.
- Parity (54.26): `word_check` writes the same `word_flags` before and after.

### 3. Data categories

From README §8.4, except fix runs, whose tables arrive with slot 0248 in 62.09. Each has its estimate tables, count, examples, ordered deletes, and its
`what` and `on_delete` sentences, for example:

- suspect words: "The words stay in the transcripts as they are. Only the list of words to
  check goes. A recheck finds them again while Review & correct is on." The dialog offers
  **Delete and stop checking**, which also turns the plugin off, next to **Delete** (decided).
- vocabulary (`vocab_pairs`, then `vocabulary`): "Transcription stops being primed with these
  words, and suggestions stop putting them first."
- an eval set (`eval_items`, `eval_runs`, then `eval_sets`): "Its clips' verified text and the
  model comparisons run on it go with it. Corrections already made to the transcripts stay."

`eval_runs` is in `owns` because it cannot outlive its set (the cascade check, 62.05); the ML
CLI keeps writing it and is not part of the plugin.

### 4. Slot 0247 and scope

`0247_fp_roles.sql` is the whole output of `python3 tools/plugins/roles.py sql` with the
review manifest in `plugins/first-party/`: every first-party role, `maktaba_fp_review` among
them with exactly its `db.read` and `db.write`. `roles.py check` reads only the newest
`NNNN_fp_roles*.sql` and requires the full body in it (`tools/plugins/roles.py:198-247`), so
a file with only the new role would fail CI. Its `.sqlite.sql` twin is `SELECT 1`, as
`0244_fp_roles.sqlite.sql`. The `scope_tables.toml` entries of 62.02 cover its tables.

### 5. Existing homes

Per 54.48: where `review.words` is on, the plugin is installed and on at upgrade; off stays
off (installed). No data is touched.

## Acceptance criteria

- **Given** an upgraded home with `review.words` on and 12 queued `word_check` jobs,
  **then** the plugin is on and the same 12 jobs run in its runner.
- **Given** the parity corpus, **then** identical flags before and after the move.
- **Given** the bundle, **then** `ValidateTrusted` accepts it and the CI database checks pass
  for every category.
- `GET /api/plugins/tv.maktaba.review/data` lists four categories (suspect words, correction
  rules, vocabulary, eval sets) and the action records; fix runs join in 62.09 with their
  tables.

## Test plan

- Parity cases in `plugins/first-party/review/parity.toml`; the stage tests moved from
  `pipeline/tests/word_review/`; an upgrade rehearsal with queued `word_check` jobs.
