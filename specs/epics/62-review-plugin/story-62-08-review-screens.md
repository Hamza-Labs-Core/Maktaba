# Story 62.08 — Today's review pages as screens, at the same URLs

> Epic 62 · Phase 3 · Depends on: 62.02, 62.04, 62.07 · Needed by: 62.09, 62.11, 62.12, 62.13

## Why

Every review feature a user has today must work from the plugin's screens, at the same
URLs, with the same keys, before the hand-written pages go.

## Description

### 1. Host operations (the review handlers, moved)

The handlers of `api/internal/handlers/review/` become ops in
`api/internal/plugins/hostops/review/`, keeping their logic and tests:

| Op | From |
|---|---|
| `review.flags`, `review.flag` (with its soft lock), `review.summary` | `List` `review.go:211`, `Get` :341, `Summary` :717 |
| `clip.sign_flag`, `clip.sign_segment` | `Clip` `review.go:397`, `SegmentClip` `studio.go:52` |
| `review.resolve_flag` | `Resolve` `review.go:498` |
| `transcript.undo`, `transcript.undo_batch` | `UndoEdit` `review.go:646`, `UndoBatch` :678 |
| `review.eval_sets`, `review.eval_items`, `review.eval_verify`, `review.eval_undo` | `studio.go:137`, :389, :479, :654 |
| `review.similar_search` | `SearchSimilar` `similar.go:669` |
| `review.history` | `History` `routes.go:46` |
| `review.corrections_export` (answers a signed URL) | `ExportCorrections` `routes.go:743` |
| `review.library_settings` (get and put) | `routes.go:278`, :316 |
| `review.vocabulary_*` (list, add, edit, delete, import, export) | `routes.go:456-715` |

`/api/review/*` routes stay as thin aliases calling the same ops through the action door
(same role, scope and audit), until 62.13 plus one release.

Rules CRUD and eval-set lists become `statement` actions over the plugin's own queries.

### 2. Screens

| Screen | Path | Layout | Main blocks |
|---|---|---|---|
| `queue` | `/review` | workbench | filters (library, language, reason, status), queue, clip_player, transcript_line, word_picker, actions (accept, edit, name, dictionary, skip, apply to all, find similar) |
| `studio` | `/review/studio`, `/review/studio/:videoId` | workbench | queue of a video's segments, clip_player (up to 30 s), transcript_line, actions (save, verify, find similar) |
| `eval` | `/review/eval/:setId` | workbench | header (verified, pending, hours), filters, queue, clip_player, transcript_line, actions (verify, skip) |
| `eval-sets` | `/review/eval` | list | table of sets, form to build one (62.11) |
| `similar` | `/review/similar` | list | search form, table with per-row clip and checkboxes, actions (fix checked, fix all, save as rule), progress (62.09) |
| `rules` | `/review/rules` | list | table, form (wrong, right, scope, match mode, action, enabled) |
| `history` | `/review/history` | list | table of a video's edits with undo |
| `vocabulary` | `/review/vocabulary` | list | table, form, import and export buttons |
| `settings` | `/review/settings` | form | library picker and the `word_review` fields (enabled, backfill, sensitivity, budget per hour, reasons, note) |

The queue's keys are those of `web/src/pages/review/keys.ts`; the Studio's those of
`studioKeys.ts`; the help link stays `/help/word-review`.

### 3. Strings

The screens' strings are the current `review.*` keys' English and Arabic, moved into the
plugin's `i18n/` with the same words, so nothing a user reads changes.

## Acceptance criteria

- **Given** each test of `Review.test.tsx`, `Studio.test.tsx`, `Similar.test.tsx` and
  `Rules.test.tsx`, ported to the screens, **then** it passes against the screen.
- **Given** the URL `/review/eval/<ar-eval-v1 id>`, **then** the eval screen opens on its
  first pending clip, in Arabic, right to left, and Enter verifies it.
- **Given** a reviewer (62.03) with one library, **then** every screen shows only that
  library's rows, and the settings screen is not listed (its role is `admin`).
- Every `/review/*` URL of `web/src/serverRoutes.tsx:124-131` opens its screen.

## Test plan

- Go: the existing `api/internal/handlers/review/*_test.go` run against the ops; the alias
  routes pass `review_roles_test.go`.
- Web: ported page tests; the strings test checks every screen key in both languages.
- Playwright, English and Arabic: work the queue (accept, edit, undo), verify two eval clips,
  create and delete a rule, export corrections.
