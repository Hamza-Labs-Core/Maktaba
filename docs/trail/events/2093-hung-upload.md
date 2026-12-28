---
schema: 1
kind: pr
pr: 2093
title: A release upload that hangs is tried again
date: 2026-12-28
session: dab4f444-533f-4316-9a47-aa696e3b2162
agent: claude-code
---

## What happened

- v0.3.208's `sign + publish release` ran out of its hour with nothing published: one 66 MB upload took 33 minutes, the 2 GB ones about 90 seconds each. A re-run of the failed job was safe, since the release was still a draft.
- Each upload try now ends at two minutes plus the file's time at 2 MB/s and is tried again.

## What we learned

- `gh-retry.sh` retried errors only. A call that neither fails nor ends needs a limit of its own.
- An asset's `created_at` and `updated_at` are when its upload began and ended, so they show which file held a release up.
