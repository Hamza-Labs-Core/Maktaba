---
schema: 1
kind: pr
pr: 1869
title: "agent-trail 0.3.0: trail recall instead of reading the snapshot; budget = 0 until it is compressed"
date: 2026-12-02
session: 5fcba744-d72e-4d65-8ad8-fdf4c23346bd
agent: claude-code
---

## What happened
- agent-trail 0.3.0 (Hamza-Labs-Core/agent-trail PR 2, tag v0.3.0, which moved v0) adds
  `trail recall`, `snapshots.budget`, `trail size`, `trail section`, `trail dupes` and the
  plugin's `trail-compressor` agent. The lint job (`agent-trail@v0`) and the plugin
  (`ref: v0`) picked it up with the tag.
- #1869 (merge 177a4c78e): `.trail.toml` sets `budget = 0`, CLAUDE.md rule 1 and the AGENTS.md block
  say `trail recall "<words>"` instead of reading `docs/trail/current.md` whole, and the uvx
  fallback in rule 3 follows `@v0`.
- Measured on v0.3.179's snapshot: `current.md` is 444 KB (about 110k tokens). Its lessons are
  329,453 characters in 1,020 items (Keep doing 104k, Stop doing 15k, What we learned 170k,
  Open 40k), and its Index is 113k. One `trail recall` query returns about 2.7 KB in 0.3 s.

## What we learned
- The snapshot never shrank: every snapshot carried the last one forward, and the full rebuild
  at a minor version never runs here because the version stays 0.3.x.
- agent-trail 0.2.x refuses unknown `.trail.toml` keys, so `budget = 0` could only land after
  v0 moved to 0.3.0. Between the tag and this merge, any pull request's lint would have failed
  `trail check` on the budget.
- A pull request touching only `.trail.toml`, `AGENTS.md` and `CLAUDE.md` skips `lint / lint`,
  the job that runs `trail check`; it was run by hand on the branch (0.3.0: ok, 922 events,
  about 12 s).
- `trail init --agent agents` rewrites everything between the AGENTS.md markers, so the
  Maktaba note on the release session pushing each tag had to be put back by hand. It belongs
  outside the markers.
- `trail dupes` at its 0.2 default found real duplicates: Keep doing / Stop doing mirror pairs,
  and the `grep -q` / `head` under pipefail rule in three items (#1090, #1162, #1260).

## Open
- Compress the snapshot (`/trail:snapshot`, `trail size`) to under 40,000 characters of
  lessons, then remove `budget = 0` from `.trail.toml`.
- Move the release-session note in AGENTS.md outside the agent-trail markers.
