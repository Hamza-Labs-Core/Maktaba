# Story 62.13 — The Apple and Android Remote apps draw the queue screen

> Epic 62 · Phase 4 · Depends on: 62.08 · Needed by: removing the `/api/review/*` aliases

## Why

The Remote apps have hand-built word-review screens on the `/api/review/*` routes
(`apps/apple/Remote/ReviewView.swift` with `apps/apple/MaktabaKit/Sources/MaktabaKit/Review.swift:164-201`;
`apps/android/remote/.../ReviewScreens.kt` with
`apps/android/client/.../core/api/Review.kt:132-173`). Drawing the plugin's `queue` screen
from data lets them follow the plugin and lets the aliases go.

## Description

- A screen renderer in MaktabaKit (`PluginScreens.swift`, beside `PluginPanels.swift`) and
  in the Android core (`PluginScreen.kt`, beside `PluginPanel.kt`) for the blocks `header`,
  `filters` (`select` and `library-picker` only), `queue`, `clip_player`,
  `transcript_line`, `word_picker` and `actions`. A screen whose `apps` lists
  `remote-apple` or `remote-android` must use only these blocks (load check).
- The `queue` screen lists `remote-apple` and `remote-android`. The apps open it from the
  current entry point when `/api/plugin-screens` lists it, and fall back to their native
  screen against an older server (missing `plugin_screens`).
- Touch replaces keys: swipe to next and previous, buttons in a bottom bar; VoiceOver and
  TalkBack labels from the block roles of the epic's §5.6; Arabic right to left.

## Acceptance criteria

- **Given** a server with the plugin on, **then** the Remote opens the queue screen, plays a
  clip, accepts a candidate and undoes it, in English and Arabic.
- **Given** an older server, **then** the native screen is used.
- **Given** the plugin off, **then** the entry is hidden.

## Test plan

- Swift and Kotlin unit tests per block; UI tests on the demo library in both languages;
  VoiceOver and TalkBack audits.
