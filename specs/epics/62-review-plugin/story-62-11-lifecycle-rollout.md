# Story 62.11 — Off, removed, installed again; retiring the old pages

> Epic 62 · Phase 3 · Depends on: 62.06, 62.08, 62.09, 62.10

## Why

Turning the plugin off or removing it must hide its screens and park its jobs while every
review row stays, and the core's own transcript fixes must keep working; installing it again
resumes. Today the whole `/api/review/` prefix ignores the component
(`api/internal/router/components_routes.go:99-101`) and only `word_check` stops.

## Description

### 1. Off and removed

- Off (`POST /api/plugins/tv.maktaba.review/disable`) or removed (`DELETE …`, which already
  parks Maktaba's plugins: `removePublished`, `api/internal/handlers/plugins/admin.go:550-582`).
- `/api/plugin-screens` drops the plugin's screens.
- Its actions and its `/api/review/*` aliases answer `409 plugin_off`. The exemption at
  `components_routes.go:99-101` narrows to the core routes of 62.08 and
  `/api/language-packs`.
- `word_check` and `review_fix` jobs stay pending with `component_off:review.words`
  (`pipeline/src/maktaba_pipeline/components/stages.py:218,232`). A running fix run stops
  after its page.
- Rules stop applying (62.10).
- The Remote apps hide their review entry; they already do when the summary call fails
  (`apps/apple/Remote/AttentionView.swift:12-13`,
  `apps/android/remote/.../RemoteHome.kt:108`).
- The transcription page's link and the video page's **Find similar** hide. The video page's
  fix, undo and history keep working.
- Nothing is deleted, and the data page stays reachable (62.05).

### 2. Installed again

`POST /api/plugins/tv.maktaba.review/install` (`installFromRelease`) then enable: the screens
return and the parked jobs run. An enqueue made while the stage was switched off made no job
(`skipped_component_off`, `pipeline/src/maktaba_pipeline/engine/enqueue.py`). So the plugin's
enable hook (in `Lifecycle.Written`, `api/internal/plugins/lifecycle.go:345-370`) enqueues
`review_fix` for every library with a run in `queued`, `running`, `undo_queued` or `undoing`,
and those runs resume at their `cursor`. The review data is the same, and the runs screen
offers the rules catch-up for transcripts marked `rules_skipped` (62.10).

### 3. Retiring the old pages

After one release with both paths (README §5.5) and the end-to-end tests passing in both
languages:

- remove `web/src/pages/review/Review.tsx`, `Studio.tsx`, `Similar.tsx`, `Rules.tsx`,
  `History.tsx`, `Vocabulary.tsx`, `WordReviewSettings.tsx` (and its embed at
  `web/src/pages/Admin/LibraryAdmin.tsx:338`, replaced by a link), and their routes at
  `web/src/serverRoutes.tsx:124-131`;
- `LanguagePacks.tsx` moves to Settings → Components, with a redirect from
  `/review/languages`;
- the `nav.review` entry (`AppShell.tsx:143`) gives way to the plugin's nav;
- the `/review` entries in `screen-routes.json`'s `replaces_core` stay, so old bookmarks keep
  working.

### 4. Docs and portal

- `docs/developers/plugins/first-party.md` gains "Screens and actions" and "Data inventory".
- `queue-and-api.md`'s Panels section says screens are first-party only.
- Help's `/help/word-review` says where review lives and how to turn it off.
- maktaba.dev's Plugins section follows.

All of it in English and Arabic.

## Acceptance criteria

- **Given** the plugin on with open flags, a running fix run and 10 queued `word_check` jobs,
  **when** it is removed:
  - the screens and nav are gone, and `/review` shows "Review & correct is off" to an admin;
  - actions answer `409 plugin_off`, and the jobs wait;
  - row counts of every owned table are unchanged;
  - the video page's word fix and its undo still work.
- **When** it is installed again and turned on, **then** the jobs run, the fix run finishes
  from its cursor, and the queue shows the same flags.
- After step 3, every old `/review/*` URL opens its screen.

## Test plan

- Playwright: the off, removed and installed-again walk in English and Arabic, including the
  video page's fix while off.
- Go: router test that the plugin's routes answer `plugin_off` and the core routes do not.
- Update rehearsal: upgrade a home with review data, remove and reinstall, compare table
  checksums (`ar-eval-v1` included).
