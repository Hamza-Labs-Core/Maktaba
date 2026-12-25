---
schema: 1
kind: pr
pr: 1876
title: "The v0.3.180 snapshot compressed under the 40,000 budget; budget = 0 removed"
date: 2026-12-03
session: c60b56fc-5a7a-429d-98c4-bbe2d9a26682
agent: claude-code
---

## What happened
- #1875 (merge 2a06728ef) added the v0.3.180 snapshot from `trail skeleton`. No events landed
  between v0.3.179 and v0.3.180; the tag adds only #1861, which is listed under Missing events.
- #1876 (merge 0cf9dd038) cut the v0.3.180 snapshot's lessons from 329,453 to 27,884
  characters:
  - Keep doing: 9,424
  - Stop doing: 1,446
  - What we learned: 13,821
  - Open: 3,193
- It also removed `budget = 0` and its comment from `.trail.toml`, so `trail check` enforces
  the default 40,000 again. `current.md` matches the snapshot.
- This closes the compression item under Open in #1869's event.

## What we learned
- Six parallel agents compressed the snapshot, each given about 50,000 characters of input
  (one chunk per bold group) and a target of about 9% of it. Each ran in under a minute and
  landed under its target.
- Citations were checked against the original after the chunks were joined: none were
  invented.
- Afterwards `trail dupes` finds 2 groups in 231 items, down from 27 groups in 1,020 items.
- A pull request that changes `.trail.toml` is not trail-only, so it needs its own event,
  even when everything else it changes is under `docs/trail/`.

## Open
- The next snapshot carries these lessons forward. Keep it under budget by folding each new
  event into an existing item rather than appending it.
