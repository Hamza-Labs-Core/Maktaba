# Epic 62: Review & correct, Maktaba's own review plugin, with interactive screens and a data inventory

> **Status:** spec (2026-12-06). **Where:** `plugins/first-party/review/` (new), `shared/plugins/manifest.schema.json`, `shared/plugins/screen.schema.json` (new), `shared/plugins/pluginmanifest/`, `api/internal/plugins/` (screens, actions, inventory), `api/internal/handlers/plugins/admin.go`, `api/internal/handlers/review/`, `pipeline/src/maktaba_pipeline/engine/stages/word_check.py`, `pipeline/src/maktaba_pipeline/transcript/rules.py`, `pipeline/src/maktaba_pipeline/ml/eval_sample.py`, `web/src/pages/review/`, `web/src/pages/Settings/PluginPage.tsx`, `web/src/components/PluginScreen/` (new), `shared/db/migrations/` (one additive slot).
>
> **Builds on:**
> - [Epic 54](../54-plugins/README.md): the trusted manifest (54.22), named statements (54.24), panels (54.20), lifecycle and purge (54.07), grants (54.08), Maktaba-published plugins (54.46, 54.48);
> - [Epic 52](../52-transcript-word-review/README.md): word flags, `transcript_edits`, undo, the `/review` queue, the Remote apps' review screens (52.13);
> - [Epic 61](../61-speech-search-training/README.md): the Listen-and-Correct Studio, Find Similar, correction rules, eval sets (61.02 to 61.04);
> - [Epic 51](../51-configurable-components/README.md): the `review.words` component and its switch.
>
> **Wiki:** [epic-62-review-plugin.md](../../../docs/wiki/epics/epic-62-review-plugin.md).

## 1. Why

Reviewing and correcting transcripts is a large feature that today lives in Maktaba's core:
seven web pages under `/review`, more than 30 API routes in `api/internal/handlers/review/`, a core
stage (`word_check`), and a correction-rule pass hard-wired into the transcription plugin's
commit. It cannot be turned off as a whole (the `review.words` component stops only the
stage; the routes are exempt from `component_off`), and its data cannot be seen or removed
as a whole.

This epic moves the feature into a first-party plugin, `tv.maktaba.review` ("Review &
correct"), and adds the two rights a first-party plugin needs for it and no third-party plugin
gets:

- **Right A, interactive screens as data.** A plugin declares screens (a clip player, an
  editable transcript line with flagged words, a word picker, queues, forms and action
  buttons) as JSON. Maktaba's own app code draws them, exactly as it draws panels today. The
  buttons call actions the plugin declares; the server authorises and audits each one.
- **Right B, a declared data inventory.** A plugin lists every kind of data it owns, with a
  named count statement and a named delete statement for each, so the app can show exactly
  what exists (counts, sizes, examples) and let the user delete any part of it.

Two rules hold across the epic:

1. **A user may delete any data, but the app first says exactly what it is.** Deleting is
   itemised, previewed with exact counts, run as a batched job with progress, and audited.
2. **Removing a plugin never deletes data.** Turning a plugin off or removing it hides its
   screens and parks its jobs; it never deletes rows or files and never runs a migration
   that removes data or schema. Deleting data is a separate, optional, itemised choice,
   available while the plugin is on, off or removed. Installing the plugin again resumes
   where it stopped.

The same itemised view is defined for third-party plugins, whose removal dialog today offers
"delete everything" in one line.

## 2. What exists on `main`, and the gaps

Verified on `origin/main` at `8eaf26e3e` (2026-12-06).

| Area | What exists | Gap |
|---|---|---|
| Review pages | `web/src/serverRoutes.tsx:124-132` mounts `/review`, `/review/studio[/:videoId]`, `/review/eval/:setId`, `/review/similar`, `/review/rules`, `/review/history`, `/review/vocabulary`, `/review/languages`; the nav entry is in the admin list (`web/src/components/AppShell.tsx:143`) | Hand-written React pages in the core bundle; nothing turns them off. |
| Review API | `api/internal/handlers/review/review.go:62-94` (`Mount`), routes listed at `review.go:98-116`, mounted from `api/internal/router/p6.go:454-471`; every handler calls `gate()` (`access.go:17`), which allows only `IsAdmin` (`access.go:13`) | Exempt from `component_off` (`api/internal/router/components_routes.go:99-101`); no audit log of review actions (edits are only in `transcript_edits` with `user_id` and `batch_id`). |
| Roles | `users.is_admin` only (`shared/db/migrations/0029_users.sql`); library roles `read`/`write`/`admin` in `library_acl` (`0072_library_acl_role.sql`, `api/internal/auth/authz/acl.go`) | No reviewer role: a household member who should only correct transcripts must be a full admin. |
| Word check | Core stage `word_check` (`pipeline/src/maktaba_pipeline/engine/stages/registry.py:45`, `word_check.py`), reached by the edge in `plugins/first-party/transcription/manifest.toml:68`; component `review.words` has no `plugin` (`shared/components/catalog.toml:315-326`) | Not in any plugin. |
| Correction rules | `apply_correction_rules` runs inside the transcript commit, in `plugins/first-party/transcription/src/maktaba_fp_transcription/stages/transcribe.py:1436` and `second_listen.py:370` (`maktaba_pipeline/transcript/rules.py:291`) | Review logic inside the transcription plugin; cannot pause with review. |
| Find Similar apply | `POST /api/review/similar/apply` applies at most 500 items in one request (`api/internal/handlers/review/similar.go:30`, `MaxApplySimilarItems`), one `batch_id` | A mistake found 20,000 times needs 40 requests; no progress, no record of the run. |
| Eval set | `maktaba-pipeline ml eval-sample --persist` (`pipeline/src/maktaba_pipeline/ml/cli.py:28-60`, `persist_eval_set` at `ml/eval_sample.py:619`) | CLI only. An existing home already holds the set `ar-eval-v1` with 2,909 pending clips. |
| Panels | Read-only blocks `kv`, `badges`, `chips`, `table`, `markers`, `image`, `text` (`shared/plugins/panel.schema.json:21`), drawn natively by every app (`web/src/components/PluginPanel/PluginPanel.tsx`, `apps/apple/MaktabaKit/Sources/MaktabaKit/PluginPanels.swift`, `apps/android/core/.../ui/PluginPanel.kt`) | Nothing interactive; a plugin has no way to declare an action a person can press. |
| Trusted manifest | `[trusted]` table (`shared/plugins/manifest.schema.json:595-733`, `x-trusted-only` at :732), enforced in `shared/plugins/pluginmanifest/schema.go:272-273` (`plugin_trusted_field`); read only from the release bundle (`api/internal/plugins/firstparty/firstparty.go`, `ValidateTrusted` at `pluginmanifest/manifest.go:236`) | No key for screens, actions or data. |
| Removal and purge | `DELETE /api/plugins/{id}?purge=true` (`api/internal/handlers/plugins/admin.go:635-668`) reverts writes and deletes `plugin_data`, open `plugin_suggestions`, `plugin_health` and the artifacts folder in one step (`api/internal/plugins/purge.go:25-59`); Maktaba's own plugins refuse purge with `plugin_data_kept` (`admin.go:550-582`) | One sentence describes the deletion (`plugins.remove.purge_body`, `web/src/i18n/en.json:8176`; `PluginPage.tsx:529`). Its `{n}` counts every unreverted write (`api/internal/plugins/views.go:298`), not the ones still revertible. Grants, invocations, lineage, compute usage and decided suggestions are left behind silently. |

## 3. Goals and non-goals

### Goals

1. **One switch for review.** `tv.maktaba.review` owns the review screens, actions, stages
   and data. Off or removed: screens hidden, routes answer `plugin_off`, jobs parked, data
   kept. On again: everything resumes, including the parked jobs.
2. **Screens are data, drawn by Maktaba.** No plugin code runs in any app. A screen is a JSON
   document of blocks from a fixed set; each block is a Maktaba component.
3. **Every action is authorised and audited on the server.** The app never decides who may
   do what. Each action names its role; each write is written to `audit_log`.
4. **A reviewer role.** A home admin can give a user the review right without making them an
   admin; that user may review only the libraries they may write to.
5. **Exactly what data exists, and delete any part of it.** Counts, sizes and examples per
   category; a preview with exact numbers before any delete; batched delete jobs with
   progress and an audit record.
6. **Removal never deletes.** For every plugin, first-party and third-party.
7. **Nothing is lost in the move.** Every existing table and row stays where it is,
   `ar-eval-v1` included; URLs keep working; migrations are additive only.
8. **English and Arabic, right-to-left, keyboard-first and accessible**, as the current pages
   are (physical `KeyboardEvent.code` shortcuts, `<bdi>` isolation, `review.*` strings in both
   languages).

### Non-goals

- **No third-party screens or actions.** Third-party panels stay read-only; every new
  manifest key here is `x-trusted-only`.
- **No plugin code in the apps,** ever: no scripts, no HTML, no expressions beyond the fixed
  binding paths of §5.3.
- **The ML training CLI stays outside the plugin:** `eval-asr`, `export-asr`,
  `export-embedder`, `eval-embedder`, `import-model`, `compare`, and `/api/ml/*`
  (`api/internal/handlers/ml/handler.go:85-89`) are unchanged. Only building an eval set gets
  a button; the `ml eval-sample` command stays and calls the same function.
- **No rewrite of review logic.** The Go handlers become host operations (§5.4) behind the
  plugin's actions; the pipeline functions move into the plugin's package unchanged.
- **The video page's own word fix** (`WordPicker` in `VideoDetail.tsx`,
  `POST /api/videos/{id}/transcript/words`, Epic 52 story 52.12) and the edit ledger
  `transcript_edits` with `carry_over` stay with the transcript (see open question Q4).
- **Language packs** (`/review/languages`, Epic 51 components `lang.*`) move to Settings →
  Components, not into the plugin: they are components, not review data.
- **TV and Player apps draw no screens.** Screens are a workstation feature.

## 4. Design overview

```
 manifest.toml [trusted]            ui/screens/*.json            queries/*.sql
   screen / action / data  ───────►  screen@1 documents  ◄──────  named statements
          │                                │                         (count, delete,
          ▼                                ▼                          list, write)
  api/internal/plugins/screens   GET /api/plugin-screens             │
  api/internal/plugins/actions   POST /api/plugins/{id}/actions/{a} ─┤── host ops (Go)
  api/internal/plugins/inventory GET /api/plugins/{id}/data          │── queue jobs
                                 POST /api/plugins/{id}/data/delete ─┘
          │
          ▼
  web/src/components/PluginScreen (blocks: queue, clip_player, transcript_line,
  word_picker, actions, form, table, progress, …), Remote apps later (62.13)
```

## 5. Right A: interactive screens as data

### 5.1 Manifest keys (all inside `[trusted]`, so all `x-trusted-only`)

```toml
[trusted]
# … the keys of 54.22 …
owns     = ["word_flags", "correction_rules", "eval_sets", "eval_items",
            "vocabulary", "vocab_pairs", "review_fix_runs"]      # Right B, §6
host_ops = ["review.resolve_flag", "transcript.apply_edit", "transcript.undo",
            "transcript.undo_batch", "clip.sign_flag", "clip.sign_segment",
            "review.similar_search", "review.corrections_export",
            "review.library_settings"]

[[trusted.screen]]
id    = "queue"                          # ^[a-z][a-z0-9_-]{0,31}$, unique in the plugin
path  = "/review"                        # route in the apps; see §5.5
file  = "ui/screens/queue.json"          # a screen@1 document
role  = "reviewer"                       # "admin" | "reviewer"
apps  = ["web"]                          # "web" | "remote-apple" | "remote-android"
nav   = { section = "manage", label = "screen.queue.nav", icon = "check", order = 10,
          badge = "summary.open" }       # nav is optional; badge names a read action's field

[[trusted.action]]
name    = "flags.resolve"                # ^[a-z][a-z0-9_]*(\.[a-z][a-z0-9_]*)*$, up to 64
kind    = "host"                         # "statement" | "host" | "job"
op      = "review.resolve_flag"          # kind host: one of host_ops
role    = "reviewer"
input   = "actions/flags.resolve.json"   # JSON Schema (draft 2020-12) of the arguments
undo    = "edits.undo"                   # optional: the action that undoes this one
confirm = "confirm.apply_all"            # optional i18n key: ask before running

[[trusted.action]]
name      = "rules.list"
kind      = "statement"
statement = "review/rules_list"          # a read statement of queries/*.sql (54.24)
role      = "reviewer"
input     = "actions/rules.list.json"

[[trusted.action]]
name    = "similar.fix"
kind    = "job"
stage   = "review_fix"                   # one of this plugin's [[stage]] names
subject = "catalog"                      # the job's subject kind; "catalog" is home-wide
role    = "reviewer"
input   = "actions/similar.fix.json"
confirm = "confirm.fix_run"
```

JSON Schema additions to `shared/plugins/manifest.schema.json`, under `[trusted]`
(`additionalProperties: false` throughout, error code `manifest_bad_screen`,
`manifest_bad_action` or `manifest_bad_data`):

```json
"owns":     {"type": "array", "maxItems": 100, "uniqueItems": true,
             "items": {"type": "string", "pattern": "^[a-z][a-z0-9_]{0,62}$"}},
"host_ops": {"type": "array", "maxItems": 64, "uniqueItems": true,
             "items": {"type": "string", "pattern": "^[a-z][a-z0-9_]*\\.[a-z][a-z0-9_.]*$"}},
"screen": {"type": "array", "maxItems": 20, "items": {
  "type": "object", "required": ["id", "path", "file", "role", "apps"],
  "properties": {
    "id":   {"type": "string", "pattern": "^[a-z][a-z0-9_-]{0,31}$"},
    "path": {"type": "string", "pattern": "^/[a-z][a-z0-9-]*(/([a-z][a-z0-9-]*|:[a-zA-Z]+))*$", "maxLength": 128},
    "file": {"type": "string", "pattern": "^ui/screens/[a-z0-9_-]+\\.json$"},
    "role": {"enum": ["admin", "reviewer"]},
    "apps": {"type": "array", "minItems": 1, "uniqueItems": true,
             "items": {"enum": ["web", "remote-apple", "remote-android"]}},
    "nav":  {"type": "object", "required": ["section", "label"], "properties": {
      "section": {"enum": ["manage", "settings"]},
      "label":   {"type": "string", "pattern": "^[A-Za-z0-9_.-]{1,100}$"},
      "icon":    {"enum": ["check", "edit", "list", "rule", "chart", "book", "settings"]},
      "order":   {"type": "integer", "minimum": 0, "maximum": 1000},
      "badge":   {"type": "string", "pattern": "^[a-z][a-z0-9_.]{0,63}$"}}}}}},
"action": {"type": "array", "maxItems": 100, "items": {
  "type": "object", "required": ["name", "kind", "role", "input"],
  "properties": {
    "name":      {"type": "string", "maxLength": 64, "pattern": "^[a-z][a-z0-9_]*(\\.[a-z][a-z0-9_]*)*$"},
    "kind":      {"enum": ["statement", "host", "job"]},
    "statement": {"type": "string", "pattern": "^[a-z][a-z0-9_/-]{0,127}$"},
    "op":        {"type": "string"},
    "stage":     {"type": "string", "pattern": "^[a-z][a-z0-9_]{0,39}$"},
    "subject":   {"enum": ["video", "library", "catalog"]},
    "role":      {"enum": ["admin", "reviewer"]},
    "input":     {"type": "string", "pattern": "^actions/[a-z0-9_.-]+\\.json$"},
    "undo":      {"type": "string"},
    "confirm":   {"type": "string", "pattern": "^[A-Za-z0-9_.-]{1,100}$"}},
  "allOf": [
    {"if": {"properties": {"kind": {"const": "statement"}}}, "then": {"required": ["statement"]}},
    {"if": {"properties": {"kind": {"const": "host"}}},      "then": {"required": ["op"]}},
    {"if": {"properties": {"kind": {"const": "job"}}},       "then": {"required": ["stage", "subject"]}}]}}
```

Load-time checks beyond the schema (Go `pluginmanifest`, mirrored in Rust, Python and TS as
54.01 requires): every `op` is in `host_ops` and in the Go host-op registry; every `stage` is
the plugin's own; every `statement` exists with the right mode; every `undo` names an action
of the plugin; every `input` and screen file parses against its schema; every i18n key a
screen, action or data category names exists in both `i18n/en.json` and `i18n/ar.json`
(`manifest_missing_string`); a screen's `path` is in the route allowlist of §5.5.

### 5.2 The screen document (`screen@1`, `shared/plugins/screen.schema.json`)

```json
{
  "screen": 1,
  "title": "screen.studio.title",
  "layout": "workbench",
  "params":  {"videoId": "uuid", "setId": "uuid"},
  "sources": {
    "items":   {"action": "eval.items", "args": {"set": "$param.setId", "status": "$filter.status"}, "page": "cursor"},
    "summary": {"action": "eval.summary", "args": {"set": "$param.setId"}}
  },
  "blocks": [
    {"type": "header",  "id": "h", "source": "summary", "fields": ["verified", "pending", "hours"]},
    {"type": "filters", "id": "f", "fields": [
      {"key": "status", "kind": "select", "label": "filter.status",
       "options": [["pending", "status.pending"], ["verified", "status.verified"], ["skipped", "status.skipped"]]}]},
    {"type": "queue", "id": "q", "source": "items", "primary": "$row.video_title", "secondary": "$row.original_text",
     "dir": "$row.direction"},
    {"type": "clip_player", "id": "clip", "clip": {"action": "clip.segment", "args": {"item": "$sel.q.id"}},
     "rates": [0.75, 1, 1.25], "loop": true, "nudge_ms": 500, "autoplay": true},
    {"type": "transcript_line", "id": "line", "text": "$sel.q.text", "dir": "$sel.q.direction",
     "flags": "$sel.q.flags", "editable": true},
    {"type": "word_picker", "id": "pick", "for": "line", "candidates": "$sel.q.candidates"},
    {"type": "actions", "id": "a", "buttons": [
      {"label": "action.verify", "action": "eval.verify", "key": "Enter",
       "args": {"item": "$sel.q.id", "text": "$value.line"}, "then": "next", "tone": "primary"},
      {"label": "action.skip", "action": "eval.skip", "key": "KeyS", "args": {"item": "$sel.q.id"}, "then": "next"},
      {"label": "action.find_similar", "navigate": "similar", "args": {"q": "$sel.line.changed"}, "key": "KeyF"}]}
  ]
}
```

**Layouts:** `workbench` (list on the side, the selected item's player, line and actions in
the main area; one column under 900 px), `list` (filters over a table), `form` (one form),
`dashboard` (header and tables). The app owns spacing, colour and type.

**Blocks** (at most 20 per screen):

| Block | What it is | Bound to | Built-in keys |
|---|---|---|---|
| `header` | title, counts from a source | a source's fields | none |
| `filters` | `select`, `library-picker`, `language-picker`, `search` fields; values become `$filter.<key>` | none | `/` focuses search |
| `queue` | a list worked one item at a time; selection is `$sel.<id>` | a paged source | `J`/`↓` next, `K`/`↑` previous |
| `table` | rows with up to 8 columns, checkbox selection (`$checked.<id>`), row buttons | a paged source | `X` toggles a row |
| `clip_player` | Maktaba's clip player (from `ClipPlayer.tsx`) for a signed `/stream/clip` URL | an action returning `{url, start, end, expires_at}` | `Space` play, `Shift+Space` 0.75×, `R` replay, `L` loop, `[` `]` nudge |
| `transcript_line` | one editable line; flagged words marked with their reasons; value is `$value.<id>` | text, direction, flags | `E` edit, `Esc` leave, `Alt+Space` replay from the field |
| `word_picker` | candidates for the selected flagged word (from `WordPanel.tsx`) | candidates | `1`–`5` pick |
| `actions` | up to 8 buttons; each runs an action or navigates to a screen | args | per button `key` |
| `form` | up to 20 fields: `text`, `textarea`, `number`, `select`, `switch`, `library-picker`, `language-picker`, `scope-picker` | a read action for initial values; a submit button | `Mod+Enter` submits |
| `progress` | a job's progress from the `jobs` channel (`job.progress`) | `$result.job_id` or a source's `job_id` | none |
| `kv`, `badges`, `text` | the panel blocks of 54.20, read-only | a source's fields | none |
| `notice` | a fixed i18n sentence, tone `info` or `warning` | none | none |

**Binding paths** are the only dynamic part, a fixed grammar with no operators:
`$param.<name>`, `$filter.<key>`, `$sel.<block>.<field>`, `$checked.<block>`,
`$value.<block>`, `$row.<field>`, `$result.<field>`, and `$sel.<line block>.changed` (the
words the user changed). A field path is at most three dotted names. Any other string is a
literal.

**Button `then`:** `next` (select the next queue item), `refresh` (reload the sources),
`stay`, `download` (the result's `url`), `navigate:<screen>`. When the action declares
`undo`, a successful result carries `undo_args`; the app shows an undo toast and keeps a
per-tab undo stack (`U`, `Mod+Z`), as `Studio.tsx:73` does today.

**Limits:** document 64 KiB; strings 200 characters; `options` 50; text values are plain
text with the panel rules (`pluginpanel.Forbidden`, `api/internal/plugins/panels.go:361`) at
load. Values from sources are user data and are always rendered as text, never markup.

### 5.3 Actions

`POST /api/plugins/{id}/actions/{name}` with a JSON body checked against the action's
`input` schema (at most 64 KiB). The answer is `{"result": …, "undo_args": …?}` or an RFC
9457 problem.

- **`statement`:** the API runs the named statement through the 54.24 executor
  (`api/internal/plugins/statements/`) under `SET LOCAL ROLE maktaba_fp_review`, with a 5 s
  `statement_timeout`, at most 200 rows a page (`cursor` paging) and 1 MiB of answer. A
  write statement is allowed only for tables in `db.write`.
- **`host`:** a Maktaba operation written in Go, from a closed registry
  (`api/internal/plugins/hostops/`). Each op has typed input, resolves the libraries it
  touches **from the ids on the server** (never from an argument), and keeps the logic it has
  today. The ops of this epic are the current review handlers, moved: §8.
- **`job`:** enqueues one job of the plugin's own stage with the validated arguments as its
  payload and answers `{job_id}` at once. The `progress` block follows the job.

### 5.4 Authorisation and audit

Every action runs the same checks, in order, in `api/internal/plugins/actions/`:

1. **Signed in** (401 otherwise).
2. **The plugin is on:** its component is enabled and not held; otherwise
   `409 plugin_off` with the component's reason (`component_off:review.words`).
3. **Role:** `admin` needs `principal.IsAdmin`
   (`api/internal/auth/principal/principal.go:57`); `reviewer` needs `IsAdmin` or the
   `review` right (§7, story 62.03). A cloud-linked sign-in whose principal has `IsAdmin`
   cleared stays refused, as `access.go:10-13` says today. `403 plugin_action_forbidden`.
4. **Library scope:** for a reviewer who is not an admin, every library the action touches
   (resolved by the host op, the statement's `-- scope:` header, or the job's subject) must
   be one where the user's `library_acl.role` is `write` or `admin`;
   `403 plugin_action_library`. A list statement receives the user's libraries as the new
   scope kind `viewer_libraries` (`tools/plugins/scope_tables.toml`), so a reviewer never
   reads another library's rows.
5. **Parental and placement:** the screens are a surface in
   `api/internal/parental/surfaces.go` (a child profile never sees them), and the routes are
   home-only in `api/internal/router/placement.go`, like `/api/review/*` today
   (`placement.go:183-185`).
6. **Audit:** every `host` op that writes, every write `statement` and every `job` action
   writes one `audit_log` row (category `data`, action `plugin.action`, `target_kind`
   `plugin`, `target_id` the plugin id, actor, IP and source; payload
   `{action, ids, counts, undo_of?, job_id?}`, never transcript text). Reads are not
   audited. Edits keep their `transcript_edits.user_id` and `batch_id` as today.

### 5.5 Routes, navigation and the apps

- `GET /api/plugin-screens` answers, for the signed-in user, every screen they may open:
  `{plugin, id, path, role, nav, apps, version}` plus, for admins only, the screens of
  plugins that are off (`state: "off"`), so a bookmark to `/review` shows "Review & correct
  is off" with a button to its plugin page instead of a 404.
- `GET /api/plugins/{id}/screens/{screen}?lang=` answers the document with its strings in
  the user's language (`?lang=`, then `Accept-Language`, then `en`, as panels do:
  `api/internal/plugins/panels.go:208-210`).
- **Route allowlist:** `shared/plugins/screen-routes.json` maps each first-party plugin to
  the path prefixes it may use (`tv.maktaba.review`: `/review`). A path outside it, or one
  a core route already uses (`web/src/serverRoutes.tsx`), is refused at load
  (`manifest_bad_screen`). The existing URLs therefore keep working.
- **Web** (all blocks): one `PluginScreenRoute` per path from `/api/plugin-screens`, inside
  the same `SERVER_PAGES` guard as today (`web/src/App.tsx:217`); nav entries join the
  Manage list (`AppShell.tsx:143`) for anyone with the screen's role, not only admins.
- **Remote apps** (Apple `apps/apple/Remote/ReviewView.swift`, Android
  `apps/android/remote/.../ReviewScreens.kt`): keep their native word queue on the
  `/api/review/*` aliases until story 62.13 draws the `queue` screen from data with the
  subset `queue`, `clip_player`, `transcript_line`, `word_picker`, `actions`, `header`.
- **TV apps, Players and the desktop shell:** no screens.
- `GET /api/capabilities` gains `plugin_screens: "on"`; an app reads a missing key as off.

### 5.6 Language, direction, keyboard and accessibility

- Every label is an i18n key of the plugin, required in English and Arabic at load; Arabic
  plurals use all six forms (as `web/src/pages/review/strings.test.ts` checks today).
- The page follows the app's direction. Data text takes its own direction from the server
  (`direction`, computed by `Direction()` in `api/internal/handlers/review/review.go:118-128`)
  inside `<bdi>`; free text inputs use `dir="auto"`; key caps are `<kbd dir="ltr">`.
  Time controls (nudge back and forward, the scrub bar) keep time running left to right in
  both directions.
- Keys are physical `KeyboardEvent.code` values, so they work with an Arabic layout. A
  button's `key` must be from the allowlist (`KeyA`–`KeyZ`, `Digit1`–`Digit9`, `Enter`,
  `Space`, `BracketLeft`, `BracketRight`, `Slash`, optional `Shift` or `Mod`), and may not
  reuse a built-in key of a block on the same screen (`manifest_bad_screen`). `?` opens the
  shortcut sheet the app builds from the screen.
- Accessibility: `queue` is a `listbox` with `aria-activedescendant`; `transcript_line` is a
  labelled `textbox` with each flagged word a `mark` described by its reason; `word_picker`
  is a `radiogroup`; `progress` is a `progressbar` with polite live updates; toasts are
  live regions; after `then: next` focus returns to the next item's line; every control is
  reachable by Tab with a visible focus ring; targets are at least 44 px; motion follows
  `prefers-reduced-motion`. Each block has an axe test in both languages.

## 6. Right B: the declared data inventory

### 6.1 Manifest

```toml
[[trusted.data]]
id        = "word_flags"                         # ^[a-z][a-z0-9_]{0,31}$
label     = "data.word_flags.title"              # i18n: the category's name
what      = "data.word_flags.what"               # i18n: what this data is
on_delete = "data.word_flags.on_delete"          # i18n: what deleting does and does not do
tables    = ["word_flags"]                       # ⊆ owns
count     = "review/data_word_flags_count"       # read: rows, bytes [, group]
examples  = "review/data_word_flags_examples"    # read: up to 5 {title, detail, at}
groups    = ""                                   # optional read: one row per deletable group
delete    = "review/data_word_flags_delete"      # write: deletes up to $1 rows; returns the count
batch     = 5000                                 # rows per delete transaction, 100..20000
files     = ""                                   # optional: a files.write area it also clears
also      = []                                   # other categories deleted with this one
```

Schema (inside `[trusted]`, `manifest_bad_data`):

```json
"data": {"type": "array", "maxItems": 30, "items": {
  "type": "object", "required": ["id", "label", "what", "on_delete", "tables", "count", "delete"],
  "properties": {
    "id":        {"type": "string", "pattern": "^[a-z][a-z0-9_]{0,31}$"},
    "label":     {"type": "string", "pattern": "^[A-Za-z0-9_.-]{1,100}$"},
    "what":      {"type": "string", "pattern": "^[A-Za-z0-9_.-]{1,100}$"},
    "on_delete": {"type": "string", "pattern": "^[A-Za-z0-9_.-]{1,100}$"},
    "tables":    {"type": "array", "minItems": 1, "maxItems": 10, "items": {"type": "string"}},
    "count":     {"type": "string", "pattern": "^[a-z][a-z0-9_/-]{0,127}$"},
    "examples":  {"type": "string", "pattern": "^([a-z][a-z0-9_/-]{0,127})?$"},
    "groups":    {"type": "string", "pattern": "^([a-z][a-z0-9_/-]{0,127})?$"},
    "delete":    {"type": "string", "pattern": "^[a-z][a-z0-9_/-]{0,127}$"},
    "batch":     {"type": "integer", "minimum": 100, "maximum": 20000, "default": 5000},
    "files":     {"type": "string"},
    "also":      {"type": "array", "maxItems": 10, "items": {"type": "string"}}}}}
```

Load-time checks: **every table in `owns` is in exactly one category** (nothing a plugin owns
can hide from the inventory); `owns` ⊆ `db.write`; `count`, `examples` and `groups` are read
statements and `delete` is a write statement whose `-- tables:` header lists only the
category's tables; a delete statement must have the form "delete at most `$1` rows [of
group `$2`]" (checked by `tools/plugins/statements_build.py check` against a template), so
it can be run in batches until it returns 0. `also` may name the plugin's own categories
only.

### 6.2 What the app shows

`GET /api/plugins/{id}/data` (admin) answers, for any plugin, installed or not:

```json
{"plugin": "tv.maktaba.review", "state": "enabled|off|absent",
 "categories": [
   {"id": "eval_sets", "label": "Eval sets", "what": "…", "on_delete": "…",
    "rows": 2912, "bytes": 1468006, "bytes_approx": true,
    "examples": [{"title": "ar-eval-v1", "detail": "2,909 pending, 0 verified", "at": "…"}],
    "groups": [{"group": "<eval_sets.id>", "label": "ar-eval-v1", "rows": 2910, "bytes": 1460000}],
    "also": [], "counted_at": "…", "complete": true}],
 "builtin": [ … the categories of §6.4 … ]}
```

Counts run with a 5 s timeout each; one that times out answers `complete: false` and the
app says "counting" and asks again. `bytes` is exact where the statement sums
`octet_length`/`pg_column_size`, and otherwise an estimate from the table's size per row
(`bytes_approx: true`, shown as "about").

### 6.3 Deleting

1. **Preview.** `POST /api/plugins/{id}/data/delete` with
   `{"items": [{"category": "eval_sets", "group": "<id>"}], "dry_run": true}` answers the
   exact rows and bytes of each item (and of each `also` category it pulls in) and a
   `confirm` token bound to the plugin, the items and those counts, valid 10 minutes.
2. **Confirm.** The dialog lists each item with its count, size, examples and its
   `on_delete` sentence; the user ticks each item. For an item over 10,000 rows, or any eval
   set whose status is `frozen`, the user types the item's name.
3. **Run.** The same request with `"confirm": "<token>"` (no `dry_run`) inserts a
   `plugin_data_deletions` row and enqueues one job of the core stage `plugin_data_delete`
   (subject `catalog`), so deleting works when the plugin is off or removed. The job runs the
   delete statement in transactions of `batch` rows until it returns 0, reports
   `job.progress` (`done_units`/`total_units`), and can be cancelled between batches
   (already deleted rows stay deleted; the record says how many).
4. **Record.** `audit_log` rows `plugin.data_delete.requested` and
   `plugin.data_delete.finished` (category `data`) with the items, the previewed and the
   deleted counts. `GET /api/plugins/{id}/data/deletions` lists past and running deletions.

If counts changed between preview and run by more than the rows the plugin's own stages
could add (the plugin is on), the job still deletes what the statement selects; the record
holds both numbers.

### 6.4 The itemised view for every plugin (built-in categories)

The core declares these categories for any plugin, third-party or first-party, computed
from its own tables (story 62.06):

| Category | Shows | Delete does |
|---|---|---|
| Stored data (`plugin_data`) | rows and bytes by subject kind and key, examples with subject titles | deletes the chosen keys or subject kinds |
| Files (`<data>/plugins/artifacts/<id>`) | files and bytes by kind (subtitles, artwork) | deletes files no live row references; the others are listed with the change that uses them |
| Suggestions (`plugin_suggestions`) | open, accepted, declined | deletes open ones, or decided ones, separately |
| Changes it made (`plugin_writes`) | still revertible (the target holds the plugin's value), changed since (someone changed it after), already undone; by target (title, poster, tags, chapters, subtitles) | **undo** the revertible ones; the record rows can be deleted only after |
| Health and activity (`plugin_health`, `plugin_invocations`, `plugin_compute_usage`, `plugin_write_lineage`) | rows, last activity | deletes them |
| Settings (`rules.plugins.<id>`) | which sections are set | resets them to defaults (`Components.ResetSettings`, `api/internal/components/settings.go:111`) |
| Grants (`plugin_grants`) | capabilities and libraries | deleted only once the plugin is removed |

Removal and deletion are split everywhere: `DELETE /api/plugins/{id}?purge=true` answers
`409 plugin_delete_itemised` with a link to the data page; the removal dialog says that the
data stays and links to it; `POST /api/plugins/{id}/rollback?clear_data=true` goes through
the same preview and token. A removed plugin that left data is listed under **Removed, data
kept** on Settings → Plugins until its data is deleted.

## 7. Data model changes (one additive migration)

One slot, the next free at implementation (0245 at the time of writing), Postgres and
`.sqlite.sql` twin, `SchemaRev` raised in the API, streaming and pipeline, `MANIFEST.md` and
the copy-table test updated.

1. **`user_rights`**: `user_id UUID REFERENCES users(id) ON DELETE CASCADE`,
   `right TEXT NOT NULL CHECK (right IN ('review'))`, `granted_by UUID`,
   `granted_at TIMESTAMPTZ NOT NULL DEFAULT now()`, `PRIMARY KEY (user_id, right)`.
2. **`review_fix_runs`**: `id UUID PK`, `query TEXT`, `match_modes TEXT[]`,
   `replacement TEXT`, `filters JSONB`, `selection TEXT CHECK (selection IN ('all','ids'))`,
   `item_ids JSONB`, `excluded JSONB`, `language TEXT`, `batch_id UUID`, `job_id UUID`,
   `undo_job_id UUID`, `rule_id UUID`,
   `state TEXT CHECK (state IN ('queued','running','done','failed','cancelled','undoing','undone'))`,
   `matched INT`, `applied INT`, `skipped_stale INT`, `created_by UUID`,
   `created_at`, `finished_at`.
3. **`plugin_data_deletions`**: `id UUID PK`, `plugin_id TEXT`, `items JSONB`,
   `previewed JSONB`, `deleted JSONB`, `job_id UUID`,
   `state TEXT CHECK (state IN ('queued','running','done','failed','cancelled'))`,
   `requested_by UUID`, `requested_at`, `finished_at`, `error TEXT`.
4. **Role `maktaba_fp_review`** with the grants of the plugin's `db.read`/`db.write`, as the
   `02xx_fp_roles.sql` slots do (`0244_fp_roles.sql`).
5. **`job_stages` rows** for `review_fix`, `review_fix_undo`, `review_rules`,
   `review_eval_sample` and `plugin_data_delete`.

No table is renamed, moved or rewritten: `word_flags`, `transcript_edits`, `vocabulary`,
`vocab_pairs`, `correction_rules`, `eval_sets` and `eval_items` keep their rows, so
`ar-eval-v1` is untouched. Not a migration: `review.words` gains
`plugin = "tv.maktaba.review"` in `shared/components/catalog.toml` (and its pipeline
mirror), and `pipeline/src/maktaba_pipeline/plugins/data/events.toml` gains the event
`transcript.revised` (subject `video`, stage `second_listen`).

## 8. The plugin `tv.maktaba.review`

| Today | In the plugin |
|---|---|
| `/review` (`Review.tsx`) | screen `queue`, path `/review` |
| `/review/studio`, `/review/studio/:videoId`, `/review/eval/:setId` (`Studio.tsx`) | screens `studio` and `eval`, same paths |
| `/review/similar` (`Similar.tsx`) | screen `similar`, fix runs as jobs (62.09) |
| `/review/rules` (`Rules.tsx`) | screen `rules` |
| `/review/history` (`History.tsx`) | screen `history` |
| `/review/vocabulary` (`Vocabulary.tsx`) | screen `vocabulary` |
| `WordReviewSettings.tsx` in `LibraryAdmin.tsx:338` | screen `settings`, path `/review/settings` |
| `/review/languages` (`LanguagePacks.tsx`) | Settings → Components (non-goal above) |
| core stage `word_check` | the plugin's stage `word_check` (same name, same queue rows) |
| rules in `transcribe.py:1436`, `second_listen.py:370` | the plugin's stage `review_rules` on `transcript.ready` and `transcript.revised` |
| `ml eval-sample --persist` | screen `eval-sets` with a Build button: stage `review_eval_sample` |
| `/api/review/*` | host ops behind the plugin's actions; the old paths stay as aliases until 62.13 ships |

Manifest summary:

```toml
id      = "tv.maktaba.review"
runtime = "native-python"

[trusted]
runner    = "light"
component = "review.words"
db.read   = ["app_settings", "libraries", "speakers", "transcripts", "transcript_segments",
             "videos", "language_packs", "processing_jobs"]
db.write  = ["word_flags", "transcript_edits", "transcript_segments", "transcripts",
             "correction_rules", "eval_sets", "eval_items", "vocabulary", "vocab_pairs",
             "review_fix_runs"]
owns      = ["word_flags", "correction_rules", "eval_sets", "eval_items", "vocabulary",
             "vocab_pairs", "review_fix_runs"]
settings  = ["word_review"]
host_ops  = [ … §5.1 … ]

[[stage]]  # word_check, review_fix, review_fix_undo, review_rules, review_eval_sample
```

Its data categories: **suspect words** (`word_flags`), **correction rules**
(`correction_rules`), **vocabulary** (`vocabulary`, `vocab_pairs`; deleting it also changes
the words transcription is primed with), **eval sets** (`eval_sets` with `eval_items`, one
group per set), **fix runs** (`review_fix_runs`; deleting the record does not undo the
fixes). `transcript_edits` and the transcripts themselves belong to
`tv.maktaba.transcription`, whose inventory is story 62.14.

## 9. API surface

| Method and path | Story | Purpose |
|---|---|---|
| `GET /api/plugin-screens` | 62.02 | the screens and nav the user may open |
| `GET /api/plugins/{id}/screens/{screen}` | 62.02 | one screen document with its strings |
| `POST /api/plugins/{id}/actions/{name}` | 62.02 | run an action |
| `GET /api/users/{id}/rights`, `PUT /api/users/{id}/rights/{right}`, `DELETE …` | 62.03 | the review right (admin) |
| `GET /api/plugins/{id}/data` | 62.05, 62.06 | the inventory |
| `POST /api/plugins/{id}/data/delete` | 62.05, 62.06 | preview (`dry_run`) and run a delete |
| `GET /api/plugins/{id}/data/deletions` | 62.05 | past and running deletions |
| `GET /api/plugins/{id}/writes?state=revertible\|changed\|undone` | 62.06 | the changes, by state |
| `DELETE /api/plugins/{id}?purge=true` | 62.06 | now `409 plugin_delete_itemised` |

New problem codes in `shared/api/problems.json`, English and Arabic: `plugin_off`,
`plugin_action_forbidden`, `plugin_action_library`, `plugin_action_invalid`,
`plugin_action_unknown`, `plugin_delete_itemised`, `plugin_delete_token`,
`manifest_bad_screen`, `manifest_bad_action`, `manifest_bad_data`, `manifest_missing_string`.

## 10. Stories and phases

| Story | Phase | Summary |
|---|---|---|
| [62.01](story-62-01-trusted-screens-manifest.md) | 1 | Trusted manifest keys for screens and actions, `screen@1` schema, validators |
| [62.02](story-62-02-screens-actions-api.md) | 1 | Screens and actions API, host-op registry, authorisation, audit |
| [62.03](story-62-03-reviewer-right.md) | 1 | The `review` right for users who are not admins |
| [62.04](story-62-04-web-screen-renderer.md) | 1 | The web app draws screens: blocks, routes, nav, i18n, RTL, keys, accessibility |
| [62.05](story-62-05-data-inventory.md) | 2 | Declared data inventory, preview, batched delete jobs, record |
| [62.06](story-62-06-itemised-third-party.md) | 2 | The itemised view for every plugin; removal never deletes |
| [62.07](story-62-07-review-plugin-package.md) | 3 | The `tv.maktaba.review` package and the move of `word_check` |
| [62.08](story-62-08-review-screens.md) | 3 | Today's review pages as screens, same URLs |
| [62.09](story-62-09-fix-runs.md) | 3 | Find Similar fixes as batched, undoable jobs |
| [62.10](story-62-10-rules-stage.md) | 3 | Correction rules as a stage on `transcript.ready` |
| [62.11](story-62-11-eval-set-button.md) | 3 | Build an eval set from a button; `ar-eval-v1` carries over |
| [62.12](story-62-12-lifecycle-rollout.md) | 3 | Off, removed, installed again; rollout from the old pages |
| [62.13](story-62-13-remote-apps.md) | 4 | The Apple and Android Remote apps draw the queue screen |
| [62.14](story-62-14-transcription-inventory.md) | 4 | `tv.maktaba.transcription` declares its inventory |

## 11. Rollout

1. Phase 1 and 2 ship the rights with no screen using them, behind `plugin_screens` in
   `/api/capabilities`; the old pages run unchanged.
2. 62.07 ships the plugin with `word_check` moved and preinstalled per 54.48: a home where
   `review.words` is on gets the plugin on; off stays off. The parity proof (54.26) covers
   `word_check`.
3. 62.08 to 62.11 ship the screens. For one release, the web draws the screen when
   `plugin_screens` is on and the old page otherwise; `/review/*` URLs never change.
4. 62.12 removes the hand-written pages and the `component_off` exemption once the screens
   have passed their end-to-end tests in English and Arabic.
5. The `/api/review/*` aliases are removed one release after 62.13 ships on both Remote
   apps.

## 12. Risks

- **Screen grammar creep.** Each new need tempts a new block or binding. Mitigation: blocks
  and bindings are versioned (`screen@1`); new ones need a story; no conditionals or
  expressions.
- **Rules no longer inside the transcript commit.** Subtitles and the index may first be
  built without a rule's fix, then rebuilt for the touched segments (62.10). Accepted cost,
  measured in 62.10.
- **Python and Go apply edits.** Fix runs apply edits in the runner, the host ops in Go.
  A shared golden set of edit cases must pass on both (62.09).
- **Delete statements are powerful.** Mitigated by the template check, the preview token,
  batching, cancel, and the audit record.
- **Large counts are slow.** Counts time out to "counting", never block the page.
- **Reviewer scope leaks.** Every read statement used by a reviewer screen must take
  `viewer_libraries`; a load check refuses a reviewer-role statement action without it.

## 13. Open questions

- **Q1. Reviewer scope.** Should the `review` right be limited to libraries where the user
  has `write` (recommended), or cover every library they can see?
- **Q2. Audit log and deletion.** `audit_log` is append-only (slot 0059). Should the audit
  rows a plugin's actions wrote be listed in its inventory as kept by design (recommended),
  or be deletable too?
- **Q3. Remote apps.** Keep the native queue screens on the aliases until 62.13
  (recommended), or hide review on the Remote apps when the plugin ships?
- **Q4. Video page word fix.** Keep `WordPicker` on the video page and
  `POST /api/videos/{id}/transcript/words` in the core (recommended), or move them into the
  plugin so turning it off also hides fixing a word from the video page?
- **Q5. Deleting suspect words while word check is on.** Deleting `word_flags` while the
  plugin is on lets the next recheck flag the same words again. Offer "delete and stop
  checking" (turns the plugin off in the same step) as a choice (recommended), or delete
  only?

## 14. Acceptance criteria

1. A first-party manifest with `[[trusted.screen]]`, `[[trusted.action]]` and
   `[[trusted.data]]` loads; the same keys in any other manifest fail with
   `plugin_trusted_field`.
2. With the plugin on, an admin and a user with the `review` right on a library they may
   write to can verify, correct, find similar, fix across the library, undo, manage rules
   and build an eval set from the web, in English and Arabic, with the keyboard alone; each
   write has an `audit_log` row.
3. With the plugin off or removed, the review screens and nav are gone, actions answer
   `409 plugin_off`, `word_check`, `review_rules` and fix jobs wait parked, and every review
   row is unchanged; installing it again runs the parked jobs and shows the same data.
4. The data page of `tv.maktaba.review` shows every category with counts, sizes and
   examples; any category or eval set can be deleted after a preview, by a batched job with
   progress, recorded in `audit_log` and `plugin_data_deletions`.
5. Removing any plugin deletes nothing; a third-party plugin's data page itemises its
   stored data, files, suggestions, changes (revertible, changed since, undone), health,
   settings and grants, and each can be deleted or undone on its own.
6. `ar-eval-v1` and its 2,909 pending clips are byte-identical before and after the
   migration, the plugin's install and a removal and reinstall.
