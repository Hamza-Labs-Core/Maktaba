---
schema: 1
kind: pr
pr: 1915
title: "Maktaba’s realistic brass arch and book across app icons"
date: 2026-12-21
session: 01a29877-484d-7350-b8ad-5f9c18638b1a
agent: codex
prs: [1915]
---

## What happened
- After approval in Lawh (`maktaba/realistic-app-icon`), #1915 merged as `c2123634f`
  and extended the realistic icon beyond the Play listings (#1912).
  `tools/icons/make-icons.py` generates the icons from `tools/icons/source/maktaba-art.png`,
  a 1024 px square crop of the brass arch and open book on `#020E1F`.
- The rollout covered Tauri, desktop Player, web, Apple (iOS, macOS and tvOS), Android
  and Android TV, webOS, Tizen, Capacitor, Roku (via MaktabaKit’s `maktaba-logo.png`)
  and the store gallery tiles. Android’s adaptive foreground feathers the art at the
  edge of the 66 dp safe circle.

## What we learned
- Choose by use as well as size. All launcher and app icons and sizes of 64 px and up
  use the full art. At 32–48 px, zooming in with `ART_SMALL_BOX` and lifting the light
  1.8× relative to the navy background keeps the arch and book legible.
- The thin brass lines disappear at 16–24 px. Keep the flat mark there, in the tray
  (`apps/desktop/src-tauri/icons/tray.png`), in window title bars (`maktaba-player-frame.png`
  and `icons/frame-32.png`), in `icon.svg` and in Android’s themed monochrome layers
  (`ic_launcher_monochrome`). A 32 px favicon and a 32 px title bar need separate assets.
