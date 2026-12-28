---
schema: 1
kind: pr
pr: 2084
title: "What every plugin uses, and unloading what is idle (story 54.53)"
date: 2026-12-28
session: dab4f444-533f-4316-9a47-aa696e3b2162
agent: claude-code
---

## What happened
- `GET /api/plugins/usage` and Settings → Plugins → Resource use show the processor, memory, graphics
  and database use of every process and plugin, and the models each has loaded.
- Every component in the catalog must now say `response = interactive` or `background`. One rule
  (`pipeline/src/maktaba_pipeline/idle.py`) unloads an idle background model after 120 s and keeps an
  interactive one.
- The first review found 14 problems; 13 were fixed. The re-check found smaller ones, fixed in
  41b3075ba.
- CI failed three times for reasons outside the code under test: a missing Arabic route description
  and a stale website manifest, then a dictionary host answering 503, then a checkout that took the
  job's whole hour.

## What we learned
- **Postgres's processes cannot be added up.** On the home server, 93 of them summed to about 80 GB;
  `/usr/bin/footprint` over all of them together, which counts a shared page once, said 17.8 GB.
  `hostinfo.GroupMemory` does this (Pss on Linux).
- Plugins share runner processes, so a process's use is a fact and a plugin's share of it is not. The
  page names the process a plugin runs in instead of splitting its number.
- An idle ML runner with no model loaded holds about 30 MB; the database cache and the language model
  are nearly all of the server's memory.
- A new API route needs `shared/api/openapi.json` and `openapi.ar.json`; a new `id=` on a portal page
  needs the website's `dist-manifest.json` rebuilt. Only CI notices either.
- `tools/release/packs/fetch.sh` retries for about 15 s, too short for an outage of the dictionary
  host. A single failed job can only be re-run once its whole run has finished.

## Open
- Helpers that start and end between two samples are not counted.
- CUDA unloading was tested only with stand-ins, and the page has not been looked at in the real app.
