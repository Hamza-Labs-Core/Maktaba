---
schema: 1
kind: pr
pr: 2086
title: When background work runs (story 54.54)
date: 2026-12-28
session: dab4f444-533f-4316-9a47-aa696e3b2162
agent: claude-code
---

## What happened

- The admin can let background work run only while nobody is watching: one choice for all of it, one for each part. The content check got its own pool of two videos, and the language model one processor thread on Apple Silicon.
- Whether a plugin is realtime or background is no longer written in the catalog. It follows from what its work starts from (`starts`) and gives (`gives`).
- Measured on an M3 Ultra with qwen2.5:7b: the model used 332% of a core and gave 79.5 tokens a second by default, and 5% and 83.2 with one thread. The processor was spinning, not working.
- Two reviews found nine cases, most of them work a person had asked for that was held with the rest: a restore, finding a video's details, a request made while the same job ran. A plugin's own data migration was held too.

## What we learned

- Holding a queue is easy; the exceptions are the work. Every way a person asks for a job needs its own path past the hold, also when the request lands while that job already runs.
- A new job pool needs its row in a migration as well as in the graph: `test_seed_matches_graph` and `test_keyword_index` both read it.
- A test that sets a clock to exactly a limit (idle for 120 s) fails now and then on floating point. Set it past the limit.

## Keep doing

- Measure what the processor does before limiting it: here fewer threads cost no speed at all.

## Stop doing

- Naming a button in the help before looking for it in the page: the first text named two that are not there.

## Open

- Conversions, duplicate checks and YouTube work asked for while the same job runs may still wait for a quiet home.
