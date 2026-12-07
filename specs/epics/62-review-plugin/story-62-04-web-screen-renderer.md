# Story 62.04 — The web app draws screens: blocks, routes, navigation, language, keys and accessibility

> Epic 62 · Phase 1 · Depends on: 62.01, 62.02 · Needed by: 62.08

## Why

The review pages are fast, keyboard-first and right-to-left correct today
(`web/src/pages/review/keys.ts`, `studioKeys.ts`, `ClipPlayer.tsx`, `WordPanel.tsx`). Drawing
them from data must keep all of that. The blocks are those components, made generic, so the
quality moves with them.

## Description

### 1. Components (`web/src/components/PluginScreen/`)

- `PluginScreen.tsx`: loads the document, resolves `sources` through
  `POST /api/plugins/{id}/actions/{name}`, keeps selection, checked rows, filter values,
  field values and the undo stack, and lays out the blocks for the screen's `layout`.
- One component per block (README §5.2). `clip_player` is `ClipPlayer.tsx` moved;
  `word_picker` and `transcript_line` come from `WordPanel.tsx` and the Studio's line
  editor; `queue` from the Review and Studio lists; `kv`, `badges` and `text` reuse
  `web/src/components/PluginPanel/PluginPanel.tsx`.
- `bind.ts`: the binding-path resolver (README §5.2), pure and tested; an unknown path is a
  literal, never evaluated.
- Values from sources render as text only (React text nodes); no `dangerouslySetInnerHTML`
  anywhere under `PluginScreen/` (a lint rule checks it).

### 2. Routes and navigation

- `web/src/serverRoutes.tsx` adds one route per entry of `GET /api/plugin-screens`, under the
  existing `SERVER_PAGES` guard (`web/src/App.tsx:217`); the list is fetched with the
  capabilities at sign-in and refetched on the `plugins.changed` and `user.rights` events.
- `AppShell.tsx` adds nav entries from the list to the Manage section (`AppShell.tsx:143`),
  shown to anyone with the screen's role; the `badge` field shows a count.
- A path of a plugin that is off shows `ScreenOffPage`: "{name} is off." with, for an admin,
  "Turn it on" linking to `/settings/plugins/{id}`; for others a 404.

### 3. Language and direction

Labels come resolved from the server. Data text uses the item's `direction` in `<bdi>`;
`transcript_line` sets `dir` on the editor; inputs use `dir="auto"`; key caps are
`<kbd dir="ltr">`; numbers use the app's locale formatter; time controls keep time running
left to right in both directions.

### 4. Keys

A single `useScreenKeys` hook replaces `keys.ts` and `studioKeys.ts`: physical
`KeyboardEvent.code`, built-in block keys, then the screen's button keys; no key fires while
an input has focus except those the block lists (`Esc`, `Mod+Enter`, `Alt+Space`, `Enter`
in `transcript_line`). `?` opens the shortcut sheet built from the screen (replacing
`Shortcuts.tsx`).

### 5. Accessibility

Roles and focus as README §5.6; every block passes axe with no violations in English and
Arabic, light and dark; the queue can be worked with a screen reader (each item announces
its position, the word and its reason).

## Acceptance criteria

- **Given** a test screen using every block, **then** it renders in English and Arabic, the
  layout mirrors in Arabic, and the clip's time controls do not.
- **Given** an Arabic keyboard layout, **then** `J`, `K`, `Space`, `Enter` and the digits do
  what they do with a Latin layout.
- **Given** a source value holding `<b>x</b>`, **then** the text `<b>x</b>` is shown.
- **Given** an action with `undo`, **then** a toast offers undo and `U` undoes the last
  action even after moving to the next item.
- **Given** the plugin turned off while the screen is open, **then** the next action shows
  the "is off" state instead of an error toast.

## Test plan

- Vitest: `bind.test.ts` (every path form, unknown paths, missing values); one test per block;
  `useScreenKeys.test.ts` (port the cases of `keys.test.ts` and `studioKeys.test.ts`).
- Vitest: a fixture screen in English and Arabic with axe.
- Playwright: open a fixture plugin's screen, work three items by keyboard alone, undo one,
  in both languages.
