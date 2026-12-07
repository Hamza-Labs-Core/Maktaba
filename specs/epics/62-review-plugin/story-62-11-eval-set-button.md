# Story 62.11 — Build an eval set from a button; existing sets carry over

> Epic 62 · Phase 3 · Depends on: 62.07, 62.08

## Why

An eval set is built today only from the command line:
`maktaba-pipeline ml eval-sample --persist` (`pipeline/src/maktaba_pipeline/ml/cli.py:28-60`,
`persist_eval_set` at `pipeline/src/maktaba_pipeline/ml/eval_sample.py:619`). An existing
home already holds `ar-eval-v1` with 2,909 pending clips, which must stay exactly as it is.

## Description

### 1. The screen `eval-sets` (`/review/eval`)

A table of sets (name, kind, language, status, pending, verified, skipped, hours) with
**Open** (the `eval` screen) and a form **Build an eval set** with the CLI's options and
defaults: name (required, unique), hours (4), language (`ar`), seed (42), shortest and
longest clip, highest no-speech share, largest share per stratum, most segments per video,
speakers held out (switch). The form's notice says the set is sampled from transcripts
that already exist and that building one changes no transcript.

### 2. The action and stage

`eval.build` (kind `job`, role `admin`, subject `catalog`) enqueues `review_eval_sample`,
which calls the same sampling and `persist_eval_set` as the CLI, with progress per stage of
the sampling. A name that exists is refused before enqueueing (`409`, "A set named … exists").
The CLI keeps working and is unchanged; it is not part of the plugin.

### 3. Carry-over

No migration touches `eval_sets` or `eval_items`. The plugin reads them as they are; the
inventory lists each set as a group. Freezing (`status = 'frozen'`) is an action on the set's
row, and a frozen set asks for its name to be typed before deletion (62.05).

## Acceptance criteria

- **Given** a home holding `ar-eval-v1` with 2,909 pending items, **when** it upgrades and the
  plugin is turned off and on, **then** a checksum of every `eval_sets` and `eval_items` row
  is unchanged and the eval screen shows 2,909 pending.
- **Given** the form with name `ar-eval-v2` and 0.1 hours on the demo library, **then** a job
  runs, the set appears with `pending` items, and the CLI's `--name ar-eval-v2` with the same
  seed would select the same items.
- **Given** the name `ar-eval-v1`, **then** the form says the name exists and nothing is
  queued.
- A reviewer who is not an admin sees the sets and verifies items but has no Build form.

## Test plan

- Python: `review_eval_sample` equals the CLI's output for the same arguments (same item
  ids).
- Upgrade rehearsal: a fixture with a 2,909-item pending set, checksummed before and after.
- Web: the form's validation in both languages.
