# Story 54.53 — What every plugin uses, and unloading what is idle

> Epic 54 · Phase 5 · Depends on: 54.44, 54.52, Epic 51 (51.14) · Built

## Why

An admin sees a machine short of memory or busy and cannot tell which plugin is behind it. The numbers miss the processes a program starts (the language model's own process, ffmpeg), graphics use is not measured, and the database's work is nobody's. Models stay in memory while their queue is empty, each by a rule of its own.

## Description

- Every component of the catalog that runs something says whether a person waits on it: `response = "interactive"` or `"background"`. A third-party plugin is `background`: its stages are jobs, and its panels answer from what they stored.
- One rule for what a plugin loads, whatever loads it. A model is loaded by the first job that needs it (the one that answers searches is loaded at start, so that the first search does not wait). A **background** one is let go after two minutes with nothing to do. An **interactive** one stays, so an answer never waits for a load. `MAKTABA_IDLE_BACKGROUND_S` and `MAKTABA_IDLE_INTERACTIVE_S` change the two times; 0 keeps it. A job on a model is never cut.
- A process's processor and memory use count the processes it started that run when it is measured. Graphics use is measured where the driver says it.
- The database's work is shared out: each plugin's part of the time the database spent working, the rest Maktaba's own.
- `GET /api/plugins/usage` (admins) answers all of it, and **Settings → Plugins → Resource use** shows it: every program with its processor, graphics and memory use and what it has loaded; every plugin with its kind, whether its queue works, waits or has nothing to do, and its part of the database's work.
- A number that could not be measured says so. Nothing splits a shared program's number between its plugins.

## Which is which

- **Interactive:** `core.postgres`, `core.api`, `core.streaming`, `review.words`, `search.semantic`, `llm`, `ext.cloudflare_stream`, `livetv`, `livetv.slots`, `livetv.inprocess`, `livetv.hdhomerun`, `livetv.broadcast`, `cloud.link`, `cloud.relay`, `cloud.direct`, `discovery.mdns`.
- **Background:** every other component, among them `transcription`, `subtitles`, `classify`, `enrich`, `parental.detect`, `media.thumbnails`, `library.convert`, `library.dedup`, `library.repair`, `collections.youtube`, `youtube`, `core.search` (the index) and `plugins.host`.

## Tests

- The catalog refuses a component with no `response`, a wrong one, and one on an asset, in Go and in Python.
- A background model is let go after its idle time and loaded by the next use, an interactive one stays, and one in use is never let go; on MLX, CTranslate2 and torch.
- A process's numbers include its children's, one that ended keeps what was counted of it, and Postgres's shared memory is counted once.
- The usage answer has one line a process with every plugin in it, the database and the model server beside them, and each plugin's part of the database's work.
- The page shows it in English and Arabic, and makes no number up.

## As built

- **Since 54.54** `response` is no longer written: it follows from `starts` and `gives`, and `ext.plex` is interactive.
- **The flag.** `response` in `shared/components/catalog.toml`, required on everything but assets, read by `shared/components` and `maktaba_pipeline/components`. Each plugin of `GET /api/plugins` carries it too.
- **The rule.** `maktaba_pipeline/idle.py`: `keep(name, response, loaded=, unload=)` puts a model under it, `use()` goes around each use, and a sweep every 15 seconds lets the idle ones go. The search embedder uses it: the one that fills the index is background, the one that answers a search is interactive. The speech models keep their own unloading, on their own threads, with the same idle time (it was ten minutes) and report to it; `MAKTABA_STT_UNLOAD_IDLE_S` still overrides it for them. New here: the CTranslate2 and torch models unload too. A torch one is forgotten whole, so the next job asks for the GPU's room again; one a job still holds stays. The language model server keeps its own five minutes.
- **A runner's process** already ends after a minute with no job (54.23); this is about what a process that stays holds.
- **What is loaded.** Each process writes `models-<pid>.json` in the runners' folder when it changes. The supervisor reads it with the five-minute sample into the row's `models`. The file is a sandboxed runner's word: its size, the count and the names are bounded, and one whose process is gone, or that is older than its process, is removed.
- **Trees.** `Reconciler.Parents` maps every process to its parent, and each number is summed over what a supervised process started. Processor and graphics time of a child that ended stays counted. A child that starts and ends between two samples, such as a short ffmpeg, is never seen, and one that ended loses its last part: the numbers are then too low. A component that can run several processes names each one in its row, even when one runs, so that no other takes its number.
- **Memory** is the physical footprint on macOS (what Activity Monitor shows, compressed pages included), the resident memory on Linux and the working set on Windows. Postgres's processes share a cache that the sum counts once for each; what they hold together is read every 30 minutes, beside the reconciler: exact on macOS, the proportional shares on Linux, and an estimate on Windows (the largest working set and the others' private memory).
- **Graphics** (`gpu_pct`, `gpu_mb`): per process from the graphics driver's registry on macOS, from `nvidia-smi` on Linux and Windows. AMD and Intel cards are not measured, and a number an NVIDIA driver does not give is absent, never 0. The driver is asked beside the reconciler, so a stalled one holds nothing up.
- **The database's part.** The statement executor adds up the time each plugin's statements took and reads `pg_stat_database.active_time` beside it every minute; the answer covers the last 15 minutes. A plugin whose stages run inside the pipeline worker, or on another machine, reaches the database without the home's executor and counts as Maktaba's own, as do the plugins that must always run and are not listed. Of a third-party plugin's calls, those that work on the database count; those that write files, read media or ask a model do not.
