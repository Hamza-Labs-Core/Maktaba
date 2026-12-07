# Story 62.01 — Trusted manifest keys for screens and actions, and the screen@1 schema

> Epic 62 · Phase 1 · Depends on: 54.22, 54.24 · Needed by: 62.02, 62.04, 62.05, 62.07

## Why

A first-party plugin needs to declare screens a person works in and the actions their
buttons call. Panels (54.20) are read-only and open to every plugin; screens and actions
must be declared, checked at load, and unlockable only by Maktaba's release signature, like
the rest of `[trusted]` (`shared/plugins/manifest.schema.json:595-733`).

## Description

### 1. Manifest schema

Add to the `[trusted]` table of `shared/plugins/manifest.schema.json` the keys `owns`,
`host_ops`, `screen` and `action` exactly as in the epic README §5.1. They inherit the
table's `x-trusted-only` (line 732), so any non-trusted manifest using them fails with
`plugin_trusted_field` (`shared/plugins/pluginmanifest/schema.go:272-273`). Copy the schema
to `pipeline/src/maktaba_pipeline/plugins/data/manifest.schema.json` as today.

### 2. The screen schema

New `shared/plugins/screen.schema.json` (`screen@1`), embedded like `panel.schema.json`:
layouts, the block table, the binding-path grammar, button `then` values, key allowlist and
limits of README §5.2. A Go reader `shared/plugins/pluginscreen` (beside
`pluginpanel`) parses a document into typed blocks and is the only reader the API uses.

### 3. Load-time checks

In `pluginmanifest.ValidateTrusted` (`shared/plugins/pluginmanifest/manifest.go:236`) and its
Rust, Python and TS mirrors (`plugind/crates/pluginmanifest/src/lib.rs`,
`pipeline/src/maktaba_pipeline/plugins/manifest.py`, `tools/plugin-sdk/js/src/manifest.ts`):

- every `op` is listed in `host_ops`, and every `host_ops` entry is in the Go registry
  (62.02) — the registry's names are exported to `shared/plugins/hostops.json` for the
  non-Go validators;
- every `stage` of a `job` action is one of the plugin's `[[stage]]` names;
- every `statement` exists in the plugin's `queries/` with the right `-- mode:`; an action
  with `role = "reviewer"` and a read statement must have a `viewer_libraries` scope;
- every `undo` names an action of the same plugin;
- every `input` file is a valid JSON Schema (draft 2020-12, at most 16 KiB);
- every screen file parses with `pluginscreen`, binds only to its own `sources`, blocks and
  `params` (`$sel.q` must name a `queue` or `table`), and uses no key twice;
- every i18n key named by a screen, action or nav entry exists in `i18n/en.json` and
  `i18n/ar.json` (`manifest_missing_string`);
- every `path` starts with a prefix `shared/plugins/screen-routes.json` gives the plugin, and
  no two screens share a path.

Errors: `manifest_bad_screen`, `manifest_bad_action`, `manifest_missing_string`, each with
the JSON path, registered in `shared/api/problems.json` with English and Arabic titles.

### 4. Fixtures

Valid: `shared/plugins/testdata/manifests/valid/trusted_screens.toml` with two screens and
four actions. Invalid: `invalid/trusted_screen_untrusted.toml` (screens in a third-party
manifest), `invalid/trusted_screen_bad_path.toml`, `invalid/trusted_action_unknown_op.toml`,
`invalid/trusted_action_foreign_stage.toml`, `invalid/trusted_screen_key_clash.toml`,
`invalid/trusted_screen_missing_ar.toml`.

## Acceptance criteria

- **Given** a release-embedded manifest with valid screens and actions, **when** the API
  loads the bundle, **then** it is accepted and the screens are listed by
  `firstparty.Plugins()`.
- **Given** the same keys in a third-party package, **when** it is installed from a file,
  **then** the install fails with `plugin_trusted_field` naming `trusted.screen`.
- **Given** a screen whose button binds `KeyJ` while the screen has a `queue` block,
  **then** `manifest_bad_screen` names the clash.
- **Given** a screen label with an English string and no Arabic one, **then**
  `manifest_missing_string` names the key and `ar`.
- The four validators agree on every fixture.

## Test plan

- Go: `shared/plugins/pluginmanifest` table tests over the fixtures; `pluginscreen` parser
  tests (every block, every binding form, every limit).
- Rust, Python, TS: the shared fixture suite each validator already runs.
- CI: `tools/plugins/bundle.py` refuses to build a bundle whose screens fail.
