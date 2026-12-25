---
schema: 1
kind: pr
pr: 1935
title: "Windows signing after v0.3.188: each file its own argument; the Player's .msi packs the signed image"
date: 2026-12-19
session: a830f741-14a2-4a62-9158-7a940699735b
agent: claude-code
prs: [1935]
---

## What happened
- v0.3.188 failed in three Windows jobs (Release run 50548680285, Desktop Release run
  50548680254). SimplySign sign-in worked in all three at once; the signing hit two bugs.
  The release stayed a draft.
- #1935 (merge 5ec7fe489):
  - The certum-sign action called `& $env:MAKTABA_WIN_SIGN @($paths ...)`. That is an array
    expression, not splatting: sign.ps1 got one argument and joined every path into one
    (`no file to sign at <all paths>`). The action now runs `sign-files.ps1`, which splats a
    list; desktop-release.yml's three other calls splat too; sign.ps1 flattens nested arrays
    and file objects either way.
  - compose 1.12.2's `packageMsi` runs jpackage from the jars on Windows (only macOS packs
    `createDistributable`'s image), so the #1930 hook's `appImage` had no value. On Windows
    `packageMsi` now sets `appImage` to `createDistributable`'s image (`--app-image`), and the
    `-Pmaktaba.winSign` hook is a `doLast` on `createDistributable`.
  - Pull requests' Desktop Player (windows) job runs it all as a dry run
    (`MAKTABA_WIN_SIGN_DRY_RUN=1`, no secrets): the Gradle hook handed sign.ps1 exactly the
    image's launcher; `check-args.ps1` saw 4 separate files through every call form;
    `check-msi.ps1` found the image's launcher bytes in the `.msi`, installed it per user,
    and the Player was still running 25 s after start.

## What we learned
- sign-check.yml passed with one file because `@(...)` of one path stringifies to that path:
  a single-file check cannot catch a list bug. Test a signing path with several files.
- In PowerShell, `& script @(...)` passes one array; only `@name` (a variable) splats.
- A Compose Desktop task property the plugin sets only on some OSes (`appImage`) needs the
  plugin source for that version read before a hook depends on it.

## Keep doing
- Run release-only scripts on pull requests as a dry run with the release's exact call forms.

## Open
- Only the next tag proves the real signing of several files through the action, the signed
  launcher inside the signed `.msi` (signtool on both, then check-msi.ps1's bytes check), the
  updater signature of the signed `.msi`, and tauri's `signCommand`.
