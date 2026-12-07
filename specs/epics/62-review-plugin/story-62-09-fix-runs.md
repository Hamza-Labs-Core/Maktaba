# Story 62.09 — Fix the same mistake across the library: batched, undoable fix runs

> Epic 62 · Phase 3 · Depends on: 62.07, 62.08 · Needed by: 62.10

## Why

`POST /api/review/similar/apply` applies at most 500 items per request
(`MaxApplySimilarItems`, `api/internal/handlers/review/similar.go:30`). A name misheard
throughout a library can occur tens of thousands of times. The fix must run as a queue job,
show its progress, survive a restart, and be undoable as one run.

## Description

### 1. A fix run

The `similar` screen's search stays synchronous (`review.similar_search`). Two actions start
a run:

- `similar.fix` with `selection: "ids"`: the checked matches (at most 5,000), any match mode.
- `similar.fix` with `selection: "all"`: every match of the query, minus `excluded`, allowed
  only for `exact` and `folded` modes (fuzzy matches must be checked one by one). The
  confirm dialog shows the number of matches, the number of videos and three examples.

The action inserts a `review_fix_runs` row (README §7) and enqueues `review_fix` (subject
`catalog`). An optional `create_rule` saves the rule with the run (`rule_id`).

### 2. The stage `review_fix`

In the plugin's runner. It re-runs the search page by page (so matches made after the
preview are included for `all`), and for each page of 200 matches applies the edits in one
transaction under the run's `batch_id` with monotonic `batch_seq` (slot 0243), skipping a
match whose text no longer matches (`skipped_stale`). It enqueues `subtitle_gen` and `index`
for the touched segments once per video, as `followUps` does
(`api/internal/transcript/edit.go:179`). Progress is `job.progress` with
`done_units`/`total_units`; the run row's counts are updated per page, so a restart resumes
after the last committed page.

### 3. Undo

`similar.undo_run` enqueues `review_fix_undo`, which undoes the run's `batch_id` in reverse
`batch_seq` order in pages of 200 (the logic of `UndoBatch`, `edit.go:315`), skipping an edit
someone changed after. The run goes `undoing` then `undone`.

### 4. One edit logic, two languages

The runner applies edits with `maktaba_pipeline.transcript.edits` (the code the rules'
`auto_apply` uses). A golden set `shared/testdata/transcript-edits/*.json` (span, before,
after, `word_data` before and after, Arabic and English) must give identical results through
Go `transcript.ApplyEdit` (`edit.go:197`) and the Python apply.

### 5. Off and removed

A run in progress when the plugin goes off stops after its current page and waits parked;
it resumes when the plugin is on again.

## Acceptance criteria

- **Given** a folded query with 12,000 matches in 900 videos, **when** the user fixes all,
  **then** one run applies them in 60 pages, the progress block moves, and every edit has
  the run's `batch_id`.
- **Given** the runner killed after page 20, **then** the job resumes at page 21 and no
  match is edited twice.
- **Given** the run undone, **then** every edit is undone except those changed since, which
  are counted and listed.
- **Given** `selection: "all"` with `fuzzy`, **then** `422 plugin_action_invalid`.
- The golden edit cases pass in Go and Python.

## Test plan

- Python: `review_fix` and `review_fix_undo` with pages, stale matches, crash and resume,
  park and resume.
- Go and Python: the golden edit set.
- Playwright: fix all on the demo library's fixture word, watch progress, undo the run.
