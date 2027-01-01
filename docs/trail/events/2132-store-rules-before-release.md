---
schema: 1
kind: pr
pr: 2132
title: The plugin store gets new package rules before a release does
date: 2027-01-01
session: c9608b0a-6764-4bd7-84eb-1bfe023a95c3
agent: claude-code
---

## What happened
- v0.3.214's `plugin-store` job failed: plugins.maktaba.tv, built from `store-v0.1.17`, rejected
  `tv.maktaba.tinyasr` (`manifest_missing_key`) and `tv.maktaba.transcription`
  (`manifest_invalid`). Its package rules were older than #2123's manifest keys.
- `store-v0.1.18`, on v0.3.214's commit, deployed through 10 % to all traffic.
- #2132 (merge 9d7434b40): `next_tag.py` tags a commit only when the newest `store-v*` tag has its
  package rules, and that tag's deploy passed where the tag before it had other rules.

## What we learned
- A rejection for a manifest's content uses the version up. Only a fault of the check runner
  frees it, so a refused first-party plugin reaches the store with the next release.
- The plugins built into a release do not need the store: a home turns them on under Plugins.
- A `store-v*` tag proves no deploy: store-v0.1.2's failed at 10 % and rolled back.

## Keep doing
- After a change to the manifest schema or `plugind/crates/pluginmanifest`, push a `store-v*` tag
  and wait for its deploy. Until then the release session names the store in `reason=`.

## Open
- v0.3.215 submits both plugins again; `tv.maktaba.tinyasr` then waits for a reviewer.
