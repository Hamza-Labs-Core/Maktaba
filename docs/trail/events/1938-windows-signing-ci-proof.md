---
schema: 1
kind: pr
pr: 1938
title: "Windows signing proven in PR CI with a throwaway certificate; v0.3.189's two failures fixed"
date: 2026-12-19
session: c6c34ce8-dcd5-423f-bc7d-e862e8b8592f
agent: claude-code
prs: [1938]
---

## What happened
- v0.3.189 (commit 5ec7fe489) signed in to SimplySign in all three jobs and signed the server
  archive, but failed two legs of Desktop Release run 50568647181: desktop (windows) at the
  signature check of `target/release/Maktaba.exe`, and player (windows) at `:createDistributable`
  with no reason in the log.
- #1938 (merge cff01ebf0): pull requests' Windows app and Desktop Player (windows) jobs make a
  self-signed code-signing certificate (`tools/release/win-sign/test-cert.ps1`) and run the
  release's real signing paths with it, no SimplySign and no secrets. The release steps and
  those jobs call the same scripts (`check-desktop.ps1`, `sign-msi.ps1`).
- The test alone (cdc8f8aec, run 50574562717) failed both ways the tag did. The fix for A
  (629ffcc39, run 50576820535) then showed B's reason; the fix for B (957077af4, run
  50579120973) went green.
- A: tauri-bundler 2.10.3's `bundle_project` patches and signs a copy of the main binary per
  bundle, packs it, then puts the unsigned, unpatched build back in `target/release`. The
  installer's `Maktaba.exe` was signed; the file checked, and the portable `.zip`'s, was not.
  The check now unpacks `Maktaba.exe` and `server\bin\maktaba-*.exe` from the installer with
  7-Zip and verifies those; the portable `Maktaba.exe` is signed after tauri's build.
- B: jpackage leaves the launcher read-only, so signtool fails with `Access is denied`. The
  ~95 s were sign.ps1's four attempts. `ProcessBuilder.inheritIO()` sent the output to the
  Gradle daemon's streams, so the job log had nothing. The hook now runs `pwsh`, logs sign.ps1's
  output, and makes the launcher writable while signing it. sign.ps1 prints signtool's stdout
  and stderr on every run.

## What we learned
- A dry run proves only the argument lists. The two tags failed on file state (a restored
  binary, a read-only launcher), which only a real signature shows.
- `New-SelfSignedCertificate -Type CodeSigningCert` in `CurrentUser\My`, trusted in
  `LocalMachine\Root` and `TrustedPublisher` (no prompt as the runner's administrator), makes
  `signtool verify /pa` pass on a runner. Certum's time.certum.pl timestamps it.
- tauri leaves `target/release/<app>.exe` unsigned after bundling. Check what an installer
  carries by unpacking the installer, not from the target folder.
- Output from a process Gradle starts with `inheritIO` can be lost in CI. Read it and log it.

## Keep doing
- Push the test alone first and watch it fail the way the release did, then fix.
- Print a tool's own error text on every failure before guessing at a cause.

## Stop doing
- Treating a release path as proven by a dry run.

## Open
- Only the next tag proves SimplySign's cloud key on these paths with Certum's chain, and the
  updater `.sig` of the signed installer and `.msi`.
- tauri's `--no-binary-patching` (tauri-cli 2.12) would keep one signed `Maktaba.exe`. It is
  not used: the updater reads the patched bundle type.
