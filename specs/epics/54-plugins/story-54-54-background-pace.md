# Story 54.54 — When background work runs

> Epic 54 · Phase 5 · Depends on: 54.53, Epic 59 (59.02) · Built

## Why

The content check reads every transcript with the language model, for days on a large library, and it kept 2.5 processor cores busy meanwhile. Most of that was the model's threads spinning while they waited for the graphics processor, and it asked about 26 videos at once of a model that answers one question at a time. An admin could only stop it, not let it work while the home is quiet.

## Description

- **What a plugin is follows from what it does.** Every component of the catalog that runs something says what its work starts from (`starts`: `person`, `media`, `work`, `schedule`) and where its result goes (`gives`: `answer`, `air`, `metadata`, `files`, `service`, `system`). A person waits on it (`interactive`) when a person starts it or it feeds live TV; else it is `background`. Nobody writes the kind. A third-party plugin starts from queued work and gives metadata, and files when its permissions let it write them.
- **When background work runs** is the admin's choice: any time, or only while nobody is watching. There is one choice for all background work and one for each part, which wins. Unless the admin chooses, it runs any time, as before.
- What a person waits on never waits and is not in the list; neither are the parts that must always run.
- Nobody is watching when no video and no live TV was watched for 10 minutes. While somebody is, a waiting part starts nothing new. What runs is not cut, and a job a person asked for still goes: work queued by hand for a video, a file restore, finding a video's details, and Run now on one job (the API's).
- The queue says why it waits: waiting until nobody is watching.
- The content check has its own pool of two videos at once, so it never takes a processor slot from other steps, and a short question to the model never waits behind it in the pool.
- On a Mac with Apple Silicon the language model gets one processor thread, or four with less than 32 GB of memory, where part of a model may be left to the processor. Elsewhere the model may run on the processor alone, and nothing changes.

## Tests

- The catalog refuses a component without `starts` or `gives`, a wrong value, and either on an asset, in Go and in Python; both work out the same kind. A Maktaba plugin with a page has `person` in `starts`, and one whose stages are the channels' gives `air` or `service`.
- With everything set to wait and somebody watching, only background parts are held; a part's own choice wins; an installed plugin's stage is held too.
- A held stage offers only what a person asked for, on SQLite and Postgres, and its jobs stay pending.
- Only an admin chooses, a part that never waits is refused, and each change is audited.
- The page shows and saves the choices in English and Arabic.
- The store gives every case of the shared list the kind the home gives it, tags each listing with it in the signed catalog, and its page and Browse show it in English and Arabic.

## As built

- **The pool** is slot 0249, and the worker's graph sync writes the same rows.
- **The setting** is `app_settings` `plugins.run_when`: `{"all": "any", "parts": {"parental.detect": "quiet"}}`. `GET` and `PUT /api/plugins/run-when` read and write it; **Settings → Plugins → Resource use** shows it.
- **The claim** (`engine/pace.py`, `engine/claim.py`) asks at most every 15 seconds and passes held stages over. Nothing is given back or retried. An error reading the setting holds nothing.
- **Watching** is read from the watch progress, the live TV sessions and the channels' own viewer counts, which cover people whose viewing is not recorded, while they watch: nothing is kept of them to count ten minutes from. Marking a video as watched counts too.
- **Plex** counts as something a person waits on: an admin presses Register or Refresh and the page waits. A plugin's own data migration is never held.
- **The model's threads** are `LLAMA_ARG_THREADS`, set by the server unless it is set already. Measured on an M3 Ultra with qwen2.5:7b: 332% of a core and 79.5 tokens a second with the default, 5% and 83.2 with one thread.
- **The store** works the kind out of the signed manifest at verification, by the same rule (`store/checks/work.ts`; `shared/plugins/testdata/work.json` holds the home and the store to the same answers), and a Maktaba plugin's from its component (`store/checks/components.json`, made from the catalog). The reviewer sees it with its reasons. The signed catalog carries each version's in `extra.kinds`, and the plugin's page and the home's Browse show it: **Fast response** or **Background**. An older home ignores it.
