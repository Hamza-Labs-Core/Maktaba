---
schema: 1
kind: pr
pr: 1864
title: "Dependabot for every package manager; main's ruleset enforced with ci-success required"
date: 2026-12-02
session: c60b56fc-5a7a-429d-98c4-bbe2d9a26682
agent: claude-code
---

## What happened
- The `main` ruleset (id 25525616), which existed but was disabled, is now active. It blocks
  deletion and force-pushes, requires a pull request (0 approvals), and requires the
  `ci-success` check from GitHub Actions (app id 15368). It doesn't require the branch to be up
  to date, so CI doesn't rerun after each merge. No bypass actors: in an emergency, switch the
  ruleset off in Settings → Rules.
- #1864 (merge 6d0b89145): `.github/dependabot.yml` covers Actions, npm, Go, Cargo, uv, pip and
  Gradle (49 directories). Each ecosystem gets one weekly group for minor and patch updates, one
  for major updates, and one for security updates. Dependabot security updates are on in the
  repository settings. It was the first PR merged under the enforced ruleset.
- Docs and workflow comments said Renovate bumped dependencies, but Renovate was never set up.
  They now name Dependabot.
- The first Dependabot security PRs opened within minutes, one per alert, created before the
  grouped config landed: #1865 (terser, web), #1866 (cookie, desktop Tauri), #1867
  (cross-spawn, mobile), #1868 (cross-spawn, Roku).

## What we learned
- CodeQL already runs through GitHub's default setup, configured in the repo settings with no
  workflow file. Check `gh api repos/{repo}/code-scanning/default-setup` before saying the repo
  has no CodeQL.
- A new tracked file under `.github/` must be matched by a filter in `.github/ci-paths.yml` or
  listed in `NOT_IN_CI` in `tools/ci/ci_paths.py`. Otherwise the `lint / repo` guard fails.

## Keep doing
- Merge Dependabot PRs like any other change: green `ci-success`, nothing auto-merges.

## Open
- Not covered by Dependabot: Dockerfile base images (their tags come from build args), the
  Xcode project's Swift packages, and service images inside workflows. These are bumped by hand.
- At merge there were 26 open alerts: 3 critical cross-spawn, 17 high (mostly tar in
  `apps/mobile`), 6 medium. Dependabot's security PRs are working through them.
