---
schema: 1
kind: pr
pr: 2060
title: "A workflow run by hand says what App Store Connect has, and sends a version to App Review again"
date: 2026-12-27
session: dab4f444-533f-4316-9a47-aa696e3b2162
agent: claude-code
---

## What happened
- Nothing in the repository could send a new build after a rejection, and the App Store Connect
  key is only in CI's secrets. The **App Store Connect** workflow (`asc-status.yml`) reads the
  versions, submissions and builds; with a version and **Really send it** ticked it runs
  `tools/apple/asc-submit.py --go` (5ff9121f4).
- A rejected version goes back in the same submission. One still waiting is taken out of the queue
  first. One in review is left alone.
- `lint / repo` failed at first: every workflow that checks out needs
  `GIT_HTTP_LOW_SPEED_LIMIT` and `GIT_HTTP_LOW_SPEED_TIME`.

## What we learned
- **The App Store Connect API can't read or answer App Review's messages.** The reason for a
  rejection and the reply are only on the website.

## Keep doing
- Print no tester's name or email and no reviewer sign-in: these logs are public.

## Open
- The writes had only been tried as a dry run when this merged.
