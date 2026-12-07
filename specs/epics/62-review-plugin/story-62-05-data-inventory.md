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

`[trusted] owns` and `[[trusted.data]]` as README §6.1. `delete` is an ordered list of
statements, leaf tables first. Each table has an ungrouped statement and, for a category
with groups, a grouped one (`_group`). Each deletes at most `$1` rows of one table in
primary-key order after a keyset cursor `$2`, with `RETURNING` the deleted keys, under the
`inventory` scope.

The checks of README §6.1 run in `tools/plugins/statements_build.py check` against the
migrated CI databases:

- coverage of `owns`;
- the keyset template, with no `IS NULL OR` form;
- the **cascade walk** over `pg_constraint` (and `pragma_foreign_key_list` on SQLite), which
  refuses a category whose `CASCADE` or `SET NULL` foreign keys reach a table outside it;
- a composite index (group column, primary key) behind every grouped delete. The slot adds
  `eval_items (eval_set_id, id)` and any other a category needs; `word_flags_queue_idx`
  `(library_id, status, priority)` does not qualify;
- leaf-first order.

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

**Running a plugin's statements without a token.** `Tokens.Mint` refuses a job whose stage
is not a plugin's (`api/internal/plugins/tokens.go:225-233`), so the core stage gets no
plugin API token. It does not need one. The worker reads each statement's text from the
release bundle through `pipeline/src/maktaba_pipeline/plugins/firstparty.py` (the
`firstparty.json` the runner verifies) and runs it itself.

- **Postgres:** each transaction begins with `SET LOCAL ROLE maktaba_fp_<plugin>`.
- **Role unusable:** if `role_usable` (`pipeline/src/maktaba_pipeline/plugins/native.py:483`)
  says this machine cannot take the role (the case a stage meets as `role_unusable`, :461),
  the deletion does not fall back to the worker's rights. The row goes `failed` with
  `plugin_role_unusable`, and the page offers **Try again**.
- **SQLite:** no roles, so the statements run as the worker.
- **Built-in categories** (62.06) and action records are core SQL and run as the worker.

### 3. The core stage `plugin_data_delete`

Subject `catalog`, pool `cpu`, run by the worker (not the plugin), so it runs while the
plugin is off. The queue keeps one live job per subject and stage, so the job carries no
arguments: it drains `plugin_data_deletions` rows in `requested_at` order, one at a time.
It takes no row lock: one live job per subject and stage already serialises it, and SQLite
has no `SKIP LOCKED`.

- For a `counting` row it runs each item's `count` statement per table and moves the row to
  `previewed`.
- For a `queued` row it runs the item's delete statements in order with `$1 = batch` and
  `$2` = the stored cursor until each returns 0. After every batch it updates `deleted` and
  `cursor` (the table and the largest key returned), so a restart resumes there.

It writes `job.progress` and checks for cancel between batches. A row behind another shows
as **Waiting**. A request made while the job is running sets `rerun_requested` on it, so a
follow-up job runs (`engine/enqueue.py:19`, `0088_processing_jobs_subjects.sql:423-432`). The
drainer also checks once more before it returns.

### 4. Action records

The built-in category of README §6.4 for the plugin's `plugin.action` audit rows. Slot
0246 changes `audit_log`'s guard (`0059_audit_log_append_only.sql`) as README §6.4 says:

- **Postgres:** the replaced `audit_log_no_mutate()` raises on every `UPDATE`. On `DELETE`
  it returns `OLD` only for a row with `target_kind = 'plugin'` and
  `action = 'plugin.action'` whose `target_id` has a grant in `audit_log_delete_grants` for
  `txid_current()`, and raises otherwise.
- **SQLite:** `audit_log_no_delete_trg` is dropped and created again with
  `WHEN NOT (OLD.target_kind = 'plugin' AND OLD.action = 'plugin.action' AND EXISTS (…grant
  for OLD.target_id…))`, because 0059 created it with `IF NOT EXISTS`. The update trigger
  stays.
- **Grants:** `INSERT` and `DELETE` on `audit_log_delete_grants` go to `maktaba_worker`
  and to no plugin role. That is not the protection: the home's processes log in as the
  database owner (`tools/plugins/roles.py:8-10`), who bypasses grants. The protection is
  the binding to `txid_current()`. A grant opens deletes only in the transaction that wrote
  it. The stage inserts the grant, deletes one batch and deletes the grant in that one
  transaction, so no other transaction can use a grant. On SQLite the same holds because it
  has a single writer and the grant never outlives the transaction.
- **Paging:** batches are keyset by `(occurred_at, id)` (README §6.4), with the cursor
  `{item, table, last_id, last_at}`. The existing `audit_log_target` index
  (`0054_audit_log.sql:61-63`, `target_kind, target_id, occurred_at DESC`, also on SQLite)
  serves the range, so no index is added to the largest append-only table.

On finish the stage writes one `plugin.data_delete.finished` row (category, counts, who,
when), which is not deletable.

### 5. Slot 0246

`plugin_data_deletions` with its `cursor` column and indexes (README §7),
`audit_log_delete_grants (txid BIGINT NOT NULL, plugin_id TEXT NOT NULL)` with its grants
to the worker role only, the replaced trigger function and recreated SQLite trigger, the
composite indexes the review categories need, the `job_stages` row `plugin_data_delete`;
`.sqlite.sql` twin.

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
- **Given** 30,000 action records, **then** they are deleted in batches whose `EXPLAIN`
  shows a range scan of `audit_log_target`, and a crash mid-way resumes with no row missed.
- **Given** the plugin's action records deleted, **then** they are gone, one new
  `plugin.data_delete.finished` row exists, and a direct `DELETE FROM audit_log` of any other
  row still fails, and every `UPDATE` of `audit_log` still fails.
- **Given** the plugin's role unusable on this machine, **then** the deletion goes `failed`
  with `plugin_role_unusable` and deletes nothing as the worker.
- **Given** a crash after batch 7 of a 120,000-row table, **then** the next job resumes at
  the stored cursor and the query plan of each batch is an index range scan from the cursor.
- The data page loads in under a second on a database with 53 million segments (estimates
  only).

## Test plan

- Go: inventory handler and token tests on Postgres and SQLite; check tests (cascade outside,
  missing composite index, wrong order, an `IS NULL OR` template, a delete without a cursor).
- Python: the stage's drain, count, delete, cancel, crash-and-resume from `cursor`, the
  follow-up job after `rerun_requested`, the `SET LOCAL ROLE` path and the role-unusable
  refusal.
- Postgres: `EXPLAIN` of each grouped and ungrouped delete shows an index scan on 1 million
  fixture rows.
- Migration tests for the trigger on both databases: an allowed delete, a delete with no
  grant, a delete of another action, any update, and a grant left from another transaction.
- Playwright: delete one eval set of two and check the other is untouched.
