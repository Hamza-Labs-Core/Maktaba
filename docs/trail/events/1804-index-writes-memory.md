---
schema: 1
kind: pr
pr: 1804
title: Vector writes get the memory, keyword counts are one statement, /metrics says where (#1799's follow-up)
date: 2026-11-29
session: b12502b5-d3f1-4935-adf9-4206acb5054e
agent: claude-code
---

## What happened
- #1799 left two write bottlenecks open on the live home (0.3.169, bundled Postgres 18, a 96 GB
  Mac with its data on an external Thunderbolt SSD), plus a `/metrics` that served HTML on 8088.
- **Vector writes (`index`):** in a 60 s sample, 1,063 rows went into `segment_embeddings` with
  1.13 M buffer misses on `segment_embeddings_hnsw` (31 GB, 33.8 M rows). That is about 1,060 a
  row. The data disk served 17,000–25,000 reads/s, so the OS cache did not hold the index, and
  14–25 index jobs together wrote about 18 rows/s. The cause was Strong's `shared_buffers` cap of
  4 GB (story 59.04), plus `effective_cache_size` left at 4 GB.
- On a scaled copy (1.0 M real vectors from a 3% sample, a 1,041 MB index, the container's memory
  capped so the page cache could not hide misses), 13% of the index in shared_buffers (live's
  ratio) wrote 34 rows/s at 14 writers with 26 s batches, and 77% (this PR's 24 GB on 96 GB)
  wrote 180 rows/s with 5 s batches. With the whole index in memory, 4 writers wrote 1,736 rows/s.
- #1804: Strong's `shared_buffers` is 25% of RAM up to 32 GB, and `effective_cache_size` is half
  of RAM. It takes effect when the bundled Postgres next starts.
- **keyword_index:** its sessions (a joined machine, 192.168.50.94) sat idle in transaction for
  15–50 s after their `search_terms` upsert, all stalled at the same moment. Every other job
  waited on their common words' row locks. #1804 writes the document and both dictionaries' moves
  as one statement, guarded by the row's `xmin`. With 11 writers and a 50 ms client wait after
  each statement, the old code wrote 5.1 docs/s and the new one 40.0. At 500 ms it was 0.6 against
  9.9. The counts stay exact.
- **`/metrics`:** it is designed for the API admin address, `127.0.0.1:9100`, which serves the
  `maktaba_plugin_relay_*` gauges. The web port's SPA fallback answered it with the app's page and
  a 200. It now answers 404 naming the admin address.

## What we learned
- **Measure before tuning.** On the Mac, Postgres's `DataFileRead` waits were real disk reads, not
  OS-cache copies: `iostat` on the external disk matched the misses. HNSW inserts walk the whole
  graph, so only memory Postgres holds keeps them fast. Batching, COPY and a concurrency cap
  would not help: the writes were already 64 a statement, and 4 writers instead of 14 lost 6–28%
  of throughput.
- **A scaled benchmark has to keep a cold `shared_buffers` from lending its memory to the page
  cache.** Unprewarmed runs, and a `-c shared_buffers` on the command line that silently beat
  `ALTER SYSTEM`, first gave misleading numbers (thrown away).
- **Row locks on rows every job touches must not span a client round trip.** A multi-statement
  transaction from a remote worker turned each stall of its event loop into a stall of every job.
  Sorting the keys stopped deadlocks but not the waits.
- **`lsof -i` on this Mac hangs for minutes.** To map a client port to a process, use
  `netstat -anv -p tcp`: it shows the pid and the remote address.

## Open
- At 24 GB, about three quarters of the 31 GB index fits, so inserts still miss about 300 pages a
  row (a scaled 5× win, not the 50× of a full fit). The owner can give it more with
  `[postgres] settings = { shared_buffers = "40GB" }` in `server.toml` if the Mac's other work
  allows.
- Why the joined machine's worker stalls 15–50 s between statements is not known. Its locks no
  longer block other jobs, but its own jobs still lose that time.
- The live index has no autovacuum on record, with about 190 k dead tuples. An HNSW vacuum of
  31 GB will be slow when it comes.
