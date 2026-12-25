---
schema: 1
kind: pr
pr: 1842
title: "Cloud web: the front page's title test waits for the title"
date: 2026-11-30
session: aa4f6da6-177c-478d-81fa-7ab103e7cac3
agent: claude-code
---

## What happened
- #1840's unit job failed in a file it did not touch: `web/cloud/src/pages/landing.test.tsx`
  (added by #1831) read `document.title` as empty in the Arabic case. The test read the title in
  the same tick `findByRole` found the heading, while `Landing` sets it in an effect.
- #1842 wraps both languages' title checks in `waitFor`; a title that is never set still fails
  when the wait times out. 15 local runs, 6/6 each.

## What we learned
- A value an effect sets is not ready when the element it renders is found; wait for the value
  itself.

## Keep doing
- When a PR's job fails in a file the PR did not touch, fix the flaky test in its own PR and
  re-run the first PR's failed job, rather than changing the first PR.
