---
schema: 1
kind: pr
pr: 1943
title: "Dependabot alerts closed across npm, pnpm and uv lockfiles"
date: 2026-12-20
session: 01a294ba-802c-70b1-9df0-2dd767913e7a
agent: codex
prs: [1943]
---

## What happened
- #1943 merged to `main` as `e113debee` (tagged `v0.3.191`) and closed the open Dependabot alerts.
- Four critical Vite dev-server alerts affected web, wiki-app and store (updated to 6.4.6)
  and devportal's Vitest (Vite 8.3.7). DOMPurify 3.5.1 closed two high-severity alerts in
  devportal's Redoc dependency tree.
- minimatch 11.0.10, glob 14.0.6 and filelock 4.3.3 closed the medium- and low-severity
  alerts. To meet the two-week minimum release age, we held `@rolldown/pluginutils` at
  1.0.1, minimatch at 11.0.10 and filelock at 4.3.3.

## What we learned
- `web/packages/devportal` keeps two lockfiles. npm reads `overrides` for `package-lock.json`
  and pnpm reads `pnpm.overrides` for `pnpm-lock.yaml`. Pin DOMPurify in both fields so
  both lockfiles resolve Redoc's dependency to the fixed version.
- Regenerating the devportal and website npm lockfiles with npm 11 on macOS dropped optional
  and peer entries (`@emnapi/*` and Vitest's `yaml`) that `npm ci` required on Node 22 with
  npm 10 in CI. Starting from the lockfiles on `main` and regenerating them with npm 10
  fixed CI.
