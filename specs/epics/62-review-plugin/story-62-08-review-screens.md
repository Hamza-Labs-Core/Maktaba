# Story 62.08 — Review host ops and screens at the same URLs; the core keeps its own routes

> Epic 62 · Phase 3 · Depends on: 62.02, 62.04, 62.07 · Needed by: 62.09, 62.11

## Why

Every review feature a user has today must work from the plugin's screens at the same URLs,
with the same keys, before the hand-written pages go. And the parts of review the rest of
Maktaba uses (the video page's word fix and its undo, a video's edit history, the segment
clip, language packs) must keep working with the plugin off.

## Description

### 1. Host ops (declared in the plugin's `host_ops` in this story)

The handlers of `api/internal/handlers/review/` move into
`api/internal/plugins/hostops/review/`, keeping their logic and tests:

| Op | From |
|---|---|
| `review.flags`, `review.flag` (soft lock), `review.summary` | `List` `review.go:211`, `Get` :341, `Summary` :717 |
| `review.flag_clip` | `Clip` `review.go:397` |
| `review.resolve_flag`, `review.skip_flag` | `Resolve` `review.go:498` |
| `review.similar_search` | `SearchSimilar` `similar.go:669` (unchanged caps: it is the interactive search) |
| `review.similar_apply` | `ApplySimilar` `similar.go:1116`: the `similar` screen's **Fix checked** (at most 500 checked matches, synchronous, one batch) |
| `review.eval_sets`, `review.eval_set_create`, `review.eval_items`, `review.eval_verify`, `review.eval_undo` | `ListEvalSets` `studio.go:137`, `CreateEvalSet` :190, `ListEvalItems` :389, `VerifyEvalItem` :479, `UndoEvalItem` :654 |
| `review.rules_list`, `review.rule_create`, `review.rule_update`, `review.rule_delete` | `rules.go:102`, :159, :194, :275, with `RuleBody.validate` (:48-94) and `FoldKey` (:177) |
| `review.library_settings_get`, `review.library_settings_put` | `routes.go:278`, :316 |
| `review.vocabulary_list`, `_add`, `_edit`, `_delete`, `_export` | `routes.go:456-715` |
| `review.vocabulary_import` | `routes.go:666`: takes an `upload_id` (62.02) instead of a body |
| `review.corrections_export` | `ExportCorrections` `routes.go:743`: answers a download URL (62.02) |

**Rules by role:** a reviewer who is not an admin may list and change only rules with
`scope = 'library'` for libraries they may write to; `global`, `channel` and `speaker` rules
are admin-only (a reviewer's list omits them, a write answers `403 plugin_action_library`).

**Core keeps** (exempt from `component_off`, as today, not plugin ops):
`POST /api/review/edits/{id}/undo` (used by `web/src/pages/VideoDetail.tsx:507`),
`POST /api/review/batches/{id}/undo`, `GET /api/videos/{id}/transcript/edits`,
`POST /api/videos/{id}/transcript/words` (`FixWord`),
`GET /api/videos/{id}/transcript/segments/{seq}/clip` (`SegmentClip`) and
`GET /api/language-packs`. The plugin's screens call them through thin host ops
(`transcript.undo`, `transcript.undo_batch`, `transcript.history`, `transcript.fix_word`,
`clip.segment`) so they are audited when used from a screen.

The other `/api/review/*` routes stay as aliases of the plugin's ops (same checks and audit)
for the Remote apps.

### 2. Screens

| Screen | Path | Main blocks |
|---|---|---|
| `queue` | `/review` | filters, queue, clip_player, transcript_line, word_picker, actions (accept, edit, name, dictionary, skip, apply to all, **Fix everywhere**) |
| `studio` | `/review/studio`, `/review/studio/:videoId` | queue of segments, clip_player (up to 30 s), transcript_line, actions (save, verify, **Fix everywhere**) |
| `eval` | `/review/eval/:setId` | header, filters, queue, clip_player, transcript_line, actions (verify, skip) |
| `similar` | `/review/similar` | search form, `lines` (per-row clip and checkbox), actions (**Fix checked**, **Fix everywhere**, save as rule) |
| `runs` | `/review/runs` | 62.09 |
| `rules` | `/review/rules` | table, form, **Apply to existing transcripts** (62.10) |
| `history` | `/review/history` | table of a video's edits with undo |
| `vocabulary` | `/review/vocabulary` | table, form, import (`file` field), export (download) |
| `settings` | `/review/settings` (admin) | library picker and the `word_review` fields |

Keys follow `keys.ts` and `studioKeys.ts`, plus `F` for Fix everywhere. Strings are the
current `review.*` keys' English and Arabic, moved into the plugin's `i18n/`.

### 3. When the plugin is off

The transcription page's summary link (`WordFlags.tsx:14`) is hidden (the summary answers
`plugin_off`); the video page's fix, undo and history keep working; its **Find similar** link
is hidden.

## Acceptance criteria

- The tests of `Review.test.tsx`, `Studio.test.tsx`, `Similar.test.tsx` and `Rules.test.tsx`,
  ported, pass against the screens.
- `/review/eval/<ar-eval-v1 id>` opens on its first pending clip, in Arabic, and Enter
  verifies it.
- A reviewer with one library sees only its rows and library-scoped rules; creating a global
  rule answers `403`.
- Vocabulary import of a 7 MiB CSV works through an upload; export downloads once.
- With the plugin off, the video page's fix and undo work and `/transcription` shows no
  review link.

## Test plan

- Go: the existing review handler tests run against the ops; the aliases pass
  `review_roles_test.go`; a router test that the core routes stay exempt.
- Web: ported page tests; Playwright in both languages (queue, eval, rules, vocabulary
  import and export).
