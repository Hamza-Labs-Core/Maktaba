---
schema: 1
kind: pr
pr: 1873
title: "The labeler on pull_request; Dependabot's fixes and pnpm overrides clear every open alert"
date: 2026-12-03
session: c60b56fc-5a7a-429d-98c4-bbe2d9a26682
agent: claude-code
---

## What happened
- **#1872 (merge 20cd0a621):** every Labeler run since 2026-12-03 02:49 UTC ended in
  `startup_failure`. GitHub now refuses `pull_request_target` on public repositories by
  default. `labeler.yml` runs on `pull_request` now. It skips a fork's or Dependabot's pull
  request, which gets a read-only token. Nothing reads the labels. `test_ci_paths` no longer
  needs an exception for the labeler.
- **#1865–#1868 (merges fe46ea10d, a47255f63, 1b77217a7, dc7deb7a5):** Dependabot's first
  security pull requests:
  - terser in web
  - cookie in the desktop app's Tauri crate
  - cross-spawn in apps/mobile and apps/tv/roku
- **#1873 (merge 7375369b7):** pnpm overrides for what Dependabot could not raise
  (`security_update_not_possible`):
  - apps/mobile: tar 8.1.1, glob 14.0.7, minimatch 11.0.10
  - web: cross-spawn 7.1.2
- After these, 0 Dependabot alerts are open, and 33 were fixed on 2026-12-03.
- **Not from a code change:**
  - The main CI failures after #1862 and #1864 were runner flakes. One iPhone shard's test
    runner never started. The iPad simulator crashed in CoreSimulator (exit 134). The Desktop
    Player (linux) job's libmpv setup step timed out after 10 minutes.

## What we learned
- A `startup_failure` with no jobs gives its reason only as an annotation on the run's web page.
  The API's check runs are empty. Read the page.
- Dependabot cannot raise a transitive dependency whose parent pins it. Those need a pnpm
  override, and the main lockfile can carry versions that predate the overrides in
  package.json. Run `pnpm install --lockfile-only` after changing overrides.
- Every tar advisory's fix is in tar 8, which declares Node >=22, while `mobile-release.yml`
  runs Node 20. Its only user, `@capacitor/cli`'s `extractTemplate`, works on Node 20: all
  five templates extracted, and `cap --version` runs.

## Open
- If a mobile release fails on `cap add`, look at tar 8 on Node 20 first.
