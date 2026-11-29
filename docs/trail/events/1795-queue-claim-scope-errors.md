---
schema: 1
kind: pr
pr: 1795
title: "keyword_index plans waited behind a 900 backlog, and youtube_sync's refusals said nothing"
date: 2026-11-29
session: 18339627-52ab-4070-ad29-d36811a80024
agent: claude-code
---

## What happened
- On the home (v0.3.161), 65 `keyword_index` library plans queued at 900 on 2026-11-24 had never
  been claimed. The cause was not a claim filter, a component gate or a registration (the home
  worker listed the stage). It was ordering: `content_screen`'s backlog sits in the same `cpu`
  pool at the same 900. Inside one priority class the claim goes strictly by id, so 21,524
  older content questions were ahead of the plans, and they drain at about 2,100 a day. The
  video `keyword_index` jobs ran because `second_listen` queues them at 100. Fix: plans run at
  500 and the planned documents at 800, a class of their own that takes turns with the 900
  backlog. The waiting plans recover by themselves: a coalesced trigger keeps the lowest
  priority.
- 64 `youtube_sync` jobs (2026-11-08 to 2026-11-28) failed for good with `plugin_scope` and an
  empty message. Seven libraries' channel playlists list videos of channels that another
  library claims. `_store_listing` upserted those `youtube_videos` rows, and the API's
  `youtube_video` row scope refused the write. The Windows node (v0.3.153, in-process, no scope
  checks) ran the same libraries cleanly, which is how the scope was confirmed as the cause.
  Fix: write the playlists and their items first, then read which listed videos another
  library owns (the API's owner rule, asked by the library's own playlist ids) and skip those
  rows.
- The message was empty because `writeRefusal` sent a refusal's `detail` only for
  `plugin_database`, and `plugin_call_refused` never logged it. 4xx refusals now carry their
  detail, the log has it, and the runner and worker never fail a job with an empty refusal.

## What we learned
- A backfill priority shared with another stage's backlog in the same pool means "after all of
  that backlog", because one priority is claimed by id. Give a cheap stage's backfill its own
  number so the stride share interleaves it.
- When a first-party stage fails on the home but not on a node, compare the paths: home jobs
  go through the runner and the plugin API's scope checks, while an older node runs the stage
  in-process with none.
- The API checks a statement's scope with its own connection, outside the plugin's
  transaction. A row the job wrote earlier in the same transaction is invisible to the check,
  but a read inside the transaction sees it. To decide what to skip, write the rows the job
  owns first, then read through them.
- A check that "fails again on re-run" with "re-run alone: over the cap" is not runner load.
  Profile the test instead of re-running it a third time.
- To find which check refused when the detail is lost, replay the owner rule
  (`statements/resolve.go`) as SQL against the live database read-only.

- The extra file in the PR's diff (`shared/plugins/fppackage/store_test.go`): the bundle change
  made `shared/plugins` run its unit tests, and `TestEveryRefusalOfTheStoreRule` failed the
  unit tier's 1.2s hard cap twice (1.21s and 1.23s alone). Its helper parsed the
  multi-megabyte `firstparty.json` once per case. Parsed once, the test takes 0.29s. Main
  never saw it because the module runs only when it changes.

## Keep doing
- Every refusal and failure carries a message that names what was refused. Treat an empty one
  as a bug of its own.
