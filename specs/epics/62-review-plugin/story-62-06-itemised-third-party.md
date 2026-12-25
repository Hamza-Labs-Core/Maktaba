# Story 62.06 — The itemised view for every plugin; no route deletes on removal

> Epic 62 · Phase 2 · Depends on: 62.05, 54.07 · Needed by: 62.11

## Why

Two routes delete a plugin's data as part of removing it:
`DELETE /api/plugins/{id}?purge=true` (`api/internal/handlers/plugins/admin.go:635-668`) and
`DELETE /api/components/{id}?purge=true`
(`api/internal/handlers/components/components.go:313-330`, which calls `PurgePlugin`,
`api/internal/components/settings.go:177-182`). Both reach `Lifecycle.Purge`
(`api/internal/plugins/purge.go:25-59`), which reverts writes and deletes `plugin_data`,
open suggestions, health and the artifacts folder in one step. The dialog's one sentence
(`plugins.remove.purge_body`, `web/src/i18n/en.json:8176`) counts every unreverted write
(`api/internal/plugins/views.go:298`), including those someone changed since, which will not
be undone.

## Description

### 1. Built-in categories

`api/internal/plugins/inventory/builtin.go` declares the categories of README §6.4 for every
plugin, each with an estimate, an exact count for previews, examples and a paged delete run
by `plugin_data_delete`. The **Settings** category lists the plugin's declared sections: for
first-party plugins `[trusted] settings` (`rules.word_review` for review), and for
third-party plugins `rules.plugins.<id>`. Resetting it calls `Components.ResetSettings`
(`settings.go:111`) for exactly those keys.

### 2. Changes it made

- `Revert` (`purge.go:119`) gains a dry run that classifies each unreverted write as
  **revertible** (the target still holds the plugin's value, the test `revertOne` uses at
  `purge.go:187`) or **changed since**.
- `GET /api/plugins/{id}/writes?state=revertible|changed|undone` lists them.
- **Undo its changes** reverts the revertible ones through the existing
  `POST /api/plugins/{id}/writes/revert`; changed-since writes are never touched.
- `Detail.Writes` (`views.go:137`) splits into `writes_revertible` and `writes_changed`.

### 3. Files

An artifact file still referenced by a live row is listed with that row and goes only with
undoing that change; unreferenced files can be deleted on their own.

### 4. No route deletes on removal

- `DELETE /api/plugins/{id}?purge=true` and `DELETE /api/components/{id}?purge=true`, for any
  component whose id is a plugin's (`components.IsPlugin`) or that names a `plugin` in the
  catalog (`review.words` after 62.07), answer `409 plugin_delete_itemised` with the data
  page's path, and delete nothing. `purge=true` on a component that is not a plugin's keeps
  its Epic 51 meaning (its settings).
- `POST /api/plugins/{id}/rollback?clear_data=true` needs a confirm token from a preview of
  what clearing deletes.
- The removal dialog drops the purge choice: "Its data, what it changed and its settings
  stay. You can see and delete them, item by item, on its Data page."
- Settings → Plugins lists **Removed, data kept** for plugin ids with rows in any built-in
  category and no `plugin_installs` row.
- Removal runs no migration: a test compares schema and row counts of every table before and
  after.

## Acceptance criteria

- **Given** a third-party plugin with 40 writes, 7 of them changed since by a person,
  **then** its data page shows 33 revertible and 7 changed since, and undo reverts 33.
- **Given** either purge route for a plugin component, **then** `409 plugin_delete_itemised`
  and nothing is deleted or reset.
- **Given** a removed plugin with `plugin_data` rows, **then** it is listed under Removed,
  data kept, until they are deleted.
- **Given** the review plugin's Settings category reset, **then** `rules.word_review` returns
  to defaults and no other section changes.

## Test plan

- Go: `purge_test.go` dry-run cases; `admin_test.go` and `components_test.go` for the 409s;
  `builtin_test.go` per category on Postgres and SQLite.
- Web: `PluginPage.test.tsx` (new dialog), `PluginData.test.tsx` with a third-party fixture.
- Playwright: the SDK example plugin run on the demo library, one of its titles changed by
  hand, removed, then its data page's numbers and the undo.
