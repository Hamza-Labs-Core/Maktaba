# Story 62.04 — The web app draws screens: blocks, routes, navigation, language, keys and accessibility

> Epic 62 · Phase 1 · Depends on: 62.01, 62.02, 62.03 · Needed by: 62.08, 62.09

## Why

The review pages are fast, keyboard-first and right-to-left correct today
(`web/src/pages/review/keys.ts`, `studioKeys.ts`, `ClipPlayer.tsx`, `WordPanel.tsx`). Drawing
them from data must keep all of that: the blocks are those components made generic.

## Description

### 1. Components (`web/src/components/PluginScreen/`)

- `PluginScreen.tsx`: loads the document, resolves `sources` through actions, keeps
  selection, checked rows, filters, field values and the undo stack, lays out the blocks.
- One component per block (README §5.2): `clip_player` is `ClipPlayer.tsx` moved;
  `transcript_line` and `word_picker` come from the Studio's line editor and `WordPanel.tsx`;
  `queue` from the Review and Studio lists; `table` with its `clip` column; `lines` (a
  `transcript_line` per row with clip and checkbox, from `Similar.tsx`); `kv`, `badges` and
  `text` reuse `PluginPanel.tsx`.
- `FixDialog.tsx`: the `fix` button's dialog (README §8.2): span choice when several,
  preview counts per library with "at least" when incomplete, three example lines with
  clips, mode `exact`/`folded` with the sentence on what each does for future transcripts,
  the **Also fix future transcripts** switch, and for admins a library choice (this one, all,
  some) and rule scope (library or global).
- `diffSpans.ts`: computes `$sel.<line>.changed` from the source text and the edited text on
  word boundaries (code points, as `transcript_edits` spans are).
- `bind.ts`: the binding resolver; an unknown path is a literal, never evaluated.
- Values render as React text; no `dangerouslySetInnerHTML` under `PluginScreen/` (lint).
- Form `file` fields upload to `/api/plugins/{id}/uploads` first; `then: download` follows the
  result's `url`.

### 2. Routes and navigation

- For each entry of `GET /api/plugin-screens`, a route under the `SERVER_PAGES` guard
  (`web/src/App.tsx:217`). For a path in `replaces_core`, the screen is used when
  `plugin_screens` is on and the screen is listed, else the core page (one release overlap).
- Nav entries join the Manage list (`AppShell.tsx:143`) for anyone with the role.
- A path of a plugin that is off shows `ScreenOffPage` ("{name} is off.", with **Turn it on**
  for an admin); a 404 for others.

### 3. Language, direction, keys, accessibility

As README §5.6. One `useScreenKeys` hook replaces `keys.ts` and `studioKeys.ts`; `?` opens a
sheet built from the screen, replacing `Shortcuts.tsx`.

## Acceptance criteria

- **Given** a fixture screen with every block, **then** it renders in English and Arabic,
  mirrors in Arabic, and the clip's time controls do not.
- **Given** an Arabic keyboard layout, **then** `J`, `K`, `Space`, `Enter`, `F` and the digits
  act as with a Latin layout.
- **Given** a line edited from "ابن تيميه" to "ابن تيمية", **then**
  `$sel.line.changed` is one span with those before and after words.
- **Given** a source value `<b>x</b>`, **then** that text is shown.
- **Given** the plugin turned off while a screen is open, **then** the next action shows the
  off state.

## Test plan

- Vitest: `bind.test.ts`, `diffSpans.test.ts` (Arabic with diacritics, several spans,
  whitespace changes), one test per block, `FixDialog.test.tsx`, `useScreenKeys.test.ts`
  (the cases of `keys.test.ts` and `studioKeys.test.ts`), axe in both languages.
- Playwright: a fixture plugin's screen worked by keyboard alone, with undo, in both
  languages.
