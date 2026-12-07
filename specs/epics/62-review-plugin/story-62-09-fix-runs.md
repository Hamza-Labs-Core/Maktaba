# Story 62.09 — Fix everywhere: from one corrected line to a library-wide, undoable run, and future transcripts

> Epic 62 · Phase 3 · Slot 0248 · Depends on: 62.02, 62.04, 62.07, 62.08 · Needed by: 62.10, 62.11

## Why

This is the plugin's purpose: a user corrects a mistake once, and Maktaba fixes it in every
similar line in the library and in transcripts not yet made. Today a fix is one edit. Find
Similar searches at most 500 candidate videos (`maxSimilarVideos`,
`api/internal/handlers/review/similar.go:33-35`) and applies at most 500 items a request
(`similar.go:30`). A rule is created on a separate page. The search and apply logic is Go
only (`FindSpans` and the Arabic variants, `similar.go:131-302`; `ApplyEdit` and
`UndoBatch`, `api/internal/transcript/edit.go:197`, :315). The queue keeps one live job per
subject and stage, and a second enqueue coalesces into it
(`shared/db/migrations/0088_processing_jobs_subjects.sql:230-232`,
`api/internal/handlers/queues/enqueue.go:166-167`).

## Catalog

- `review.words` lists `stages = ["word_check", "review_fix"]` in both catalogs
  (`shared/components/catalog.toml` and its pipeline mirror). A component's `stages` list is
  what gates, parks and catches up a first-party plugin's stages (`stages.py:87-98`,
  `218-232`; `component_catchup.py:10`), so without it `review_fix` would keep running with
  the plugin off and its `catchup` statement would never be reached.
- **Given** review is turned off, **then** a waiting fix run's job is parked
  (`component_off`), and **when** it is turned on again, `component_catchup` queues
  `review_fix` for each library with an unfinished run.

## Description

### 1. The flow (README §8.2)

Correct a line → **Fix everywhere** (`F`, on `transcript_line` in `queue`, `studio` and
`similar`) → preview → start → the `runs` screen → the corrected lines → undo.

### 2. Actions and ops

- `fix.preview` → `review.fix_preview {before, after, match_mode, libraries?}`: counts
  matches per library with `FindSpans` over the best-scoring 2,000 BM25 videos, for up to
  3 s. `complete` is false when there may be more, and
  the run itself has no cap; answers `{per_library: [{library_id, matches, videos, complete}],
  examples[3]}`. A reviewer's `libraries` must be within their scope; an admin may pass
  several, or none for all.
- `fix.start` → `review.fix_start {before, after, match_mode, libraries, source_edit?,
  future: {on, scope: "library"|"global"}}`. A reviewer must name exactly the library of the
  line, stored as `library_id`, and checked again by the op. `global` is admin-only.
  `fuzzy` is refused (`422`). It inserts one `review_fix_runs` row per library under one
  `group_id`, in state `queued`, with a new `batch_id` each, and enqueues `review_fix` for
  each library in the same transaction. With `future.on`, it creates a `correction_rules`
  row, `auto_apply` for `exact` and `suggest` for `folded` (`rules.go:91`). It answers
  `{group_id, runs, rule_id?}` and `undo_args {group_id}`; the action's `undo` is
  `fix.undo_run`.
- `fix.undo_run` → `review.fix_undo {run_id | group_id}`: a `done`, `failed` or `cancelled`
  run goes to `undo_queued`; a `queued` run is simply `cancelled`; a running one is cancelled
  after its page and then undone. The rule the run made is disabled in the same transaction.
- `runs.list`, `runs.get` (session-scoped statements over `review_fix_runs`), `fix.cancel`.

### 3. The stage `review_fix` (subject `library`)

As README §8.3. The Python body drains the library's runs one at a time and calls
`trusted/hostop` with `review.fix_page` or `review.undo_page` (runner-marked ops) until each
op answers `done`. It writes `job.progress` (`done_units = videos_done`,
`total_units = videos_total`) and checks for park and cancel between pages.

**Listing first.** While the run is not `listed`, each `review.fix_page` call adds one
batch of up to 5,000 video ids to `review_fix_run_videos` (primary key
`(run_id, video_id)`, so a repeated batch inserts nothing new). Both passes are keyset by
video id, and the cursor is the last id listed:

1. the docs that match, with BM25 as a filter and the video id as the order:
   `WHERE d.library_id = $1 AND (d.language = $2 OR d.language IS NULL) AND
   v.deleted_at IS NULL AND d.video_id > $3 AND <score> < 0 ORDER BY d.video_id LIMIT 5000`,
   where `<score>` is `lookupSimilarVideoIDs`'s expression and test (`similar.go:477`,
   :494). Each doc is scored once over the whole listing, and no batch rescans the ones
   before it;
2. then the videos with an active transcript and no search doc (`similar.go:443-447`),
   keyset by video id, since BM25 cannot see them.

Then it sets `listed` and `videos_total`. A catch-up run (62.10) lists only videos whose
active transcript is marked `rules_skipped`, inside the rule's scope.

**Pages.** Once listed, each call takes the next 50 rows of `review_fix_run_videos` with
`video_id > cursor`, served by the primary key. It finds spans with `FindSpans` and applies
them with `ApplyEdit` under the run's `batch_id` and the next `batch_seq`, with per-item
savepoints (`skipped_stale`). It enqueues `subtitle_gen` and `index` for the touched
segments once per video, then moves `cursor` and the counts, all in one transaction.

`review.undo_page` undoes 200 edits a page in reverse `batch_seq`, counting `undo_skipped`.

**Placement.** `review_fix` has `placement = "home"`, as
`plugins/first-party/plex/manifest.toml:39` does, because only the home's plugin API serves
`trusted/hostop`, as only it serves `trusted/service`
(`api/internal/plugins/routes_service.go:12-14`).

**Draining.** The drainer takes the library's oldest waiting run without a row lock: one
live job per library already serialises drainers, and SQLite has no `SKIP LOCKED`.

`trusted/hostop` (`api/internal/plugins/routes_hostop.go`, beside `routes_service.go`)
accepts only runner-marked ops listed in the plugin's `host_ops`, from that plugin's job
token. The op checks that the run's `library_id` is the job's subject.

**No lost wake-ups.** `fix.start` enqueues `review_fix` for the library in the same
transaction as the run row. If that library's job is already claimed or running, the enqueue
sets `rerun_requested` and the engine inserts one follow-up job when the run ends
(`pipeline/src/maktaba_pipeline/engine/enqueue.py:19`,
`shared/db/migrations/0088_processing_jobs_subjects.sql:423-432`). The drainer still checks
once more before it returns. There is no schedule: `every_minutes_rule` serves only
`catalog` stages (`engine/reconcile.py:363`). When `review.words` opens again,
`component_catchup` runs the stage's `catchup` statement `review/fix_catchup_libraries`
(added here: the libraries with a run in `queued`, `running`, `undo_queued` or `undoing`)
and enqueues the stage for each (62.11), because an enqueue while it was off made no job.

**Postgres only.** The search is Postgres-only (README §8.5), so `similar`, `runs` and the
actions `fix.preview`, `fix.start`, `fix.undo_run`, `fix.cancel` carry `db = "postgres"`.
On SQLite they are not listed or drawn, and the actions answer
`409 plugin_action_needs_postgres`.

### 4. The `runs` screen (`/review/runs`, role reviewer)

A table of runs, newest first. Each row shows the before and after text, library, mode,
state (Waiting, Running, Done, Undoing, Undone, Failed, Cancelled), videos done of total,
applied, skipped, who and when. It has a `progress` block for the selected run and the
buttons **Show lines** (to `similar` filtered to the after-text in that library, so the
corrected lines and their clips are visible), **Undo run**, **Undo all in group** and
**Cancel**. Progress comes from `job.progress` events, which carry the library and pass the
`/ws/jobs` filter (`api/internal/handlers/queues/stream.go:54-57`, :96-100) for anyone who
may see it. While no event arrives, the screen reads the run row every 5 s.

### 5. Slot 0248

`0248_fp_roles_review_fix.sql`, because `roles.py check` reads the newest
`NNNN_fp_roles*.sql` (`tools/plugins/roles.py:198-247`). It makes, in this order:
`review_fix_runs` and `review_fix_run_videos` with their indexes (README §7), the partial
index on `transcripts` for `rules_skipped`, and the `job_stages` row; then the whole
`python3 tools/plugins/roles.py sql` body, which now grants `maktaba_fp_review` the two
tables. The grants come after the tables they name. The `.sqlite.sql` twin makes the tables
and the row only.

The plugin's manifest gains both tables in `db.write` and `owns`, and the data category
**fix runs** (`review_fix_run_videos`, then `review_fix_runs`). Deleting it does not undo
the fixes, and a run that is neither finished nor undone is not deletable.

## Acceptance criteria

- **Given** a reviewer with `write` on A correcting "تيميه" to "تيمية" in the queue,
  **when** they press F, **then** the preview shows A's count only. **When** they start with
  **Also fix future transcripts** in `exact` mode, **then** a run is queued for A and an
  `auto_apply` rule scoped to A exists.
- **Given** `folded` mode with the switch on, **then** the rule is `suggest`, and the dialog
  said so before starting.
- **Given** 12,000 matches in 900 videos, **then** the run applies them in pages with no
  cap, progress moves on the runs screen for the reviewer, and every edit carries the run's
  `batch_id`.
- **Given** the runner killed mid-run, **then** it resumes at `cursor` and no match is edited
  twice.
- **Given** a run started while the library's drainer is finishing, **then** the follow-up
  job runs it, with no schedule involved.
- **Given** a SQLite home, **then** `/api/plugin-screens` lists neither `similar` nor
  `runs`, the queue's lines have no **Fix everywhere** button, and `fix.start` answers
  `409 plugin_action_needs_postgres`.
- **Given** a joined machine serving the `light` runner group, **then** `review_fix` jobs
  still run on the home.
- **Given** **Undo run**, **then** every edit is undone except those changed since (counted),
  and the run's rule is disabled.
- **Given** two runs started in A within a second, **then** the second shows Waiting and runs
  after the first.
- **Given** a reviewer naming library B for a run, **then** `403 plugin_action_library`.

## Test plan

- Go: `review.fix_preview`, `fix_start`, `fix_page`, `undo_page` on Postgres (with a 1,000
  video fixture, listing batches of 300 and pages of 7 to exercise both, with docs and
  without); a listing interrupted mid-way resumes without duplicates; on SQLite, the
  screens and actions hidden and refused;
  `EXPLAIN` of a page shows a primary-key range scan of `review_fix_run_videos`; the
  `trusted/hostop` route's refusals, including a call from a joined machine.
- Python: the drain loop, park and resume, cancel, crash and resume, and the follow-up job
  when a run is started while the drainer runs (`rerun_requested`).
- Playwright, English and Arabic, keyboard only: correct, Fix everywhere, watch Runs to Done,
  Show lines, Undo run.
