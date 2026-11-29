---
schema: 1
kind: pr
pr: 1799
title: One busy plugin can't take every statement connection (a per-plugin share of the relay's 12)
date: 2026-11-29
session: 71d274fb-5700-4a3b-8dd8-c95c0d25a9d6
agent: claude-code
---

## What happened
- The live home (0.3.169) failed jobs with `DatabaseUnavailable: … all 12 plugin database
  connections are busy` (logs: 158 `index`, 30 `thumbnail`, 25 `second_listen`, and transcribe,
  subtitle_gen and chapter_infer too). The cap and the 10 s SlotWait come from #1424.
- Who held the 12: in 5 samples of `pg_stat_activity`, 9 to 11 were semantic-search's
  `pgstore.write_vectors` (`INSERT INTO segment_embeddings … ON CONFLICT DO UPDATE`) for the 14
  running `index` jobs. Each one took 30 to 100 s, nearly all of it in `IO / DataFileRead`:
  `segment_embeddings_hnsw` is 31 GB (34 M rows), and `shared_buffers` is 4 GB. The slots were busy
  running statements: none were kept idle, none had leaked, and no transaction was open.
- #1799: one plugin holds at most `PluginMax` slots (MaxConns less a third: 8 of 12). A freed slot
  goes to the waiting plugin that holds the fewest. A call from a plugin at its share waits
  `ShareWait` (2 min) for its own connection instead of failing. `Stats` and `/metrics` show what
  each plugin holds.

## What we learned
- **The first guess was wrong.** The keyword_index rebuild (76 k pending) looked like the cause, but
  it never touches the relay: it writes `search_terms` as the node's own role (`maktaba_node_…` in
  `usename`). Plugin statements show up as `usename = maktaba` with an empty `application_name`,
  because `SET ROLE` doesn't change the session user. Tell them apart by their query text.
- The `index` stage is semantic-search's embedding write, not keyword indexing.
- `/metrics` on 127.0.0.1:8088 serves the web app's HTML, so the `maktaba_plugin_relay_*` gauges
  can't be read there. `pg_stat_activity` was the only view of the slots.
- When `PluginMax` equals `MaxConns`, being at your share means the pool is full. That case has to
  wait `SlotWait`, not `ShareWait`: the old cap test caught it, waiting 2 minutes.

## Open
- Every vector insert reads a 31 GB HNSW index through 4 GB of shared buffers. The fair share stops
  it from starving other stages, but the index stage itself stays slow. Options: fewer concurrent
  `index` jobs, a bigger `shared_buffers`, or batching vector writes.
- keyword_index's `search_terms` inserts wait on each other's `transactionid` locks, because
  concurrent jobs update the same terms' `df`.
