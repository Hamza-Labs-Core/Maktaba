# Story 62.06 — The itemised view for every plugin; removing a plugin never deletes

> Epic 62 · Phase 2 · Depends on: 62.05, 54.07 · Needed by: 62.12

## Why

Removing a third-party plugin with "delete its data" runs `Lifecycle.Purge`
(`api/internal/plugins/purge.go:25-59`): it reverts writes, deletes `plugin_data`, open
`plugin_suggestions` and `plugin_health`, and removes the artifacts folder, all in one step.
The dialog says only "Its data and settings are deleted, and {n} changes it made are undone
where no one changed them since." (`plugins.remove.purge_body`, `web/src/i18n/en.json:8176`,
`web/src/pages/Settings/PluginPage.tsx:529`). Its `{n}` is every write not yet reverted
(`api/internal/plugins/views.go:298`), including those someone changed since, which will not
be undone. Grants, invocations, lineage, compute usage and decided suggestions stay behind
without a word.

## Description

### 1. Built-in categories

`api/internal/plugins/inventory/builtin.go` declares, for every plugin, the categories of
README §6.4, each with a count, examples and a delete, computed from the core's tables:
`plugin_data` grouped by `subject_kind` and `key` (`bytes` column), the artifacts folder
walked by kind, `plugin_suggestions` by status, `plugin_writes` by state and target,
`plugin_health`, `plugin_invocations`, `plugin_compute_usage`, `plugin_write_lineage`,
`rules.plugins.<id>` settings and `plugin_grants`. They appear in
`GET /api/plugins/{id}/data` under `builtin`, for third-party and first-party plugins
alike, and go through the same preview, token, job and record as 62.05.

### 2. Changes it made

- `Revert` (`purge.go:119`) gains a dry-run that classifies each unreverted write as
  **revertible** (the target still holds the plugin's value, `revertOne`'s test at
  `purge.go:187`) or **changed since**.
- `GET /api/plugins/{id}/writes?state=revertible|changed|undone` lists them with the
  subject's title and the field.
- The data page shows the three numbers by target; **Undo its changes** reverts the
  revertible ones (`POST /api/plugins/{id}/writes/revert`, existing); a changed-since write
  is never touched. The `plugin_writes` record rows can be deleted only after undo or
  explicitly as "forget these records".
- `Detail.Writes` (`views.go:137`) is split into `writes_revertible` and
  `writes_changed`.

### 3. Files

An artifact file still referenced by a live row (a `subtitle_files` row the plugin wrote,
an artwork path) is listed with that row and is deleted only together with undoing that
change; unreferenced files can be deleted on their own.

### 4. Removal never deletes

- `DELETE /api/plugins/{id}?purge=true` answers `409 plugin_delete_itemised` with the data
  page's path; `DELETE /api/plugins/{id}` removes and keeps everything.
- `POST /api/plugins/{id}/rollback?clear_data=true` first needs a `confirm` token from a
  preview of what clearing deletes (`plugin_data` of the newer `data_version`).
- The removal dialog loses the "purge" choice; it says "Its data, what it changed and its
  settings stay. You can see and delete them, item by item, on its Data page." with a link.
- Settings → Plugins lists **Removed, data kept** for plugin ids that have rows in any
  built-in category but no `plugin_installs` row, each linking to its data page.
- Removal runs no migration: no goose down, no `__migrate` stage. A test compares the
  schema and row counts of every table before and after removal.

## Acceptance criteria

- **Given** a third-party plugin with 40 writes of which 7 were changed since by a person,
  **then** its data page shows 33 revertible and 7 changed since, and undo reverts 33.
- **Given** `DELETE /api/plugins/{id}?purge=true`, **then** `409 plugin_delete_itemised` and
  nothing is deleted.
- **Given** a removed plugin with `plugin_data` rows, **then** it is listed under Removed,
  data kept, and deleting its stored data clears the entry.
- **Given** a subtitle file the plugin wrote and still in use, **then** deleting files skips
  it and the preview says why.

## Test plan

- Go: `purge_test.go` grows dry-run classification cases; `admin_test.go` for the 409 and
  the rollback token; `builtin_test.go` per category on Postgres and SQLite.
- Web: `PluginPage.test.tsx` (the new dialog text, no purge choice), `PluginData.test.tsx`
  with a third-party fixture.
- Playwright: install the SDK's example plugin, run it on the demo library, change one of its
  titles by hand, remove it, and check the data page's numbers and the undo.
