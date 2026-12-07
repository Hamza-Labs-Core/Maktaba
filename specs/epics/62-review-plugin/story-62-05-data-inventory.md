# Story 62.05 — The declared data inventory: estimates, exact previews, ordered paged deletes, action records

> Epic 62 · Phase 2 · Slot 0246 · Depends on: 54.24, 62.01, 62.02 · Needed by: 62.06, 62.07

## Why

A user may delete any data once told exactly what it is. Maktaba's own plugins refuse purge
outright (`plugin_data_kept`, `api/internal/handlers/plugins/admin.go:550-582`), and no page
says what a plugin's data is. A first-party plugin owns real tables, some linked by foreign
keys that cascade (`eval_items` and `eval_runs` from `eval_sets`,
`shared/db/migrations/0242_ml_training.sql:74,134`), some very large (tens of millions of
segments). It must list them, estimate them cheaply, count them exactly on request, and
delete them in safe pages.

## Description

### 1. Manifest and checks

`[trusted] owns` and `[[trusted.data]]` as README §6.1: `delete` is an ordered list of
statements, leaf tables first, each deleting at most `$1` rows of one table paged by its
primary key, optionally of group `$2`, under the `inventory` scope. The checks of README
§6.1 run in `tools/plugins/statements_build.py check` against the migrated CI databases:
coverage of `owns`; the paged template; the **cascade walk** over `pg_constraint` (and
`pragma_foreign_key_list` on SQLite) refusing a category whose `CASCADE` or `SET NULL`
foreign keys reach a table outside it; indexes on `group_key` and paging keys; leaf-first
order.

### 2. Endpoints (`api/internal/plugins/inventory/`, admin)

- `GET /api/plugins/{id}/data`: estimates only, from `pg_class.reltuples` and
  `pg_total_relation_size` (SQLite: `count(*)` under 100,000 rows, else `sqlite_stat1`),
  labelled "about"; examples (5 s timeout, `complete: false` past it); groups.
- `POST /api/plugins/{id}/data/deletions` `{items}` → a `plugin_data_deletions` row in
  `counting`, answers `{deletion_id}`, and enqueues `plugin_data_delete`.
- `GET /api/plugins/{id}/data/deletions[/{did}]`: records; for the requester of a
  `previewed` row, its exact counts and the confirm token (once).
- `POST …/deletions/{did}/confirm {token}` (10 minutes, else `409 plugin_delete_token` and
  the row goes `expired`) → `queued`; `POST …/deletions/{did}/cancel`.

They work with the plugin enabled, off or removed (the release-embedded manifest; no plugin
code).

### 3. The core stage `plugin_data_delete`

Subject `catalog`, pool `cpu`, run by the worker (not the plugin), so it runs while the
plugin is off. The queue keeps one live job per subject and stage, so the job carries no
arguments: it drains `plugin_data_deletions` rows in `requested_at` order, one at a time
(`FOR UPDATE SKIP LOCKED`). For a `counting` row it runs each item's `count` statement per
table and moves it to `previewed`. For a `queued` row it runs the item's delete statements
in order with `$1 = batch` until each returns 0, and updates `deleted` after every batch.
It writes `job.progress` and checks for cancel between batches. A row behind another shows
as **Waiting**. A schedule (`every_minutes_rule`, every 2 minutes) re-enqueues the stage
while any row has waited over 2 minutes.

### 4. Action records

The built-in category of README §6.4 for the plugin's `plugin.action` audit rows. Slot 0246
replaces `audit_log_no_mutate()` (`0059_audit_log_append_only.sql`). A `DELETE` passes only
for rows with `target_kind = 'plugin'` and `action = 'plugin.action'` whose `target_id`
matches a row of `audit_log_delete_grants` with the current `txid_current()`, which the stage
inserts in the same transaction. Every other `UPDATE` or `DELETE` is still refused. The
SQLite trigger gains `WHEN NOT EXISTS (SELECT 1 FROM audit_log_delete_grants g WHERE
g.plugin_id = OLD.target_id) OR OLD.action <> 'plugin.action'`, and the stage deletes the
grant row in the same transaction. On finish the stage writes one `plugin.data_delete.finished`
row (category, counts, who, when), which is not deletable.

### 5. Slot 0246

`plugin_data_deletions` with its indexes (README §7), `audit_log_delete_grants (txid BIGINT
NOT NULL, plugin_id TEXT NOT NULL)`, the replaced trigger function, the `job_stages` row
`plugin_data_delete`; `.sqlite.sql` twin.

### 6. Web

`web/src/pages/Settings/PluginData.tsx` at `/settings/plugins/{id}/data`, linked from the
plugin page's **Data** section. It has one card per category, with its name, its `what`
sentence, "about" rows and size per table, examples and groups. Each category and group has
a checkbox. **Count exactly** starts a preview and shows "Counting…" until it is done. The
confirm dialog then lists the exact rows per table (including every table a cascade
reaches), the size and the `on_delete` sentence, and asks for a name to be typed for items
over 10,000 rows and for frozen eval sets. Below the cards are progress rows and the
history. All of it is in English and Arabic, with Arabic plural forms.

## Acceptance criteria

- **Given** a category whose table is referenced by an `ON DELETE CASCADE` key from a table
  outside it, **then** the check fails naming that table.
- **Given** the eval-sets group `ar-eval-v1` (2,909 items, 2 runs) previewed, **then** the
  counts show `eval_items` 2,909, `eval_runs` 2, `eval_sets` 1, and deleting it removes them
  in that order with no cascade larger than one page.
- **Given** 120,000 rows and `batch = 5000`, **then** 24 transactions, progress after each;
  cancelling after the tenth leaves 70,000 rows and a record saying 50,000.
- **Given** two deletions requested together, **then** the second is **Waiting** until the
  first finishes.
- **Given** the plugin's action records deleted, **then** they are gone, one new
  `plugin.data_delete.finished` row exists, and a direct `DELETE FROM audit_log` of any other
  row still fails.
- The data page loads in under a second on a database with 53 million segments (estimates
  only).

## Test plan

- Go: inventory handler and token tests on Postgres and SQLite; check tests (cascade outside,
  missing index, wrong order, unpaged delete).
- Python: the stage's drain, count, delete, cancel, crash-and-resume from `deleted`, and the
  schedule's re-enqueue.
- Migration tests for the trigger on both databases (allowed and refused deletes).
- Playwright: delete one eval set of two and check the other is untouched.
