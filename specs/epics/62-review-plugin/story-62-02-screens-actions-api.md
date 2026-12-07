# Story 62.02 — Screens and actions API: host operations, authorisation and audit

> Epic 62 · Phase 1 · Depends on: 62.01, 62.03 · Needed by: 62.04, 62.08, 62.13

## Why

A screen is only useful if its buttons do something, and the server alone must decide who
may do it. Today each review handler checks `IsAdmin` itself (`gate()`,
`api/internal/handlers/review/access.go:17`) and nothing is audited. This story gives every
first-party action one door with one set of checks.

## Description

### 1. Endpoints (`api/internal/plugins/screens/`, `api/internal/plugins/actions/`)

- `GET /api/plugin-screens`: the screens the signed-in user may open (role checked, plugin
  on), with `nav`, `path`, `apps` and the document's `version` (its digest); admins also
  get the screens of plugins that are off, with `state: "off"`.
- `GET /api/plugins/{id}/screens/{screen}?lang=`: the document with every label resolved
  in the user's language (the `lang()` rule of `api/internal/plugins/panels.go:208-210`),
  `ETag` from the digest.
- `POST /api/plugins/{id}/actions/{name}`: run the action (README §5.3).
- `GET /api/capabilities` gains `plugin_screens: "on"` while the plugin host runs.

All are home-only in `api/internal/router/placement.go` and listed as a surface in
`api/internal/parental/surfaces.go`.

### 2. Host-op registry (`api/internal/plugins/hostops/`)

A closed Go map from name to `Op{Input any, Writes bool, Libraries func(ctx, input) ([]uuid,
error), Run func(ctx, principal, input) (result, undoArgs, error)}`. `Libraries` resolves
every library the call touches from ids on the server (a flag's `library_id`, a video's
library, an eval item's `library_id`); an op whose `Libraries` returns none is admin-only.
`tools/plugins/hostops_export.go` writes the names to `shared/plugins/hostops.json` (CI
checks it is current).

### 3. The order of checks

As README §5.4: signed in, plugin on (`409 plugin_off` with the component reason), role
(`403 plugin_action_forbidden`), input schema (`422 plugin_action_invalid` with the JSON
path), libraries (`403 plugin_action_library`), then run. A reviewer's read statements get
the bind `viewer_libraries` (new scope kind in `tools/plugins/scope_tables.toml`, checked by
the 54.24 executor). Statement actions run with a 5 s `statement_timeout`; host ops keep the
timeouts they have (Find Similar's 5 s, `similar.go:31`).

### 4. Audit

Every write (host op with `Writes`, write statement, job action) writes one `audit_log` row
in the same transaction as the write where the op has one, otherwise right after: category
`data`, action `plugin.action`, `target_kind = 'plugin'`, `target_id = <plugin id>`, actor,
IP, source; payload `{"action", "ids", "counts", "undo_of", "job_id"}`. No transcript text,
no free-text arguments. Helper: `actions.audit`, beside `audit` in
`api/internal/plugins/lifecycle.go:256`.

### 5. Limits

Body 64 KiB; answer 1 MiB; 200 rows a page; 20 actions a second per user (a burst of 40),
`429` beyond, so a held key cannot flood the server.

## Acceptance criteria

- **Given** the plugin off, **when** any of its actions is called, **then**
  `409 plugin_off` with `component_off:review.words`, and nothing is written.
- **Given** a user with the `review` right and `write` on library A only, **when** they
  resolve a flag in library B, **then** `403 plugin_action_library` and no `audit_log` row.
- **Given** the same user listing flags, **then** only library A's flags come back.
- **Given** an admin verifying an eval item, **then** one `audit_log` row with
  `action = 'plugin.action'` and `payload.action = 'eval.verify'`, and the `transcript_edits`
  row carries the admin's `user_id`.
- **Given** a body that fails the action's input schema, **then** `422` naming the field.
- **Given** a cloud-linked sign-in with `IsAdmin` cleared and no `review` right, **then**
  `403`.

## Test plan

- Go: `actions_test.go` table over every check and every error; a role matrix test like
  `review_roles_test.go` that walks every action of every embedded first-party plugin with
  an admin, a reviewer in scope, a reviewer out of scope, a viewer and no session.
- Go: `hostops_test.go`, each op's `Libraries` against fixtures.
- Postgres and SQLite: audit rows written and never holding text (a test scans payloads for
  the fixture's Arabic words).
- Load: 50 actions a second for a minute against a home fixture; p95 under 150 ms for
  statement and host reads.
