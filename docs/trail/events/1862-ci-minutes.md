---
schema: 1
kind: pr
pr: 1862
title: "CI: the iPad Player UI test shards run on main only; timeouts and artifact retention"
date: 2026-12-02
session: c60b56fc-5a7a-429d-98c4-bbe2d9a26682
agent: claude-code
---

## What happened
- Measured November's Actions use: Linux 1.02M, ARM 41k, Windows 80k and macOS 486k minutes.
  `ci.yml` was ~370k of the macOS minutes, and its Player UI shards (iPhone and iPad, 7 each)
  were ~210k of those. `update-rehearsal` (~360k) and `cloud-rehearsal` (~290k) were the big
  Linux users.
- #1862 (merge a62c791bf): a pull request runs the iPad's build and its `shots` shard but not
  its test shards 1-6; main and release/** run every shard on both devices. About 77k macOS
  minutes a month. The owner accepted the trade-off: a change that breaks only the iPad layout
  passes its pull request and first fails on main.
- Also: `timeout-minutes` on the six jobs that had none, 7-day retention on the log uploads that
  kept the 90-day default, and `github-release-list.yml` every 6 hours instead of hourly.
- The review (Codex) caught two breaks in the first version, which skipped the iPad build too.
  A commit's green PR run would let a tag through with no iPad build, since the tag guard takes
  any passing CI run on the SHA. And a PR run would have no iPad product screenshots for
  `shots.mjs --from-run`.

## What we learned
- `xcode-27` is a GitHub-hosted macOS runner: count it as macOS when measuring.
- The repo is public, so `/actions/runs/{id}/timing` reports 0 billable minutes. Per-job times from
  the jobs API and the org's billing usage API (by SKU and repository) give the real figures.
- Left alone on purpose: `cloud-rehearsal` on every main push (the relay deploy of every tag
  needs it on the tagged commit), `update-rehearsal` (the tag guard needs it), and concurrency on
  `reference-images.yml` and `labeler.yml` (a cancelled check on the same head fails a fail-closed
  merge; `test_the_workflow_never_cancels_a_run`).

## Keep doing
- Read `tools/ci/tests` before changing a workflow: they record why a choice was made.

## Open
- No branch protection or enabled ruleset on main: `ci-success` is the gate only by convention.
- No CodeQL workflow and no Dependabot or Renovate config.
