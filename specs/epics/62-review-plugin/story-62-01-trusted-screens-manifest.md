# Story 62.01 — Trusted manifest keys for screens, actions and data, and the screen@1 schema

> Epic 62 · Phase 1 · Depends on: 54.22, 54.24 · Needed by: 62.02, 62.04, 62.05, 62.07

## Why

A first-party plugin needs to declare screens a person works in, the actions their buttons
call, and the data it owns. Panels (54.20) are read-only and open to every plugin; screens,
actions and data must be declared, checked at load, and unlockable only by Maktaba's release
signature, like the rest of `[trusted]` (`shared/plugins/manifest.schema.json:595-733`).

## Description

### 1. Manifest schema

Add to the `[trusted]` table the keys `owns`, `host_ops`, `screen`, `action` (README §5.1),
`data` (README §6.1) and `catchup` (62.11: a map from one of the plugin's own stages to a
read statement returning `subject_id`), and the optional key `db` (`"any"` or `"postgres"`,
README §8.5) on each screen and action. They inherit the table's `x-trusted-only` (line 732), so any other
manifest using them fails with `plugin_trusted_field`
(`shared/plugins/pluginmanifest/schema.go:272-273`). Copy the schema to
`pipeline/src/maktaba_pipeline/plugins/data/manifest.schema.json` as today. This story
defines the keys only; no plugin declares host ops until 62.08.

### 2. The screen schema and route allowlist

- `shared/plugins/screen.schema.json` (`screen@1`): layouts, blocks (with the `table`
  column kinds, `lines`, the `fix` button and the `file` form field), binding paths (with
  `$sel.<transcript_line>.changed`), button `then`, key allowlist and limits (README §5.2,
  §5.3). A Go reader `shared/plugins/pluginscreen` (beside `pluginpanel`) is the only reader
  the API uses.
- `shared/plugins/screen-routes.json`: per first-party plugin, its `prefixes` and the core
  paths it `replaces_core` (README §5.5).

### 3. Load-time checks

In `pluginmanifest.ValidateTrusted` (`manifest.go:236`) and its Rust, Python and TS mirrors:

- every `op` is in `host_ops`, and every `host_ops` entry is in `shared/plugins/hostops.json`
  (written from the Go registry, 62.02);
- every `statement` exists in `queries/` with the right `-- mode:`; a `reviewer` action's
  read statement has the header `-- scope: libraries $n`;
- every `undo` names an action of the plugin; every `input` is a JSON Schema of at most
  16 KiB;
- every screen parses with `pluginscreen`, binds only to its own sources, blocks and params
  (`$sel.<id>.changed` only on a `transcript_line`; other `$sel` only on `queue`, `table` or
  `lines`), and has no key clash;
- every i18n key named by a screen, action, nav entry or data category exists in
  `i18n/en.json` and `i18n/ar.json` (`manifest_missing_string`);
- every `path` starts with one of the plugin's `prefixes`; a path a core route uses
  (`web/src/serverRoutes.tsx`, exported to `shared/plugins/core-routes.json` by a web test) is
  allowed only when listed in `replaces_core`;
- the `data` checks of README §6.1 that need no database (owns coverage, statement modes,
  the delete template); the database checks run in 62.05.

### 4. Fixtures

Valid: `shared/plugins/testdata/manifests/valid/trusted_screens.toml`. Invalid:
`trusted_screen_untrusted.toml`, `trusted_screen_bad_path.toml`,
`trusted_screen_core_path.toml` (a core path not in `replaces_core`),
`trusted_action_unknown_op.toml`, `trusted_screen_key_clash.toml`,
`trusted_screen_missing_ar.toml`, `trusted_data_uncovered_table.toml`,
`trusted_reviewer_statement_unscoped.toml`.

## Acceptance criteria

- **Given** a release-embedded manifest with valid screens, actions and data, **then** it
  loads and `firstparty.Plugins()` lists them.
- **Given** the same keys in a third-party package, **then** `plugin_trusted_field` naming
  `trusted.screen`.
- **Given** a screen at `/review/similar` with `/review/similar` in `replaces_core`, **then**
  it loads; without it, `manifest_bad_screen` names the core route.
- **Given** `$sel.line.changed` where `line` is a `transcript_line`, **then** it loads; on a
  `queue`, `manifest_bad_screen`.
- The four validators agree on every fixture.

## Test plan

- Go table tests over the fixtures; `pluginscreen` parser tests for every block, binding form
  and limit; the Rust, Python and TS suites over the same fixtures.
- `tools/plugins/bundle.py` refuses a bundle whose screens fail.
