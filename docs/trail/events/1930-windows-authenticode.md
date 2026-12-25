---
schema: 1
kind: pr
pr: 1930
title: "Windows builds Authenticode-signed with Certum SimplySign"
date: 2026-12-19
session: aa4f6da6-177c-478d-81fa-7ab103e7cac3
agent: claude-code
prs: [1930, 1931, 1933]
---

## What happened
- Goal: sign every Windows file Maktaba releases with the owner's Certum Open Source Code
  Signing certificate. The key lives in Certum's SimplySign cloud. The org secrets are
  `CERTUM_USERNAME` and `CERTUM_TOTP_SECRET` (the seed behind the SimplySign app's codes).
- #1930 (merge 5bdf4729f): the `.github/actions/certum-sign` composite action.
  - It installs SimplySign Desktop 9.4.4.92 (SHA-256 pinned), signs in with a computed code
    (`/autologin` first, then the login window), and signs with `signtool` against
    `time.certum.pl`.
  - The desktop app is signed through Tauri's `signCommand`, before the updater `.sig`.
  - The Player launcher is signed before jpackage builds the `.msi`, and then the `.msi`.
  - The server's Windows zip is signed and repacked in `release.yml`.
  - The secrets are used only on tag runs and in `sign-check.yml` (manual, main only), and
    a test enforces that.
- #1931 (merge f4d38036f): wasmtime 50.0.4 to 50.0.5 in plugind, for RUSTSEC-2026-0691, -0692 and
  -0693, which made the cve-gate fail on every PR. Every fixed wasmtime release was two days
  old. The owner approved this one-off exception to the two-week minimum age.
- #1933 (merge 1b97dbb04): SimplySign's codes are HMAC-SHA256. The first `sign-check` run failed
  sign-in because `totp.py` used HMAC-SHA1. With SHA-256, `/autologin` signed in on the
  first attempt. The test program's signer is `Open Source Developer` with the owner's
  name, issued by `Certum Code Signing 2021 CA` and timestamped by `Certum Timestamp 2026`.

## What we learned
- SimplySign's TOTP is HMAC-SHA256, 6 digits, 30 s. Most TOTP code defaults to SHA-1, and
  SimplySign rejects those codes. Two public SimplySign actions (jay0lee/certum-cloud-code-sign,
  TIANLI0/codesign) had this documented; reading working implementations first would have
  saved one failed run.
- A failed SimplySign sign-in leaves no error text: `/autologin` exits, and the login window
  stays open. The only symptom is that no certificate appears in `CurrentUser\My`.
- `uv run --with ...` in a worktree root writes a `uv.lock` there. The ci-paths guard
  rejects it as an untracked-path file, so check `git status` before committing.

## Keep doing
- Prove a signing setup with a small `workflow_dispatch` check on main before a release
  tag depends on it.

## Open
- Only the next release tag can prove the rest: Tauri's `signCommand` on the installer,
  the uninstaller and `Maktaba.exe`; the Player launcher hook; the session lasting through
  the desktop leg's Rust build; three Windows jobs signing in to one account at once.
- `cloud/installers/windows/build.ps1` is not wired in: no workflow builds it, and it lacks
  `installer.wxs`.
