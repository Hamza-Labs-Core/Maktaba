# Epic 62 — Review & correct, Maktaba's own review plugin

> **Status:** spec (2026-12-07, revised after review). **Source:** [`specs/epics/62-review-plugin/`](../../../specs/epics/62-review-plugin/README.md).
> **Anchors:** [Epic 54](epic-54-plugins.md) (trusted manifest, named statements, panels, lifecycle and purge) · [Epic 52](epic-52-transcript-word-review.md) (word flags, `transcript_edits`, the `/review` queue) · [Epic 61](epic-61-speech-search-training.md) (Studio, Find Similar, correction rules, eval sets) · [Epic 51](epic-51-configurable-components.md) (the `review.words` component).

## Goal

A user corrects a transcription mistake once and Maktaba fixes it everywhere: in that line,
across every similar line in the library as an undoable queued run, and in future
transcripts. The feature moves into the first-party plugin `tv.maktaba.review`, with one
switch that turns it off and on without losing data. Maktaba's own plugins gain two rights
third-party plugins do not get: interactive screens declared as data, and a declared
inventory of their data with itemised deletion.

## Key decisions

| | |
|---|---|
| The core flow | Correct a line → **Fix everywhere** → preview counts → a fix run per library (queued, Waiting while another runs) → the **Runs** screen with progress → the corrected lines → undo the run; **Also fix future transcripts** makes an `auto_apply` rule for exact runs, a `suggest` rule for folded ones |
| Fix runs | A plugin stage per library, placed on the home, drains `review_fix_runs` rows and calls Go host ops through `trusted/hostop`: it lists the matching videos once into `review_fix_run_videos`, then works through them 50 at a time with `FindSpans` and `ApplyEdit`, with no 500-video cap and a cursor to resume from |
| Screens are data | `screen@1` blocks drawn by Maktaba's own apps (the web first); buttons call declared statements or Go host ops through one door that checks role, input and library scope and audits every write |
| A review right | `user_rights`; a reviewer works only in libraries they may write to, and only on library-scoped rules |
| Data inventory | Each owned table is in one category with estimated sizes, an exact preview run as a job, and ordered, paged deletes checked against cascading foreign keys; the plugin's action records are deletable, and each deletion is itself recorded |
| Removal never deletes | Both purge routes answer `409 plugin_delete_itemised`; third-party plugins get the same itemised view |
| Core keeps working | The video page's word fix, its undo and history, the segment clip and language packs stay in the core with the plugin off |
| Deferred | Building an eval set from a form, the Remote apps drawing screens, the transcription plugin's inventory, and moving rules into a stage (they stay in the commit, gated on review) |

## Stories

| # | Story | Phase |
|---|---|---|
| 62.01 | [Trusted manifest keys for screens, actions and data, and the screen@1 schema](../../../specs/epics/62-review-plugin/story-62-01-trusted-screens-manifest.md) | 1 |
| 62.02 | [Screens and actions API: host operations, scopes, uploads, downloads and audit](../../../specs/epics/62-review-plugin/story-62-02-screens-actions-api.md) | 1 |
| 62.03 | [The review right](../../../specs/epics/62-review-plugin/story-62-03-reviewer-right.md) | 1 |
| 62.04 | [The web app draws screens](../../../specs/epics/62-review-plugin/story-62-04-web-screen-renderer.md) | 1 |
| 62.05 | [The declared data inventory](../../../specs/epics/62-review-plugin/story-62-05-data-inventory.md) | 2 |
| 62.06 | [The itemised view for every plugin; no route deletes on removal](../../../specs/epics/62-review-plugin/story-62-06-itemised-third-party.md) | 2 |
| 62.07 | [The tv.maktaba.review package; word_check moves into it](../../../specs/epics/62-review-plugin/story-62-07-review-plugin-package.md) | 3 |
| 62.08 | [Review host ops and screens at the same URLs](../../../specs/epics/62-review-plugin/story-62-08-review-screens.md) | 3 |
| 62.09 | [Fix everywhere: library-wide, undoable runs and future transcripts](../../../specs/epics/62-review-plugin/story-62-09-fix-runs.md) | 3 |
| 62.10 | [Rules stay in the transcript commit, gated on review](../../../specs/epics/62-review-plugin/story-62-10-rules-gated.md) | 3 |
| 62.11 | [Off, removed, installed again; retiring the old pages](../../../specs/epics/62-review-plugin/story-62-11-lifecycle-rollout.md) | 3 |

## Where it will live (the developer view)

| Part | Where |
|---|---|
| Manifest and screen schemas | `shared/plugins/manifest.schema.json`, `shared/plugins/screen.schema.json`, `shared/plugins/screen-routes.json`, `shared/plugins/pluginscreen/` |
| Screens, actions, host ops, inventory | `api/internal/plugins/screens/`, `actions/`, `hostops/`, `inventory/`, `routes_hostop.go` |
| The plugin | `plugins/first-party/review/` |
| Web renderer and data page | `web/src/components/PluginScreen/`, `web/src/pages/Settings/PluginData.tsx` |
| Schema | slots 0245 `user_rights`, 0246 `plugin_data_deletions` and the audit grant, 0247 role `maktaba_fp_review`, 0248 `review_fix_runs` and `review_fix_run_videos` |
