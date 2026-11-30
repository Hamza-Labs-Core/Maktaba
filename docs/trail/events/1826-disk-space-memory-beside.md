---
schema: 1
kind: pr
pr: 1826
title: System health warns on low disks; Strong's Postgres memory counts the ML services first
date: 2026-11-30
session: 7529e64d-587c-47c8-84b6-92b183a04bd7
agent: claude-code
---

## What happened
- At the 2026-11-30 crashes, the live Mac's internal (startup) disk was full and swap could
  not grow: 8.7 of 10 GB used, about 40 GB compressed, new swapfiles at the crash minutes.
  v0.3.170 had just raised shared_buffers to 24 GB (#1804) on a Mac that also runs Ollama
  (llama-server 7.1 GB resident), two speech workers and the index worker.
- **#1826, System health:** a "This machine's disks" item per disk. It checks the data folder's
  disk and the startup disk (`/System/Volumes/VM` on macOS), or shows one line when they are the
  same disk. Low below a tenth of the disk (10–50 GB), full below 3% (3–15 GB). Each says why it
  matters and what to clear, in English and Arabic, with a Help entry. Before this there was no
  free-space check, only the raw "Disk free" stat.
- **#1826, memory:** Strong's shared_buffers is 25% of the memory left after the bundled Ollama
  (8 GB), each speech worker's model and the index worker (2 GB), capped at 32 GB and never
  under an eighth. On the live Mac that is 20.6 GB, not 24 GB. Without those services it stays
  #1804's 25%. `[postgres] settings` still win.
- **First CI run (46374601205) failed three checks:**
  - lint: revive, a variable named `clear`;
  - website: `dist-manifest.json` lacked the new Help anchor;
  - affected-tests: wiring files without their own tests.

  Fixed in f9923af78. Merged as d4be56084.

## What we learned
- **A new System health Help anchor changes the website's manifest.** Commit
  `web/packages/website/dist-manifest.json` with it.
- **#1804's benchmark stands:** only memory Postgres holds keeps HNSW inserts fast. The change
  counts the other services before taking a quarter, rather than lowering the cap.
- **On a Mac, shared_buffers is pageable memory.** Promising the same RAM to Postgres and to the
  ML processes ends in compression and swap.

## Open
- The live home gets 20.6 GB at its next Postgres start after the release that carries #1826.
- The speech workers are counted at their model's size. An MLX worker may grow towards
  `MAKTABA_STT_GPU_GB` under load and backs off only below its MinFreePct.
