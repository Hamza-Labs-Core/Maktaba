# Story 62.07 — The tv.maktaba.review package, and word_check moves into it

> Epic 62 · Phase 3 · Depends on: 62.01, 62.05, 54.26, 54.48 · Needed by: 62.08 to 62.12

## Why

Review needs one owner that the Components and Plugins pages can switch on and off. The
`review.words` component exists (`shared/components/catalog.toml:315-326`) but names no
plugin, and its stage `word_check` is a core stage
(`pipeline/src/maktaba_pipeline/engine/stages/registry.py:45`).

## Description

### 1. The folder `plugins/first-party/review/`

`manifest.toml` (README §8), `statements.toml`, `queries/*.sql`, `parity.toml`,
`i18n/en.json` and `i18n/ar.json` (the `review.*`, `vocabulary.*` and `wordReview.*`
strings of `web/src/i18n/*.json` that the screens use, moved under screen keys),
`ui/screens/*.json`, `actions/*.json`, `src/maktaba_fp_review/` and `tests/`, built into
the bundle by `tools/plugins/bundle.py`.

### 2. The word_check move (a wave, as 54.28 to 54.36)

- `word_check.py` and `maktaba_pipeline/word_review/` are imported by the plugin's
  `src/maktaba_fp_review/stages/word_check.py`; the core entry leaves `CORE_MODULES`.
- The stage keeps its exact name, so queued rows carry over; the edge
  `transcribe → word_check` in `plugins/first-party/transcription/manifest.toml:68` stays
  (cross-plugin edges by stage name, as today), and `shared/plugins/graph.golden.json` is
  unchanged except for the stage's owner.
- `review.words` gains `plugin = "tv.maktaba.review"` in both catalogs.
- Parity proof (54.26): `word_check` on the parity corpus writes the same `word_flags` before
  and after.

### 3. Data categories

`word_flags` (suspect words), `correction_rules`, `vocabulary` with `vocab_pairs`,
`eval_sets` with `eval_items` (one group per set, `also` none), `review_fix_runs`; each with
its count, examples, delete and its `what` and `on_delete` sentences, for example:

- suspect words, on delete: "The words stay in the transcripts as they are. Only the list of
  words to check goes. A recheck finds them again while Review & correct is on."
- vocabulary, on delete: "Transcription stops being primed with these words, and
  suggestions stop putting them first."
- an eval set, on delete: "Its clips' verified text goes with it. Corrections already made
  to the transcripts stay."

### 4. Role and grants

`maktaba_fp_review` from the epic's migration, with exactly `db.read` and `db.write`.

### 5. Existing homes

Per 54.48: a home whose `review.words` is on gets the plugin installed and on at upgrade; off
stays off (installed). No data is touched.

## Acceptance criteria

- **Given** an upgraded home with `review.words` on and 12 queued `word_check` jobs,
  **then** after the upgrade the plugin is on and the same 12 jobs run in its runner.
- **Given** the parity corpus, **then** the flags are identical before and after the move.
- **Given** the bundle, **then** `ValidateTrusted` accepts the manifest and every owned
  table is in one category.
- `GET /api/plugins/tv.maktaba.review/data` lists the five categories with counts.

## Test plan

- Parity: `plugins/first-party/review/parity.toml` cases run by the 54.26 harness.
- Python: the plugin's stage tests (moved from `pipeline/tests/word_review/`).
- Upgrade: a home fixture on the previous release with queued `word_check` jobs, upgraded in
  the update rehearsal; jobs run and `word_flags` grow.
