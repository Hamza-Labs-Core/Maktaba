---
schema: 1
kind: pr
pr: 1923
title: "A secure name for every home, with no account: the cloud (50.37)"
date: 2026-12-16
session: c60b56fc-5a7a-429d-98c4-bbe2d9a26682
agent: claude-code
prs: [1922, 1924, 1925]
---

## What happened
- Merge 356e91a1b. Story 50.37: a home with no Maktaba Cloud account gets its direct name and a public wildcard certificate `*.<home id>.<domain>`, its home ID a hash of its public key, the CSR signed with that key, rate-limited by source address in memory. `DIRECT_ANONYMOUS=false` limits names to linked homes. `docs/app-privacy.md` and the website's privacy page say what the home sends and what is kept (until 120 days after the last request).

## What we learned
- #1923 and #1925 both changed the privacy page, so the second to merge needed its 8 reference screenshots taken again from its own CI artifact (`website-visual-diff-4`), and its `apps-source` hash recomputed from the merged `docs/app-privacy.md` (`appsSource` in `web/packages/website/scripts/legal.mjs`).
