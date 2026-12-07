# Story 62.12 — Off, removed, installed again; retiring the old pages

> Epic 62 · Phase 3 · Depends on: 62.06, 62.08 to 62.11

## Why

Turning the plugin off or removing it must hide its screens and park its jobs while every
review row stays; installing it again resumes. Today the routes ignore the component
(`api/internal/router/components_routes.go:99-101`) and only `word_check` stops.

## Description

### 1. Off and removed

- Off (`POST /api/plugins/tv.maktaba.review/disable`) or removed (`DELETE …`, which for
  Maktaba's plugins already parks: `removePublished`,
  `api/internal/handlers/plugins/admin.go:550-582`): `/api/plugin-screens` drops its screens;
  its actions and the `/api/review/*` aliases answer `409 plugin_off`; the exemption at
  `components_routes.go:99-101` is removed; `word_check`, `review_rules`, `review_fix`,
  `review_fix_undo` and `review_eval_sample` jobs stay pending with
  `component_off:review.words` (`pipeline/src/maktaba_pipeline/components/stages.py:218,232`).
- The Remote apps hide their review entry, as they already do when the summary call fails
  (`apps/apple/Remote/AttentionView.swift:12-13`, `apps/android/remote/.../RemoteHome.kt:108`).
- The video page hides "Find similar" links into the plugin.
- Nothing is deleted. The plugin's data page stays reachable (62.05).

### 2. Installed again

`POST /api/plugins/tv.maktaba.review/install` (`installFromRelease`) then enable: screens
return, parked jobs run, fix runs resume after their last page, the review data is the same.

### 3. Retiring the old pages

After 62.08's end-to-end tests pass in both languages for one release with both paths
available, remove `web/src/pages/review/Review.tsx`, `Studio.tsx`, `Similar.tsx`,
`Rules.tsx`, `History.tsx`, `Vocabulary.tsx`, `WordReviewSettings.tsx` (and its embed at
`web/src/pages/Admin/LibraryAdmin.tsx:338`, replaced by a link), and their routes at
`web/src/serverRoutes.tsx:124-131`. `LanguagePacks.tsx` moves to Settings → Components
with a redirect from `/review/languages`. The `nav.review` entry (`AppShell.tsx:143`) is
replaced by the plugin's nav.

### 4. Docs and portal

`docs/developers/plugins/first-party.md` gains "Screens and actions" and "Data inventory"
sections, `queue-and-api.md`'s Panels section says screens are first-party only, Help's
`/help/word-review` says where review lives and how to turn it off, maktaba.dev's Plugins
section follows, all in English and Arabic.

## Acceptance criteria

- **Given** the plugin on with open flags, a running fix run and 10 queued `word_check` jobs,
  **when** it is removed, **then** the nav entry and screens are gone, `/review` shows "Review
  & correct is off" to an admin, actions answer `409 plugin_off`, the jobs wait, and row
  counts of every owned table are unchanged.
- **When** it is installed again and turned on, **then** the jobs run, the fix run finishes
  from where it stopped, and the queue shows the same flags.
- After step 3, no file under `web/src/pages/review/` remains but the help-linked tests'
  fixtures, and every old URL opens its screen.

## Test plan

- Playwright: the off, removed and installed-again walk, in English and Arabic.
- Go: router test that `/api/review/*` answers `plugin_off` with the component off.
- Update rehearsal: upgrade a home with review data, remove and reinstall the plugin, compare
  table checksums.
