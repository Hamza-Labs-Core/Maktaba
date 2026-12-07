# Epic 62 — Review & correct, Maktaba's own review plugin

> **Status:** spec (2026-12-06). **Source:** [`specs/epics/62-review-plugin/`](../../../specs/epics/62-review-plugin/README.md).
> **Anchors:** [Epic 54](epic-54-plugins.md) (trusted manifest, named statements, panels, lifecycle and purge) · [Epic 52](epic-52-transcript-word-review.md) (word flags, `transcript_edits`, the `/review` queue, the Remote apps' review) · [Epic 61](epic-61-speech-search-training.md) (Studio, Find Similar, correction rules, eval sets) · [Epic 51](epic-51-configurable-components.md) (the `review.words` component).

## Goal

Move transcript review and correction into the first-party plugin `tv.maktaba.review`, so one
switch turns the whole feature off and on without losing data, and give Maktaba's own plugins
two rights third-party plugins do not get: interactive screens declared as data, and a
declared inventory of the data they own with itemised deletion.

## Key decisions

| | |
|---|---|
| Screens are data | A first-party plugin declares screens (`screen@1`) from a fixed set of blocks: queue, clip player, editable transcript line with flagged words, word picker, forms, tables, buttons, progress. Maktaba's own app code draws them; no plugin code runs in an app. Third-party panels stay read-only |
| Actions on the server | Buttons call declared actions: a named statement, a Go host operation from a closed list, or a job of the plugin's own stage. One door checks sign-in, plugin on, role, input schema and library scope, and writes an `audit_log` row for every write |
| A review right | `user_rights` gives a user the `review` right; with `write` on a library they may review it without being an admin |
| Data inventory | Every table a first-party plugin owns is in exactly one declared category with a count, examples and a batched delete statement; the app previews exact counts, deletes in batches by a core job with progress, and records it |
| Removal never deletes | Turning a plugin off or removing it hides its screens and parks its jobs; data is deleted only from its Data page, item by item. `?purge=true` is refused for every plugin; third-party plugins get the same itemised view, with changes split into revertible and changed since |
| Nothing lost | No table is moved or rewritten; `ar-eval-v1` carries over byte for byte; `/review/*` URLs keep working; migrations are additive |
| Out of scope | The ML training CLI and `/api/ml/*`; TV and Player apps draw no screens |

## Stories

| # | Story | Phase |
|---|---|---|
| 62.01 | [Trusted manifest keys for screens and actions, and the screen@1 schema](../../../specs/epics/62-review-plugin/story-62-01-trusted-screens-manifest.md) | 1 |
| 62.02 | [Screens and actions API: host operations, authorisation and audit](../../../specs/epics/62-review-plugin/story-62-02-screens-actions-api.md) | 1 |
| 62.03 | [The review right](../../../specs/epics/62-review-plugin/story-62-03-reviewer-right.md) | 1 |
| 62.04 | [The web app draws screens](../../../specs/epics/62-review-plugin/story-62-04-web-screen-renderer.md) | 1 |
| 62.05 | [The declared data inventory](../../../specs/epics/62-review-plugin/story-62-05-data-inventory.md) | 2 |
| 62.06 | [The itemised view for every plugin; removal never deletes](../../../specs/epics/62-review-plugin/story-62-06-itemised-third-party.md) | 2 |
| 62.07 | [The tv.maktaba.review package; word_check moves into it](../../../specs/epics/62-review-plugin/story-62-07-review-plugin-package.md) | 3 |
| 62.08 | [Today's review pages as screens, at the same URLs](../../../specs/epics/62-review-plugin/story-62-08-review-screens.md) | 3 |
| 62.09 | [Fix runs: batched, undoable fixes across the library](../../../specs/epics/62-review-plugin/story-62-09-fix-runs.md) | 3 |
| 62.10 | [Correction rules as a stage on transcript.ready](../../../specs/epics/62-review-plugin/story-62-10-rules-stage.md) | 3 |
| 62.11 | [Build an eval set from a button](../../../specs/epics/62-review-plugin/story-62-11-eval-set-button.md) | 3 |
| 62.12 | [Off, removed, installed again; retiring the old pages](../../../specs/epics/62-review-plugin/story-62-12-lifecycle-rollout.md) | 3 |
| 62.13 | [The Remote apps draw the queue screen](../../../specs/epics/62-review-plugin/story-62-13-remote-apps.md) | 4 |
| 62.14 | [tv.maktaba.transcription declares its inventory](../../../specs/epics/62-review-plugin/story-62-14-transcription-inventory.md) | 4 |

## Where it will live (the developer view)

| Part | Where |
|---|---|
| Manifest and screen schemas | `shared/plugins/manifest.schema.json`, `shared/plugins/screen.schema.json`, `shared/plugins/pluginscreen/` |
| Screens, actions, host ops, inventory | `api/internal/plugins/screens/`, `actions/`, `hostops/`, `inventory/` |
| The plugin | `plugins/first-party/review/` |
| Web renderer and data page | `web/src/components/PluginScreen/`, `web/src/pages/Settings/PluginData.tsx` |
| Schema | one additive slot: `user_rights`, `review_fix_runs`, `plugin_data_deletions`, role `maktaba_fp_review` |
