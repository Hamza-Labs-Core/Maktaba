# Story 62.05 — The declared data inventory: what exists, and deleting any part of it

> Epic 62 · Phase 2 · Depends on: 54.24, 62.01 · Needed by: 62.06, 62.07, 62.14

## Why

A user may delete any data, but the app must tell them exactly what it is first. Maktaba's
own plugins refuse purge outright today (`plugin_data_kept`,
`api/internal/handlers/plugins/admin.go:550-582`), and no page says what a plugin's data is.
A first-party plugin owns real tables; it must list them, count them and delete them on
request, item by item.

## Description

### 1. Manifest and checks

`[trusted] owns` and `[[trusted.data]]` exactly as README §6.1, with its load checks:
every owned table in exactly one category; `count`, `examples`, `groups` read statements;
`delete` a write statement on the category's tables only, matching the batch template
(`DELETE … WHERE <key> IN (SELECT <key> FROM <table> [WHERE <group> = $2] LIMIT $1)`, or the
SQLite equivalent), checked by `tools/plugins/statements_build.py check`. Each category's
`what` and `on_delete` sentences are required in English and Arabic.

### 2. Endpoints (`api/internal/plugins/inventory/`)

- `GET /api/plugins/{id}/data` (admin): README §6.2; counts in parallel, 5 s each,
  `complete: false` on a timeout.
- `POST /api/plugins/{id}/data/delete` (admin): `dry_run: true` answers exact counts per
  item and its `also` categories, plus a `confirm` token (HMAC over the plugin, items and
  counts, 10 minutes); with the token it inserts a `plugin_data_deletions` row and enqueues
  `plugin_data_delete`, answering `{deletion_id, job_id}`. A bad or old token is
  `409 plugin_delete_token`.
- `GET /api/plugins/{id}/data/deletions` (admin): the records, newest first.

All work with the plugin enabled, off or removed: they read the release-embedded manifest
(`api/internal/plugins/firstparty/firstparty.go`), never the plugin's code.

### 3. The delete job

Core stage `plugin_data_delete` (subject `catalog`, pool `cpu`), not a stage of the plugin,
so it runs while the plugin is off. For each item: run the delete statement with `$1 =
batch` under the plugin's role until it returns 0; after each batch write
`job.progress` (`done_units`, `total_units` from the preview) and the running total to the
record; check for cancel between batches. Clears the category's `files` area last. On
finish, `audit_log` `plugin.data_delete.finished` with previewed and deleted counts.

### 4. Web

`web/src/pages/Settings/PluginData.tsx` at `/settings/plugins/{id}/data`, linked from the
plugin page's new **Data** section (which shows the total rows and size):

- one card per category: its name, the `what` sentence, rows and size ("about" when
  estimated), up to five examples, and its groups (an eval set per row);
- a checkbox per category or group; **Review deletion** opens the preview dialog listing each
  ticked item with its exact count, size and `on_delete` sentence, and the `also` items it
  pulls in; items over 10,000 rows, and frozen eval sets, ask for their name to be typed;
- after **Delete**, a progress row per running deletion, and a history list.

All strings in English and Arabic; counts with Arabic plural forms.

## Acceptance criteria

- **Given** a manifest whose `owns` lists a table no category has, **then** the bundle fails
  to load with `manifest_bad_data` naming the table.
- **Given** the review plugin off, **when** an admin opens its data page, **then** every
  category is counted and can be deleted.
- **Given** a category of 120,000 rows and `batch = 5000`, **then** the job deletes it in 24
  transactions, progress moves after each, and cancelling after the tenth leaves 70,000
  rows with the record saying 50,000 deleted.
- **Given** a preview token older than 10 minutes, **then** `409 plugin_delete_token`.
- Every deletion has two `audit_log` rows and a `plugin_data_deletions` row.

## Test plan

- Go: inventory handler tests on Postgres and SQLite fixtures; token tests; template check
  tests (a delete without `LIMIT $1`, a delete on another table).
- Python: the `plugin_data_delete` stage with batching, cancel and resume after a crash
  (the record's running total).
- Web: `PluginData.test.tsx` in both languages; Playwright: delete one eval-set group from a
  fixture with two sets and check the other is untouched.
