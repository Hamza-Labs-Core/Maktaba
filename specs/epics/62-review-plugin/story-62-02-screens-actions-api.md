# Story 62.02 — Screens and actions API: host operations, scopes, uploads, downloads and audit

> Epic 62 · Phase 1 · Depends on: 62.01, 62.03 · Needed by: 62.04, 62.05, 62.08

## Why

A screen is only useful if its buttons do something, and the server alone must decide who may
do it. Today each review handler checks `IsAdmin` itself (`gate()`,
`api/internal/handlers/review/access.go:17`) and nothing is audited. The statement executor
knows one library per call (`statements.Scope`,
`api/internal/plugins/statements/statements.go:91-101`), but a person's screen spans every
library they may write to.

## Description

### 1. Endpoints

- `GET /api/plugin-screens`, `GET /api/plugins/{id}/screens/{screen}?lang=`,
  `POST /api/plugins/{id}/actions/{name}` (README §5.3, §5.5).
- `POST /api/plugins/{id}/uploads`: multipart, one file, at most 8 MiB, `text/csv`; stored
  under `<data>/plugins/uploads/<id>/<upload_id>` for 10 minutes, readable only by the
  uploader's next action; `plugin_upload_invalid` otherwise.
- `GET /api/plugins/{id}/downloads/{token}`: a token from an op, signed with the API's URL
  signer, bound to the user, valid 5 minutes, used once; it streams what the op registered.
- `GET /api/capabilities` gains `plugin_screens: "on"`.

All home-only (`api/internal/router/placement.go`) and a parental surface
(`api/internal/parental/surfaces.go`).

### 2. Host-op registry (`api/internal/plugins/hostops/`)

A closed Go map of `Op{Input, Writes bool, Runner bool, Libraries func(ctx, in) ([]uuid,
error), Run func(ctx, caller, in) (result, undoArgs, error)}`. `Libraries` resolves the
libraries an op touches from ids on the server; an op with none is admin-only. `Runner`
marks the ops a plugin's runner may call through `trusted/hostop` (62.09). This story ships
the registry with test ops only; the review ops come in 62.08 and 62.09.
`tools/plugins/hostops_export.go` writes `shared/plugins/hostops.json` (CI checks it).

### 3. Scopes

- **Session scope:** `statements.Scope` gains `Libraries []string` and an `Invocation` of
  `session:<user id>`. A statement header `-- scope: libraries $n` binds the set as a uuid
  array compared with `= ANY($n)`; nil (an admin) binds every library. The executor refuses a
  session call to a statement without that header, and refuses `subject` and `library`
  scope kinds in a session call.
- **Inventory scope:** the kind `inventory`. The plugin API never serves a statement with
  it, for any token, because `Tokens.Mint` only mints for plugin stages
  (`api/internal/plugins/tokens.go:225-233`). Only the core stage `plugin_data_delete` runs
  such statements, directly from the release bundle (62.05).
- `tools/plugins/scope_tables.toml` gains `eval_sets` and `eval_runs` under `[home]`,
  `eval_items` (`library_id = "library"`, `video_id = "subject"`) and `review_fix_runs`
  (`library_id = "library"`), `plugin_data_deletions` under `[home]` `catalog_only`.

### 4. The order of checks and the audit

README §5.4: signed in, plugin on (`409 plugin_off`), role (`403 plugin_action_forbidden`),
input (`422 plugin_action_invalid`), libraries (`403 plugin_action_library`), then run. Each
write writes one `audit_log` row (category `data`, action `plugin.action`, `target_kind =
'plugin'`), in the op's transaction where it has one, with ids and counts only.

### 5. Limits

Body 64 KiB; answer 1 MiB; 200 rows a page; 20 actions a second per user (burst 40), `429`
beyond.

## Acceptance criteria

- **Given** the plugin off, **then** every action answers `409 plugin_off` with
  `component_off:review.words`, and nothing is written.
- **Given** a reviewer with `write` on A only listing through a session-scoped statement,
  **then** only A's rows come back; calling an op on B's id answers `403
  plugin_action_library` with no audit row.
- **Given** a session call to a statement without a `libraries` header, **then** the executor
  refuses it.
- **Given** an inventory-scope statement called through the plugin API (a screen action or a
  runner token), **then** it is refused.
- **Given** a 9 MiB upload, **then** `plugin_upload_invalid`; an `upload_id` of another user
  is refused.
- **Given** a download token used twice or after 5 minutes, **then** `404`.

## Test plan

- Go: `actions_test.go` over every check; a role matrix over every action of every embedded
  first-party plugin (admin, reviewer in and out of scope, viewer, no session); executor tests
  for the session and inventory scopes on Postgres and SQLite; upload and download tests.
- Audit payloads scanned for the fixture's Arabic words (none may appear).
