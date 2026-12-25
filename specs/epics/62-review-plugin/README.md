# Epic 62: Review & correct, Maktaba's own review plugin, with interactive screens and a data inventory

> **Status:** spec (2026-12-07, revised after review). **Where:** `plugins/first-party/review/` (new), `shared/plugins/manifest.schema.json`, `shared/plugins/screen.schema.json` (new), `shared/plugins/screen-routes.json` (new), `shared/plugins/pluginmanifest/`, `api/internal/plugins/` (screens, actions, hostops, inventory, statements), `api/internal/handlers/plugins/admin.go`, `api/internal/handlers/components/components.go`, `api/internal/handlers/review/`, `api/internal/router/components_routes.go`, `pipeline/src/maktaba_pipeline/engine/stages/word_check.py`, `plugins/first-party/transcription/`, `tools/plugins/scope_tables.toml`, `web/src/pages/review/`, `web/src/pages/Settings/PluginPage.tsx`, `web/src/components/PluginScreen/` (new), `shared/db/migrations/` (four additive slots, one per story that needs one).
>
> **Builds on:**
> - [Epic 54](../54-plugins/README.md): the trusted manifest (54.22), named statements (54.24), panels (54.20), lifecycle and purge (54.07), grants (54.08), Maktaba-published plugins (54.46, 54.48);
> - [Epic 52](../52-transcript-word-review/README.md): word flags, `transcript_edits`, undo, the `/review` queue, the Remote apps' review screens (52.13);
> - [Epic 61](../61-speech-search-training/README.md): the Listen-and-Correct Studio, Find Similar, correction rules, eval sets (61.02 to 61.04);
> - [Epic 51](../51-configurable-components/README.md): the `review.words` component and its switch.
>
> **Wiki:** [epic-62-review-plugin.md](../../../docs/wiki/epics/epic-62-review-plugin.md).

## 1. Why

Users correct what transcription got wrong, and one correction should fix the same mistake
everywhere: in the line they are looking at, across every similar line in the library, and
in transcripts not yet made. Today the parts exist but do not join up. A fix in the queue or
the Studio is one edit; Find Similar is a separate page whose apply takes at most 500 items
a request (`api/internal/handlers/review/similar.go:30`) from at most 500 candidate videos
(`similar.go:33-35`); a rule for future transcripts is a third page.

The feature also lives in Maktaba's core: seven web pages under `/review`, more than 30 API
routes in `api/internal/handlers/review/`, a core stage (`word_check`) and a rule pass inside
the transcription plugin's commit. It cannot be turned off as a whole, and its data cannot be
seen or removed as a whole.

This epic moves review into a first-party plugin, `tv.maktaba.review` ("Review & correct"),
whose centre is one end-to-end flow:

> **correct a line → Fix everywhere → preview the count → start a fix run (queued job) →
> watch it on the Runs screen → see the corrected lines → undo the run**, with a switch that
> also fixes future transcripts.

It adds the two rights a first-party plugin needs for it and no third-party plugin gets:

- **Right A, interactive screens as data.** A plugin declares screens (queues, a clip player,
  an editable transcript line, a word picker, tables, forms, buttons, progress) as JSON;
  Maktaba's own app code draws them. Buttons call declared actions that the server
  authorises and audits.
- **Right B, a declared data inventory.** A plugin lists every kind of data it owns with
  statements to count and delete it, so the app can show what exists and let the user
  delete any part of it.

Two rules hold across the epic:

1. **A user may delete any data, but the app first says exactly what it is.** Deleting is
   itemised, previewed with exact counts, run in batches with progress, and recorded.
2. **Removing a plugin never deletes data.** Off or removed hides its screens and parks its
   jobs; it never deletes rows or files and never runs a migration that removes data or
   schema. Deleting is a separate, optional, itemised choice, available whether the plugin
   is on, off or removed. Installing it again resumes where it stopped.

## 2. What exists on `main`, and the gaps

Verified on `origin/main` at `8eaf26e3e`.

| Area | What exists | Gap |
|---|---|---|
| Review pages | `web/src/serverRoutes.tsx:124-132` mounts `/review`, `/review/studio[/:videoId]`, `/review/eval/:setId`, `/review/similar`, `/review/rules`, `/review/history`, `/review/vocabulary`, `/review/languages`; nav in the admin list (`web/src/components/AppShell.tsx:143`) | Hand-written pages; nothing turns them off. |
| Review API | `api/internal/handlers/review/review.go:62-94` (`Mount`), mounted from `api/internal/router/p6.go:454-471`; every handler calls `gate()` (`access.go:17`), admins only (`access.go:13`) | Exempt from `component_off` (`api/internal/router/components_routes.go:99-101`); no audit log of review actions. |
| Core uses of review routes | The video page's word fix and its undo (`web/src/pages/VideoDetail.tsx:507`, `POST /api/review/edits/{id}/undo`), `POST /api/videos/{id}/transcript/words` (`FixWord`), `GET /api/videos/{id}/transcript/edits`, the segment clip, `/api/language-packs`, and the transcription page's summary link (`WordFlags.tsx:14`) | These must keep working with review off. |
| Roles | `users.is_admin` only (`shared/db/migrations/0029_users.sql`); library roles in `library_acl` (`0072_library_acl_role.sql`) | No reviewer role. |
| Word check | Core stage `word_check` (`pipeline/src/maktaba_pipeline/engine/stages/registry.py:45`), reached by the edge from `second_listen` (`plugins/first-party/transcription/manifest.toml:68`); `review.words` names no plugin (`shared/components/catalog.toml:315-326`) | Not in a plugin. |
| Find Similar | Go only: `FindSpans` and the Arabic variants, BM25 narrowing over `video_search_docs` and `search_terms` (`similar.go:131-302`, :411, :442-480); `SearchSimilar` (:669) and `ApplySimilar` (:1116); undo by `UndoBatch` (`api/internal/transcript/edit.go:315`) | Capped at 500 videos a search and 500 items an apply; no record of a run; no progress. The Python apply that exists (`pipeline/src/maktaba_pipeline/transcript/rules.py:406-473`) handles rules only. |
| Correction rules | CRUD in `review/rules.go` (validation :48-94, `FoldKey` at :177); `auto_apply` requires `exact` (`rules.go:91`); applied in the transcript commit (`transcribe.py:1435-1445`, `second_listen.py:369-378`) | Rules apply even with review off. |
| Eval sets | `POST /api/review/eval-sets` (`CreateEvalSet`, `studio.go:190`) and `maktaba-pipeline ml eval-sample --persist` (`ml/cli.py:28-60`); a home already holds `ar-eval-v1` with 2,909 pending clips | Building a set from a sampled form is not in the web (deferred, §13). |
| Panels | Read-only blocks (`shared/plugins/panel.schema.json:21`) drawn natively by every app | Nothing interactive. |
| Trusted manifest | `[trusted]` (`shared/plugins/manifest.schema.json:595-733`, `x-trusted-only` at :732), enforced in `shared/plugins/pluginmanifest/schema.go:272-273`; read only from the release bundle (`api/internal/plugins/firstparty/firstparty.go`) | No key for screens, actions or data. |
| Statement scope | `statements.Scope` holds one `LibraryID` (`api/internal/plugins/statements/statements.go:91-101`); `tools/plugins/scope_tables.toml` has no entry for `eval_sets`, `eval_items` | A screen's caller spans a set of libraries, not one. |
| Queue | One live job per `(subject_kind, subject_id, stage)` (`shared/db/migrations/0088_processing_jobs_subjects.sql:230-232`); a second enqueue coalesces into the live job and keeps its payload (`api/internal/handlers/queues/enqueue.go:166-167`) | A job cannot carry one run's arguments when several runs are queued. |
| Job events | `/ws/jobs` drops, for a caller without every library, any job event whose job has no visible `library_id` (`api/internal/handlers/queues/stream.go:54-57`, :96-100) | A `catalog` job's progress never reaches a reviewer. |
| Removal and purge | `DELETE /api/plugins/{id}?purge=true` (`admin.go:635-668`) and `DELETE /api/components/{id}?purge=true` (`api/internal/handlers/components/components.go:313-330`, `PurgePlugin` at `api/internal/components/settings.go:177-182`) both run `Lifecycle.Purge` (`api/internal/plugins/purge.go:25-59`) | Deletes in one step; the dialog's `{n}` (`views.go:298`) counts writes that will not be undone. |
| Audit log | `audit_log` is append-only by trigger (`0059_audit_log_append_only.sql`) | A plugin's action records could not be deleted. |

## 3. Goals and non-goals

### Goals

1. **The flow end to end:** correct a line, fix the same mistake across the library as an
   undoable queued run, optionally for future transcripts too, and see the result.
2. **One switch for review.** Off or removed: the plugin's screens hidden, its routes answer
   `plugin_off`, its jobs parked, its data kept; the core's own transcript fixes keep
   working. On again: everything resumes.
3. **Screens are data, drawn by Maktaba;** no plugin code runs in an app.
4. **Every action authorised and audited on the server.**
5. **A reviewer right** limited to the libraries the user may write to.
6. **Exactly what data exists, and delete any part of it,** the plugin's audit rows included.
7. **Removal never deletes,** for every plugin, from every route.
8. **Nothing lost in the move:** no table moved or rewritten, `ar-eval-v1` untouched, URLs
   kept, migrations additive.
9. **English and Arabic, right to left, keyboard-first and accessible.**

### Non-goals

- **No third-party screens or actions;** every new key is `x-trusted-only`.
- **No plugin code or expressions in the apps** beyond the fixed binding paths of §5.2.
- **The ML training CLI and `/api/ml/*` are unchanged** (`api/internal/handlers/ml/handler.go:85-89`).
- **Core transcript editing stays core:** the video page's word fix, its undo, a video's edit
  history, the segment clip and language packs keep their routes and their `component_off`
  exemption (story 62.08).
- **TV and Player apps draw no screens.**
- **Deferred** (decided, §13): building an eval set from a form, the Remote apps drawing
  screens, the transcription plugin's inventory, and moving rules into their own stage.

## 4. Design overview

```
 manifest.toml [trusted]           ui/screens/*.json           queries/*.sql
   screen / action / data / ─────►  screen@1 documents  ◄─────  named statements
   owns / host_ops                       │                       (count, delete, list)
          │                              ▼                              │
  api/internal/plugins/screens   GET /api/plugin-screens                │
  api/internal/plugins/actions   POST /api/plugins/{id}/actions/{a} ────┤── host ops (Go)
  api/internal/plugins/inventory GET /api/plugins/{id}/data             │── queue jobs
                                 POST /api/plugins/{id}/data/deletions ─┘
  plugin runner ── trusted/hostop ──► host ops marked runner (one page of a fix run)
          │
          ▼
  web/src/components/PluginScreen (blocks)
```

## 5. Right A: interactive screens as data

### 5.1 Manifest keys (inside `[trusted]`, so all `x-trusted-only`)

The schema keys are defined in story 62.01; the review plugin's own values in 62.07 to
62.09.

```toml
[trusted]
owns     = ["word_flags", "correction_rules", "eval_sets", "eval_items", "eval_runs",
            "vocabulary", "vocab_pairs"]       # Right B, §6; 62.09 adds its two tables
host_ops = ["review.flags", "review.resolve_flag", "review.similar_search",
            "review.fix_preview", "review.fix_page", "review.undo_page", "…"]   # 62.08

[[trusted.screen]]
id    = "queue"                          # ^[a-z][a-z0-9_-]{0,31}$
path  = "/review"                        # §5.5
file  = "ui/screens/queue.json"          # a screen@1 document
role  = "reviewer"                       # "admin" | "reviewer"
apps  = ["web"]                          # "web" now; "remote-apple", "remote-android" reserved
nav   = { section = "manage", label = "screen.queue.nav", icon = "check", order = 10,
          badge = "summary.open" }

[[trusted.action]]
name    = "fix.start"                    # ^[a-z][a-z0-9_]*(\.[a-z][a-z0-9_]*)*$, up to 64
kind    = "host"                         # "statement" | "host"
op      = "review.fix_start"             # kind host: one of host_ops
role    = "reviewer"
input   = "actions/fix.start.json"       # JSON Schema (2020-12) of the arguments
undo    = "fix.undo_run"                 # optional: the action that undoes this one
confirm = "confirm.fix_run"              # optional i18n key: ask before running

[[trusted.action]]
name      = "runs.list"
kind      = "statement"
statement = "review/runs_list"           # a read statement of queries/*.sql (54.24)
role      = "reviewer"
input     = "actions/runs.list.json"
```

An action never enqueues a job with its arguments: the queue keeps one live job per subject
and stage (§2), so work an action starts is a **row** (a fix run, a deletion) that a stage
drains (§7). Host ops that start such work insert the row and enqueue the stage for the
row's library.

JSON Schema additions under `[trusted]` (`additionalProperties: false`; codes
`manifest_bad_screen`, `manifest_bad_action`, `manifest_bad_data`):

```json
"owns":     {"type": "array", "maxItems": 100, "uniqueItems": true,
             "items": {"type": "string", "pattern": "^[a-z][a-z0-9_]{0,62}$"}},
"host_ops": {"type": "array", "maxItems": 64, "uniqueItems": true,
             "items": {"type": "string", "pattern": "^[a-z][a-z0-9_]*\\.[a-z][a-z0-9_.]*$"}},
"screen": {"type": "array", "maxItems": 20, "items": {
  "type": "object", "required": ["id", "path", "file", "role", "apps"],
  "properties": {
    "id":   {"type": "string", "pattern": "^[a-z][a-z0-9_-]{0,31}$"},
    "path": {"type": "string", "maxLength": 128,
             "pattern": "^/[a-z][a-z0-9-]*(/([a-z][a-z0-9-]*|:[a-zA-Z]+))*$"},
    "file": {"type": "string", "pattern": "^ui/screens/[a-z0-9_-]+\\.json$"},
    "role": {"enum": ["admin", "reviewer"]},
    "apps": {"type": "array", "minItems": 1, "uniqueItems": true,
             "items": {"enum": ["web", "remote-apple", "remote-android"]}},
    "nav":  {"type": "object", "required": ["section", "label"], "properties": {
      "section": {"enum": ["manage", "settings"]},
      "label":   {"type": "string", "pattern": "^[A-Za-z0-9_.-]{1,100}$"},
      "icon":    {"enum": ["check", "edit", "list", "rule", "chart", "book", "settings", "run"]},
      "order":   {"type": "integer", "minimum": 0, "maximum": 1000},
      "badge":   {"type": "string", "pattern": "^[a-z][a-z0-9_.]{0,63}$"}}}}}},
"action": {"type": "array", "maxItems": 100, "items": {
  "type": "object", "required": ["name", "kind", "role", "input"],
  "properties": {
    "name":      {"type": "string", "maxLength": 64, "pattern": "^[a-z][a-z0-9_]*(\\.[a-z][a-z0-9_]*)*$"},
    "kind":      {"enum": ["statement", "host"]},
    "statement": {"type": "string", "pattern": "^[a-z][a-z0-9_/-]{0,127}$"},
    "op":        {"type": "string"},
    "role":      {"enum": ["admin", "reviewer"]},
    "input":     {"type": "string", "pattern": "^actions/[a-z0-9_.-]+\\.json$"},
    "undo":      {"type": "string"},
    "confirm":   {"type": "string", "pattern": "^[A-Za-z0-9_.-]{1,100}$"}},
  "allOf": [
    {"if": {"properties": {"kind": {"const": "statement"}}}, "then": {"required": ["statement"]}},
    {"if": {"properties": {"kind": {"const": "host"}}},      "then": {"required": ["op"]}}]}}
```

Load-time checks (Go `pluginmanifest`, mirrored in Rust, Python and TS): every `op` is in
`host_ops` and in the Go registry (exported to `shared/plugins/hostops.json`); every
`statement` exists with the right mode; a reviewer-role read statement takes the `libraries`
scope (§5.4); every `undo` names an action of the plugin; inputs and screens parse; every
i18n key exists in `i18n/en.json` and `i18n/ar.json` (`manifest_missing_string`); every path
is allowed by `screen-routes.json` (§5.5).

### 5.2 The screen document (`screen@1`, `shared/plugins/screen.schema.json`)

The queue screen, abridged, with the core flow's button:

```json
{
  "screen": 1,
  "title": "screen.queue.title",
  "layout": "workbench",
  "sources": {
    "items":   {"action": "flags.list", "args": {"status": "$filter.status", "library": "$filter.library"}, "page": "cursor"},
    "summary": {"action": "flags.summary", "args": {"library": "$filter.library"}}
  },
  "blocks": [
    {"type": "header",  "id": "h", "source": "summary", "fields": ["open", "today"]},
    {"type": "filters", "id": "f", "fields": [
      {"key": "library", "kind": "library-picker", "label": "filter.library"},
      {"key": "status",  "kind": "select", "label": "filter.status",
       "options": [["open", "status.open"], ["skipped", "status.skipped"]]}]},
    {"type": "queue", "id": "q", "source": "items", "primary": "$row.original",
     "secondary": "$row.video_title", "dir": "$row.direction"},
    {"type": "clip_player", "id": "clip", "clip": {"action": "flags.clip", "args": {"flag": "$sel.q.id"}},
     "rates": [0.75, 1, 1.25], "loop": true, "nudge_ms": 500, "autoplay": true},
    {"type": "transcript_line", "id": "line", "text": "$sel.q.context", "dir": "$sel.q.direction",
     "flags": "$sel.q.span", "editable": true},
    {"type": "word_picker", "id": "pick", "for": "line", "candidates": "$sel.q.candidates"},
    {"type": "actions", "id": "a", "buttons": [
      {"label": "action.accept", "action": "flags.resolve", "key": "Enter",
       "args": {"flag": "$sel.q.id", "text": "$value.line"}, "then": "next", "tone": "primary"},
      {"label": "action.fix_everywhere", "fix": {"line": "line", "library": "$sel.q.library_id"},
       "key": "KeyF"},
      {"label": "action.skip", "action": "flags.skip", "key": "KeyS", "args": {"flag": "$sel.q.id"}, "then": "next"}]}
  ]
}
```

**Layouts:** `workbench` (list beside the selected item's player, line and actions; one
column under 900 px), `list` (filters over a table or lines), `form`, `dashboard`.

**Blocks** (at most 20 per screen):

| Block | What it is | Bound to | Built-in keys |
|---|---|---|---|
| `header` | title, counts | a source's fields | none |
| `filters` | `select`, `library-picker`, `language-picker`, `search`; values are `$filter.<key>` | none | `/` focuses search |
| `queue` | a list worked one item at a time; selection `$sel.<id>` | a paged source | `J`/`↓`, `K`/`↑` |
| `table` | up to 8 columns, of kinds `text`, `number`, `time`, `badge` and `clip` (a play button calling an action with the row's args); checkbox selection (`$checked.<id>`); row buttons | a paged source | `X` toggles a row, `P` plays the focused row's clip |
| `lines` | a paged list of `transcript_line` rows, each with its clip, checkbox and video title (Find Similar's matches) | a paged source | `J`/`K`, `X`, `P` |
| `clip_player` | Maktaba's clip player (`ClipPlayer.tsx`) for a signed `/stream/clip` URL | an action answering `{url, start, end, expires_at}` | `Space`, `Shift+Space` 0.75×, `R`, `L`, `[` `]` |
| `transcript_line` | one editable line with flagged words; value `$value.<id>`; changes `$sel.<id>.changed` | text, direction, flags | `E`, `Esc`, `Alt+Space` |
| `word_picker` | candidates for the flagged word (`WordPanel.tsx`) | candidates | `1`–`5` |
| `actions` | up to 8 buttons: run an action, navigate, or `fix` (§5.3) | args | per button `key` |
| `form` | up to 20 fields: `text`, `textarea`, `number`, `select`, `switch`, `library-picker`, `language-picker`, `scope-picker`, `file` (§5.3) | a read action; a submit button | `Mod+Enter` |
| `progress` | a run's or deletion's progress (§7.3) | a source's row | none |
| `kv`, `badges`, `text` | the panel blocks of 54.20, read-only | a source's fields | none |
| `notice` | an i18n sentence, `info` or `warning` | none | none |

**Binding paths** are the only dynamic part, a fixed grammar with no operators:
`$param.<name>`, `$filter.<key>`, `$sel.<queue|table|lines>.<field>`,
`$sel.<transcript_line>.changed`, `$checked.<table|lines>`, `$value.<transcript_line|form>`,
`$row.<field>`, `$result.<field>`. `$sel.<transcript_line>.changed` is the list of changed
spans of that line, `[{"before", "after", "char_start", "char_len"}]`, computed by the app by
diffing the line's text with its source text on word boundaries. A field path is at most
three dotted names; any other string is a literal.

**Button `then`:** `next`, `refresh`, `stay`, `download` (the result's `url`),
`navigate:<screen>`. An action with `undo` answers `undo_args`; the app shows an undo toast
and keeps a per-tab undo stack (`U`, `Mod+Z`), as `Studio.tsx:73` does today.

**Limits:** 64 KiB a document; strings 200 characters; 50 options; plain text only. Values
from sources render as text, never markup.

### 5.3 Actions, the `fix` button, uploads and downloads

`POST /api/plugins/{id}/actions/{name}`, body checked against `input` (at most 64 KiB),
answers `{"result", "undo_args"?}` or an RFC 9457 problem.

- **`statement`:** the 54.24 executor under `SET LOCAL ROLE maktaba_fp_review`, 5 s
  `statement_timeout`, 200 rows a page, 1 MiB.
- **`host`:** a Go operation from a closed registry (`api/internal/plugins/hostops/`) with
  typed input; it resolves every library it touches from ids on the server, never from an
  argument it was given, except where an op names a target library that it then checks
  (a fix run's `library_id`).
- **The `fix` button** (Fix everywhere) is a built-in dialog, not an action: it takes the
  line's `$sel.<line>.changed` (one span; with several, the dialog asks which), calls
  `fix.preview` (§8.2), shows the counts and three example lines with their clips, offers the
  switch **Also fix future transcripts**, and on confirm calls `fix.start`. The dialog says
  plainly that a future fix from an `exact` run is applied automatically, and from a `folded`
  run is only suggested in review, because automatic rules require exact matching
  (`api/internal/handlers/review/rules.go:91`).
- **Uploads:** a form `file` field sends the file first to
  `POST /api/plugins/{id}/uploads` (multipart, at most 8 MiB, `text/csv` only, the size
  `routes.go:666` accepts today), which answers `{upload_id}` valid 10 minutes for that user;
  the action receives the `upload_id`.
- **Downloads:** an op answering a file (corrections export) answers
  `{url: "/api/plugins/{id}/downloads/{token}"}`, a token signed with the API's URL signer for
  that user, valid 5 minutes, which streams the file once.

### 5.4 Authorisation, scope and audit

Every action runs, in order (`api/internal/plugins/actions/`):

1. **Signed in.**
2. **Plugin on:** component enabled and not held, else `409 plugin_off` with the component's
   reason (`component_off:review.words`).
3. **Role:** `admin` needs `principal.IsAdmin`; `reviewer` needs `IsAdmin` or the `review`
   right (62.03). A cloud-linked sign-in with `IsAdmin` cleared stays refused, as
   `access.go:10-13` says today. `403 plugin_action_forbidden`.
4. **Input** against the schema: `422 plugin_action_invalid`.
5. **Library scope:** a reviewer who is not an admin may touch only libraries where their
   `library_acl.role` is `write` or `admin`; `403 plugin_action_library`.
6. **Session scope for statements:** screen actions run statements with a **session scope**,
   a new form of `statements.Scope` (`statements.go:91-101`) with `Invocation =
   "session:<user id>"`, no subject, and `Libraries []string` (the user's writable libraries;
   nil for an admin, meaning all). A statement header names it as `-- scope: libraries $n`,
   and the statement compares with `library_id = ANY($n)` (a nil set binds every library).
   The executor refuses a session-scope call to a statement without that header.
7. **Delete scope:** a new scope kind `inventory`. A statement with it is never served
   through the plugin API at all, so no token can run it: only the core stage
   `plugin_data_delete` runs it, directly (§6.3).
8. **Parental and placement:** screens are a surface in `api/internal/parental/surfaces.go`;
   the routes are home-only in `api/internal/router/placement.go`.
9. **Audit:** every write (a host op that writes, a write statement) writes one `audit_log`
   row: category `data`, action `plugin.action`, `target_kind = 'plugin'`, `target_id` the
   plugin id, actor, IP, source, payload `{action, ids, counts, undo_of?, run_id?}`, never
   transcript text.

### 5.5 Routes, navigation and the apps

- `GET /api/plugin-screens`: the screens the user may open, with `nav`, `path`, `apps`,
  `version`; for admins also the screens of plugins that are off (`state: "off"`).
- `GET /api/plugins/{id}/screens/{screen}?lang=`: the document with its strings in the user's
  language (`lang()` of `api/internal/plugins/panels.go:208-210`).
- **Route allowlist** `shared/plugins/screen-routes.json`:
  ```json
  {"tv.maktaba.review": {"prefixes": ["/review"],
    "replaces_core": ["/review", "/review/studio", "/review/studio/:videoId",
                      "/review/eval/:setId", "/review/similar", "/review/rules",
                      "/review/history", "/review/vocabulary"]}}
  ```
  A path outside `prefixes` is refused at load. A path that a core route also uses is refused
  unless it is listed in `replaces_core`. During the overlap release the web picks, per path,
  the screen when `/api/capabilities` answers `plugin_screens: "on"` and the screen is in
  `/api/plugin-screens`, and the core page otherwise.
- **Web** draws every block. Nav entries join the Manage list for anyone with the role.
- **Remote apps** keep their native queue screens (deferred, §13); they use the core undo
  route and the plugin's `/api/review/*` aliases, and hide their entry when the summary
  answers `plugin_off` (they already hide it on any failure).
- **TV, Players and the desktop shell:** no screens.

### 5.6 Language, direction, keyboard and accessibility

- Every label is an i18n key required in English and Arabic; Arabic plurals use all six
  forms (`web/src/pages/review/strings.test.ts` checks this today).
- The page follows the app's direction; data text takes the server's `direction`
  (`Direction()`, `review.go:118-128`) inside `<bdi>`; inputs use `dir="auto"`; key caps are
  `<kbd dir="ltr">`; time controls keep time running left to right.
- Keys are physical `KeyboardEvent.code`; a button key comes from an allowlist and may not
  clash with a block's keys on the same screen; `?` opens the generated shortcut sheet.
- `queue` and `lines` are `listbox`es with `aria-activedescendant`; `transcript_line` is a
  labelled `textbox` whose flagged words are `mark`s described by their reasons;
  `word_picker` is a `radiogroup`; `progress` a `progressbar` with polite updates; focus
  returns to the next item after `then: next`; visible focus; 44 px targets;
  `prefers-reduced-motion`. Axe tests per block in both languages.

## 6. Right B: the declared data inventory

### 6.1 Manifest

```toml
[[trusted.data]]
id        = "eval_sets"                          # ^[a-z][a-z0-9_]{0,31}$
label     = "data.eval_sets.title"
what      = "data.eval_sets.what"
on_delete = "data.eval_sets.on_delete"
tables    = ["eval_items", "eval_runs", "eval_sets"]    # ⊆ owns
estimate  = ["eval_sets", "eval_items", "eval_runs"]    # tables whose size is estimated
groups    = "review/data_eval_sets_groups"       # optional read: {group, label} per group
group_key = "eval_sets.id"                       # the indexed column a group is selected by
count     = "review/data_eval_sets_count"        # read: exact rows per table [for group $2]
examples  = "review/data_eval_sets_examples"     # read: up to 5 {title, detail, at}
delete    = ["review/data_eval_items_delete",    # ordered, leaf tables first
             "review/data_eval_runs_delete",
             "review/data_eval_sets_delete"]
batch     = 5000                                 # rows per transaction, 100..20000
```

Schema (inside `[trusted]`, `manifest_bad_data`): `id`, `label`, `what`, `on_delete`,
`tables` (1 to 10), `count` and `delete` (1 to 10 statement names) required; `estimate`,
`groups`, `group_key`, `examples`, `batch` optional. A `builtin` category kind for audit rows
is declared by the core (§6.4), not the manifest.

**Delete statements come in pairs per table:** an ungrouped one (the whole category) and,
when the category has groups, a grouped one. Each deletes at most `$1` rows of one table
with a **keyset cursor** `$2` (the last primary key deleted, stored on the deletion row), so
a batch never rescans rows deleted before. Each uses the `inventory` scope:

```sql
-- name: review/data_eval_items_delete
-- mode: write
-- scope: inventory
-- tables: eval_items
DELETE FROM eval_items WHERE id IN (
  SELECT id FROM eval_items WHERE id > $2 ORDER BY id LIMIT $1)
RETURNING id

-- name: review/data_eval_items_delete_group
-- mode: write
-- scope: inventory
-- tables: eval_items
DELETE FROM eval_items WHERE id IN (
  SELECT id FROM eval_items WHERE eval_set_id = $3 AND id > $2 ORDER BY id LIMIT $1)
RETURNING id
```

There is no `$n IS NULL OR …` form, which would defeat the index in a generic plan. The
manifest's `delete` names the ungrouped statements in order, and the build derives each
grouped name with the suffix `_group`. The job runs each statement in order, keeps the
largest returned id as the next cursor, and stops at 0 rows. Leaf rows go before the rows
they reference, so no transaction cascades into more than one page.

**Load checks**, run by `tools/plugins/statements_build.py check` against the migrated test
database (Postgres and SQLite) in CI:

1. every table in `owns` is in exactly one category, and `owns` ⊆ `db.write`;
2. every delete statement matches the paged template and its `-- tables:` names one of the
   category's tables; together they cover all of `tables`;
3. **cascade walk:** from `pg_constraint`, every foreign key with `ON DELETE CASCADE` or
   `SET NULL` whose referenced table is in the category must come from a table also in the
   category (so `eval_runs`, which cascades from `eval_sets` at
   `shared/db/migrations/0242_ml_training.sql:134`, must be in the eval-sets category, as
   `eval_items` at :74); otherwise the category is refused naming the outside table;
4. each table's grouped delete is served by a composite index whose leading columns are
   (group column, primary key) (`pg_index`), such as a new `eval_items (eval_set_id, id)`.
   An index that only starts with the group column is not enough: `word_flags_queue_idx` is
   `(library_id, status, priority)` (`0186_word_review_flags.sql:85`). Each ungrouped delete
   pages by the primary key. A category's slot adds any index it needs;
5. the order of `delete` deletes referencing tables before referenced ones.

### 6.2 What the app shows

`GET /api/plugins/{id}/data` (admin), for any plugin, installed or not:

```json
{"plugin": "tv.maktaba.review", "state": "enabled|off|absent",
 "categories": [
   {"id": "eval_sets", "label": "Eval sets", "what": "…", "on_delete": "…",
    "rows_about": 2912, "bytes_about": 1468006,
    "tables": [{"table": "eval_sets", "rows_about": 1}, {"table": "eval_items", "rows_about": 2909},
               {"table": "eval_runs", "rows_about": 2}],
    "examples": [{"title": "ar-eval-v1", "detail": "2,909 pending", "at": "…"}],
    "groups": [{"group": "<id>", "label": "ar-eval-v1"}]}],
 "builtin": [ … §6.4 … ]}
```

The page never counts large tables on demand: `rows_about` and `bytes_about` come from
`pg_class.reltuples` and `pg_total_relation_size` (on SQLite, `count(*)` over tables under
100,000 rows, else the `sqlite_stat1` estimate), shown as "about". Exact numbers come only
from a preview (§6.3).

### 6.3 Deleting: preview, confirm, run, record

1. **Preview.** `POST /api/plugins/{id}/data/deletions` with
   `{"items": [{"category": "eval_sets", "group": "<id>"}]}` inserts a
   `plugin_data_deletions` row in state `counting` and answers `{deletion_id}`. The core stage
   `plugin_data_delete` counts exactly, per item and per table (every table a cascade touches,
   `eval_runs` included), and moves the row to `previewed` with the counts and a confirm
   token (stored as a hash; the requester reads it once from
   `GET /api/plugins/{id}/data/deletions/{deletion_id}`).
2. **Confirm.** The dialog lists each item with its exact count per table, its size, its
   examples and its `on_delete` sentence. Items over 10,000 rows, and frozen eval sets, ask
   for their name to be typed. `POST …/deletions/{deletion_id}/confirm` with the token (valid
   10 minutes) moves the row to `queued`.
3. **Run.** The same stage deletes in order, `batch` rows per transaction. After each
   batch it updates the row's running totals and its cursor (`cursor` with the table and
   the last key), and it checks for cancel (`POST …/deletions/{id}/cancel`) between
   batches. Already deleted rows stay deleted; the record says how many. A restart resumes
   at the cursor.
4. **Record.** `audit_log` rows `plugin.data_delete.requested` and
   `plugin.data_delete.finished` (category `data`), and the `plugin_data_deletions` row.

**How the core stage runs a plugin's statements.** The plugin API mints tokens only for
plugin stages (`api/internal/plugins/tokens.go:225-233`), so the core stage takes no token.
The worker reads the statement text from the release-embedded bundle, the same
`firstparty.json` its runner checks, through `pipeline/src/maktaba_pipeline/plugins/firstparty.py`.
On Postgres it runs each statement in a transaction after `SET LOCAL ROLE
maktaba_fp_<plugin>`, so a delete can touch only what the plugin's role may. When that role
is unusable on this machine (`role_usable`, `pipeline/src/maktaba_pipeline/plugins/native.py:483`,
the check behind the `role_unusable` fallback at :461), the deletion does not fall back to
the worker's wider rights. It goes `failed` with `plugin_role_unusable`, deletes nothing
more, and the page offers **Try again**. On SQLite, which has no roles, the statements run as
the worker, as every first-party stage does there. Built-in categories (§6.4) are core SQL,
run as the worker. Deletion works with the plugin on, off or removed, because the stage is
core and the bundle ships with the release.

### 6.4 Built-in categories, for every plugin

| Category | Shows | Delete does |
|---|---|---|
| Stored data (`plugin_data`) | rows and bytes by subject kind and key | deletes chosen keys or kinds |
| Files (`<data>/plugins/artifacts/<id>`) | files and bytes by kind | deletes files no live row uses; others are listed with the change that uses them |
| Suggestions (`plugin_suggestions`) | open, accepted, declined | deletes open or decided ones, separately |
| Changes it made (`plugin_writes`) | still revertible, changed since, already undone, by target | **undo** the revertible ones; record rows deletable after |
| Health and activity (`plugin_health`, `plugin_invocations`, `plugin_compute_usage`, `plugin_write_lineage`) | rows, last activity | deletes them |
| **Action records** (`audit_log` rows with `target_kind = 'plugin'`, the plugin's id, action `plugin.action`) | rows by action, oldest and newest | deletes them; each deletion writes one new `audit_log` row (`plugin.data_delete.finished`: category, counts, who, when), which is not itself deletable |
| Settings (the plugin's declared sections, `rules.word_review` for review; `rules.plugins.<id>` for third-party) | which keys are set | resets to defaults |
| Grants (`plugin_grants`) | capabilities and libraries | only once the plugin is removed |

`audit_log` is append-only by trigger (`0059_audit_log_append_only.sql`). Story 62.05's slot
changes that only for a plugin's action records:

- **Postgres:** `audit_log_no_mutate()` is replaced. On `UPDATE` it still raises. On
  `DELETE` it `RETURN OLD` only when the row has `target_kind = 'plugin'` and
  `action = 'plugin.action'`, and `audit_log_delete_grants` holds a row with that
  `plugin_id` and `txid = txid_current()`. Otherwise it raises as before.
  `INSERT` and `DELETE` on `audit_log_delete_grants` are granted to `maktaba_worker` and to
  no plugin role. That does not keep the home's own processes out: they log in as the
  database owner (`tools/plugins/roles.py:8-10`), and the owner bypasses grants. The real
  protection is the `txid_current()` binding. A grant opens deletes only inside the
  transaction that wrote it. The stage inserts the grant, deletes a batch and deletes the
  grant in that one transaction, so a grant never outlives it and no other transaction can
  use it.
- **SQLite:** the 0059 triggers were created with `IF NOT EXISTS`, so the slot drops
  `audit_log_no_delete_trg` and creates it again with
  `WHEN NOT (OLD.target_kind = 'plugin' AND OLD.action = 'plugin.action' AND EXISTS (SELECT 1
  FROM audit_log_delete_grants g WHERE g.plugin_id = OLD.target_id))`. The update trigger is
  left as it is. SQLite has one writer at a time, and the stage inserts and deletes the grant
  inside the same transaction, so no other connection ever sees a grant.
- **Paging:** action records are deleted in batches keyset by `(occurred_at, id)`:
  ```sql
  DELETE FROM audit_log WHERE id IN (
    SELECT id FROM audit_log
    WHERE target_kind = 'plugin' AND target_id = $3 AND action = 'plugin.action'
      AND occurred_at >= $4 AND (occurred_at > $4 OR id > $2)
    ORDER BY occurred_at, id LIMIT $1)
  RETURNING id, occurred_at
  ```
  The cursor stores both values (`{item, table, last_id, last_at}`). This order is chosen
  over a new `(target_kind, target_id, id)` index because `audit_log_target`
  (`target_kind, target_id, occurred_at DESC`, `shared/db/migrations/0054_audit_log.sql:61-63`,
  and its SQLite twin) already gives a range scan on both databases. `audit_log` is the
  largest append-only table, and a second index on it would cost every write for one rare
  delete. Ties on `occurred_at` (rows of one transaction) are re-read only within that
  timestamp.

**Removal never deletes:** `DELETE /api/plugins/{id}?purge=true` and
`DELETE /api/components/{id}?purge=true` (for any plugin component) answer
`409 plugin_delete_itemised` with the data page's path; rollback with `clear_data=true` goes
through a preview; a removed plugin that left data is listed under **Removed, data kept**.

## 7. Data model changes (additive, one slot per story)

Slots are taken in landing order; the numbers are those free at the time of writing.

| Slot | Story | Change |
|---|---|---|
| 0245 | 62.03 | `user_rights (user_id UUID REFERENCES users(id) ON DELETE CASCADE, name TEXT NOT NULL CHECK (name IN ('review')), granted_by UUID, granted_at TIMESTAMPTZ NOT NULL DEFAULT now(), PRIMARY KEY (user_id, name))` |
| 0246 | 62.05 | `plugin_data_deletions` (below); `audit_log_delete_grants (txid BIGINT, plugin_id TEXT)` (worker role only); the replaced `audit_log_no_mutate()` and the recreated SQLite delete trigger (§6.4); `eval_items (eval_set_id, id)` and the other composite indexes the review categories need; `job_stages` row `plugin_data_delete` |
| 0247 | 62.07 | `0247_fp_roles.sql`: the whole output of `python3 tools/plugins/roles.py sql` once the review manifest is in `plugins/first-party/` (every first-party role, `maktaba_fp_review` among them), because `roles.py check` requires the newest `NNNN_fp_roles*.sql` to hold the full body (`tools/plugins/roles.py:198-247`); a `.sqlite.sql` twin that is `SELECT 1`, as `0244_fp_roles.sqlite.sql`; `job_stages` owner of `word_check` unchanged (same name) |
| 0248 | 62.09 | `0248_fp_roles_review_fix.sql`. First the tables: `review_fix_runs` and `review_fix_run_videos` (below), a partial index `transcripts (video_id) WHERE metadata->>'rules_skipped' = 'true'` for catch-up runs (62.10), and the `job_stages` row `review_fix`. Then the whole `roles.py sql` body again, which now grants `maktaba_fp_review` the two tables; the grants come after the tables they name. Its `.sqlite.sql` twin makes the tables and the row only (SQLite has no roles) |

```sql
CREATE TABLE plugin_data_deletions (
  id            UUID PRIMARY KEY,
  plugin_id     TEXT NOT NULL,
  items         JSONB NOT NULL,
  counted       JSONB,                 -- exact rows per item and table
  deleted       JSONB NOT NULL DEFAULT '{}',
  cursor        JSONB,                 -- {item, table, last_id}: where a restart resumes
  token_hash    TEXT,
  state         TEXT NOT NULL CHECK (state IN ('counting','previewed','queued','running',
                                               'done','failed','cancelled','expired')),
  requested_by  UUID NOT NULL,
  requested_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
  confirmed_at  TIMESTAMPTZ, finished_at TIMESTAMPTZ, error TEXT);
CREATE INDEX plugin_data_deletions_plugin ON plugin_data_deletions (plugin_id, requested_at DESC);
CREATE INDEX plugin_data_deletions_waiting ON plugin_data_deletions (requested_at)
  WHERE state IN ('counting','queued','running');

CREATE TABLE review_fix_runs (
  id            UUID PRIMARY KEY,
  group_id      UUID NOT NULL,         -- the runs one Fix everywhere started (one per library)
  library_id    UUID NOT NULL REFERENCES libraries(id) ON DELETE CASCADE,
  language      TEXT NOT NULL,
  before_text   TEXT NOT NULL,
  after_text    TEXT NOT NULL,
  match_mode    TEXT NOT NULL CHECK (match_mode IN ('exact','folded')),
  source_edit   UUID,                  -- the transcript_edits row the user made first
  rule_id       UUID,                  -- the rule "also fix future transcripts" made
  only_rules_skipped BOOLEAN NOT NULL DEFAULT false,  -- a catch-up run (62.10)
  rule_scope    TEXT,                  -- a catch-up run's rule scope and scope_id
  rule_scope_id UUID,
  batch_id      UUID NOT NULL,
  listed        BOOLEAN NOT NULL DEFAULT false,  -- review_fix_run_videos is complete
  cursor        UUID,                  -- the last video done (keyset over the run's videos)
  state         TEXT NOT NULL CHECK (state IN ('queued','running','done','failed','cancelled',
                                               'undo_queued','undoing','undone')),
  videos_done   INT NOT NULL DEFAULT 0, videos_total INT,
  applied       INT NOT NULL DEFAULT 0, skipped_stale INT NOT NULL DEFAULT 0,
  undone        INT NOT NULL DEFAULT 0, undo_skipped INT NOT NULL DEFAULT 0,
  created_by    UUID NOT NULL, created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  finished_at   TIMESTAMPTZ, error TEXT);
CREATE INDEX review_fix_runs_library ON review_fix_runs (library_id, created_at DESC);
CREATE INDEX review_fix_runs_group ON review_fix_runs (group_id);
CREATE INDEX review_fix_runs_waiting ON review_fix_runs (library_id, created_at)
  WHERE state IN ('queued','running','undo_queued','undoing');

CREATE TABLE review_fix_run_videos (   -- the videos a run will visit, listed once
  run_id   UUID NOT NULL REFERENCES review_fix_runs(id) ON DELETE CASCADE,
  video_id UUID NOT NULL,
  PRIMARY KEY (run_id, video_id));
```

Each with a `.sqlite.sql` twin, `SchemaRev` raised, `MANIFEST.md` and the copy-table test
updated. `tools/plugins/scope_tables.toml` gains `eval_sets` and `eval_runs` (under `[home]`:
a set spans libraries; reads are admin- or session-scoped), `eval_items`
(`library_id = "library"`, `video_id = "subject"`), `review_fix_runs`
(`library_id = "library"`), `review_fix_run_videos` (`video_id = "subject"`, `run_id` under
`[not_ids]`: reached only through its run) and `plugin_data_deletions` (`[home]`,
`catalog_only`).

No existing table is renamed, moved or rewritten; `ar-eval-v1` is untouched. Not a
migration: `review.words` gains `plugin = "tv.maktaba.review"` in
`shared/components/catalog.toml` and its pipeline mirror (62.07), and its `stages` become
`["word_check", "review_fix"]` (62.09), so the switch parks and catches up fix runs. No event is added (the canonical
event list is `shared/plugins/events.toml`).

## 8. The plugin `tv.maktaba.review`

### 8.1 What moves where

| Today | In the plugin | Core keeps |
|---|---|---|
| `/review` (`Review.tsx`) | screen `queue` | |
| `/review/studio[/:videoId]`, `/review/eval/:setId` (`Studio.tsx`) | screens `studio`, `eval` | |
| `/review/similar` (`Similar.tsx`) | screen `similar` (a `lines` block) | |
| (none) | screen `runs` (`/review/runs`): state, counts, progress, undo | |
| `/review/rules` (`Rules.tsx`) | screen `rules` | |
| `/review/history` (`History.tsx`) | screen `history` | `GET /api/videos/{id}/transcript/edits` |
| `/review/vocabulary` (`Vocabulary.tsx`) | screen `vocabulary` | |
| `WordReviewSettings.tsx` (`LibraryAdmin.tsx:338`) | screen `settings` (`/review/settings`) | |
| `/review/languages` | | Settings → Components, `/api/language-packs` |
| video page fix and undo | | `FixWord`, `POST /api/review/edits/{id}/undo`, segment clip |
| core stage `word_check` | the plugin's `word_check` (same name) | |
| rules in the transcript commit | | the call stays, gated on review (62.10) |

### 8.2 The core flow, end to end

1. **Correct a line** in `queue` or `studio`: the edit is applied at once through
   `review.resolve_flag` or `transcript.apply_edit` (`ApplyEdit`, `edit.go:197`), undoable
   from the toast.
2. **Fix everywhere** (`F`): the dialog takes the changed span (`before`, `after`) and calls
   `fix.preview` (`review.fix_preview`): for the line's library (a reviewer's only choice) or,
   for an admin, any or all of the home's libraries, it counts matches with the same
   `FindSpans` and BM25 narrowing as `SearchSimilar` over the best-scoring 2,000 videos,
   for at most 3 s (the run itself has no cap); it answers `{matches, videos, complete, examples[3]}` per library ("at least 1,240
   in 380 videos" when not complete). Modes: `exact` or `folded`; `fuzzy` is not offered for
   a run (it needs a person to check each match, on the `similar` screen).
3. **Start:** `fix.start` (`review.fix_start`) inserts one `review_fix_runs` row per library
   (one `group_id`), state `queued`, and enqueues `review_fix` for each library. With **Also
   fix future transcripts**, it also creates a `correction_rules` row scoped to that library:
   `auto_apply` when the mode is `exact`, `suggest` when `folded` (`rules.go:91`); an admin
   may choose `global` scope instead.
4. **Run:** the stage drains the library's queued runs one at a time (§8.3). Rows waiting
   behind another show as **Waiting** on the `runs` screen.
5. **See:** the `runs` screen shows state, videos done of total, applied, skipped, with a
   `progress` block; each run links to `similar` filtered to its after-text, so the user sees
   the corrected lines with their clips.
6. **Undo:** `fix.undo_run` (`review.fix_undo`) sets the run (or the whole group) to
   `undo_queued` and enqueues the stage; the rule a run made is disabled in the same step.

### 8.3 The fix-run stage: Go work in pages, driven by the queue

The search and apply logic is Go only (`similar.go:131-302`, `edit.go:197`, `UndoBatch` at
`edit.go:315`), and the API has no queue worker. So:

- `review_fix` is a stage of the plugin (subject `library`, runner `light`,
  `placement = "home"` as `plugins/first-party/plex/manifest.toml:39` does), so it parks with
  the component, shows in the queue like any job, and always runs on the home. Only the home
  serves `trusted/hostop`, as only it serves `trusted/service`
  (`api/internal/plugins/routes_service.go:12-14`). There is one live job per library (§2).
- Its Python body is a short loop. It takes the oldest `queued` or `undo_queued` run of its
  library; no row lock is needed, since one live job per library already serialises the
  drainers and SQLite has no `SKIP LOCKED`. It then calls the new plugin-API route
  `trusted/hostop` with `review.fix_page {run_id}` or `review.undo_page {run_id}` until the
  op answers `done`. It writes `job.progress` from the op's counts, checks for park or
  cancel between pages, and moves on to the next run. Before it returns it checks once more
  for queued runs.
- **Listing the videos, once.** The first `review.fix_page` calls of a run (while `listed`
  is false) fill `review_fix_run_videos`, one batch of up to 5,000 video ids per call, both
  passes keyset by video id:
  - the videos whose search doc matches, with BM25 as a filter, not an order:
    ```sql
    SELECT d.video_id FROM video_search_docs d JOIN videos v ON v.id = d.video_id
    WHERE d.library_id = $1 AND (d.language = $2 OR d.language IS NULL)
      AND v.deleted_at IS NULL AND d.video_id > $3
      AND d.search_text OPERATOR(textsearch.<@>) textsearch.to_bm25query(
            public.maktaba_normalize($4), 'video_search_docs_bm25_text') < 0
    ORDER BY d.video_id LIMIT 5000
    ```
    The score expression and the `< 0` test are `lookupSimilarVideoIDs`'s (`similar.go:477`,
    :494). Each batch walks the library's docs forward from `$3` on the primary key
    (`0232_video_search_docs.sql:30`), so every doc is scored once over the whole listing
    and no batch rescans the ones before it, as an `OFFSET` over a score order would;
  - then the videos with an active transcript and no search doc (the test of
    `similar.go:443-447`), keyset by video id in batches of 5,000, since BM25 cannot see
    them.

  Then it sets `listed` and `videos_total`. Each batch is its own transaction and its own
  call, so listing a large library is resumable and parks like any page.
- `review.fix_page` (Go), once listed, does one page. It takes the next 50 rows of
  `review_fix_run_videos` with `video_id > cursor` (the primary key serves it). It finds
  spans with `FindSpans` and applies them with `ApplyEdit` under the run's `batch_id` and
  the next `batch_seq`, with per-item savepoints so a stale span is counted in
  `skipped_stale`. It enqueues `subtitle_gen` and `index` for the touched segments
  (`followUps`, `edit.go:179`). Then it updates `cursor` and the counts, all in one
  transaction. A catch-up run (62.10) visits only transcripts marked `rules_skipped` in its
  rule's scope.
- `review.undo_page` undoes the run's `batch_id` in reverse `batch_seq`, 200 edits a page
  (`UndoBatch`'s logic), counting edits someone changed since in `undo_skipped`.
- `trusted/hostop` accepts only ops the registry marks `runner` and the plugin lists in
  `host_ops`, from a job token of that plugin. The op checks that the run's `library_id` is
  the job's subject.
- **No lost wake-ups:** enqueuing `review_fix` while the library's job is claimed or
  running sets `rerun_requested`, and when that run ends the engine inserts one follow-up
  (`pipeline/src/maktaba_pipeline/engine/enqueue.py:19`,
  `shared/db/migrations/0088_processing_jobs_subjects.sql:423-432`). A run inserted while
  the drainer is finishing is therefore picked up by the follow-up job. The drainer's final
  check covers the case of a run inserted before it returns.
- **After the plugin was off:** pending and paused `review_fix` jobs survive, but an
  enqueue while the stage was off makes no job (`skipped_component_off`). When
  `review.words` opens again, `component_catchup` runs the stage's `catchup` statement and
  enqueues `review_fix` for every library with a run that is `queued`, `running`,
  `undo_queued` or `undoing` (62.11 has the details).
- **Progress for reviewers:** the job's subject is the library, so its `job.progress`
  events carry that `library_id` and pass the `/ws/jobs` filter for anyone who may see the
  library. The `progress` block also reads the run's row (`runs.get`, session-scoped)
  every 5 s when no event has arrived.

### 8.4 Manifest summary

```toml
id      = "tv.maktaba.review"
runtime = "native-python"

[trusted]
runner    = "light"
component = "review.words"
db.read   = ["app_settings", "libraries", "speakers", "transcripts",
             "transcript_segments", "videos", "language_packs", "processing_jobs",
             "processing_done_subjects", "search_terms", "video_search_docs"]
db.write  = ["word_flags", "transcript_edits", "transcript_segments", "transcripts",
             "correction_rules", "eval_sets", "eval_items", "eval_runs", "vocabulary",
             "vocab_pairs"]                 # 62.09 adds review_fix_runs, review_fix_run_videos
owns      = ["word_flags", "correction_rules", "eval_sets", "eval_items", "eval_runs",
             "vocabulary", "vocab_pairs"]   # 62.09 adds the same two
settings  = ["word_review"]
host_ops  = [ … 62.08 and 62.09 … ]
```

`processing_done_subjects` is read by `word_check`'s backfill (`word_check.py:277`),
`search_terms` and `video_search_docs` by Find Similar (`similar.go:224-302`, :442-480).

Data categories: **suspect words** (`word_flags`); **correction rules**
(`correction_rules`); **vocabulary** (`vocab_pairs`, then `vocabulary`; deleting it changes
the words transcription is primed with); **eval sets** (`eval_items`, `eval_runs`, then
`eval_sets`; one group per set; deleting a set also deletes the model comparisons run on
it, which the preview counts); **fix runs** (added by 62.09 with its tables:
`review_fix_run_videos`, then `review_fix_runs`; deleting the records does not undo the
fixes, and a run that is not finished or undone cannot be deleted); and the built-in
**action records**. `transcript_edits` and transcripts
belong to the transcription plugin (its inventory is deferred).

The plugin's `[trusted]` also has `catchup = {review_fix = "review/fix_catchup_libraries"}`
(62.11), and `db = "postgres"` on the screens and actions of §8.5.

### 8.5 Postgres only: Find Similar, Fix everywhere and fix runs

Find Similar is Postgres-only today. Its SQL uses `pg_textsearch`'s `<@>`, `to_tsquery` over
`search_tsv` and `SET LOCAL` (`api/internal/handlers/review/similar.go:31`, :293, :477), and
it is tested only in `similar_pg_test.go`. Fix everywhere and fix runs reuse that search, so
they are Postgres-only too. On a SQLite home (`store.IsSQLite`,
`shared/components/store/store.go:167`):

- `GET /api/plugin-screens` leaves out every screen marked `db = "postgres"` (`similar`,
  `runs`), and each screen document leaves out the blocks and buttons bound to an action
  marked `db = "postgres"`: the `fix` button on `transcript_line`, **Apply to existing
  transcripts** on `rules`, and the catch-up offer;
- such an action answers `409 plugin_action_needs_postgres`, and `trusted/hostop` refuses
  the ops behind them in the same way;
- `GET /api/capabilities` answers `plugin_db: "sqlite"`, so a client can say why;
- the tables of slot 0248 exist through its `.sqlite.sql` twin and stay empty, and the
  fix-runs category counts 0;
- the transcript commit does not mark `rules_skipped` (62.10), because no catch-up could
  use the mark.

`db` is an optional key of `[[trusted.screen]]` and `[[trusted.action]]` (62.01), `"any"` by
default.

## 9. API surface

| Method and path | Story | Purpose |
|---|---|---|
| `GET /api/plugin-screens` | 62.02 | screens and nav the user may open |
| `GET /api/plugins/{id}/screens/{screen}` | 62.02 | one screen document with its strings |
| `POST /api/plugins/{id}/actions/{name}` | 62.02 | run an action |
| `POST /api/plugins/{id}/uploads` | 62.02 | a file for an action (8 MiB, CSV) |
| `GET /api/plugins/{id}/downloads/{token}` | 62.02 | a file an action made |
| plugin API `trusted/hostop` | 62.09 | a runner calls a runner-marked host op |
| `GET /api/users/{id}/rights`, `PUT`/`DELETE /api/users/{id}/rights/review` | 62.03 | the review right |
| `GET /api/plugins/{id}/data` | 62.05, 62.06 | the inventory, estimated |
| `POST /api/plugins/{id}/data/deletions` | 62.05 | start a preview |
| `GET /api/plugins/{id}/data/deletions[/{did}]` | 62.05 | records, counts, token |
| `POST /api/plugins/{id}/data/deletions/{did}/confirm`, `/cancel` | 62.05 | run or stop |
| `GET /api/plugins/{id}/writes?state=revertible\|changed\|undone` | 62.06 | the changes, by state |
| `DELETE /api/plugins/{id}?purge=true`, `DELETE /api/components/{id}?purge=true` | 62.06 | `409 plugin_delete_itemised` |

New problem codes (English and Arabic): `plugin_off`, `plugin_action_forbidden`,
`plugin_action_library`, `plugin_action_invalid`, `plugin_action_unknown`,
`plugin_delete_itemised`, `plugin_delete_token`, `plugin_upload_invalid`,
`manifest_bad_screen`, `manifest_bad_action`, `manifest_bad_data`, `manifest_missing_string`.

## 10. Stories, in build order

| Story | Phase | Summary | Slot |
|---|---|---|---|
| [62.01](story-62-01-trusted-screens-manifest.md) | 1 | Trusted keys (`screen`, `action`, `owns`, `data`, `host_ops`), `screen@1`, route allowlist, validators | |
| [62.02](story-62-02-screens-actions-api.md) | 1 | Screens and actions API, host-op registry, session and inventory scopes, uploads, downloads, audit | |
| [62.03](story-62-03-reviewer-right.md) | 1 | The `review` right | 0245 |
| [62.04](story-62-04-web-screen-renderer.md) | 1 | The web app draws screens | |
| [62.05](story-62-05-data-inventory.md) | 2 | Inventory: estimates, ordered paged deletes, cascade check, preview job, action records | 0246 |
| [62.06](story-62-06-itemised-third-party.md) | 2 | Built-in categories for every plugin; no route deletes on removal | |
| [62.07](story-62-07-review-plugin-package.md) | 3 | The `tv.maktaba.review` package; `word_check` moves | 0247 |
| [62.08](story-62-08-review-screens.md) | 3 | Review host ops and screens at the same URLs; core routes kept | |
| [62.09](story-62-09-fix-runs.md) | 3 | Fix everywhere: preview, runs listed once then paged, the `runs` screen, undo, future rule; adds the fix-runs category | 0248 |
| [62.10](story-62-10-rules-gated.md) | 3 | Rules stay in the transcript commit, gated on the home's review state; `rules_skipped` marks and catch-up runs | |
| [62.11](story-62-11-lifecycle-rollout.md) | 3 | Off, removed, installed again; retiring the old pages | |

## 11. Rollout

1. Phases 1 and 2 ship the rights with no screen using them, behind `plugin_screens`; the
   old pages run unchanged.
2. 62.07 ships the plugin with `word_check` moved and preinstalled per 54.48: on where
   `review.words` is on, off where it is off. Parity (54.26) covers `word_check`.
3. 62.08 to 62.10 ship the screens and the flow; for one release the web picks screen or
   page per path (§5.5).
4. 62.11 removes the old pages and narrows the `component_off` exemption to the core routes
   once the end-to-end tests pass in both languages.
5. The `/api/review/*` aliases stay while the Remote apps use them.

## 12. Risks

- **Screen grammar creep:** versioned (`screen@1`); new blocks need a story; no expressions.
- **Long runs on big libraries:** pages of 50 videos keep transactions short; a crash resumes
  at `cursor`; a run can be cancelled between pages.
- **Delete statements are powerful:** template check, cascade walk, inventory scope only for
  the core stage, preview token, batches, cancel, record.
- **Audit rows deletable:** only the plugin's `plugin.action` rows, only by the core stage,
  and each deletion is itself recorded and not deletable.
- **Reviewer scope leaks:** every reviewer read is session-scoped (`= ANY($n)`), and the
  check refuses a reviewer statement without it.
- **Rules with review off:** while review is off on the home, new transcripts get no rules.
  The commit marks each one (`transcripts.metadata.rules_skipped = true`). Turning
  review on again offers catch-up runs over exactly the marked transcripts, and clears in
  batches the marks that no enabled `auto_apply` rule applies to (62.10).

## 13. Decisions and deferrals

Decided (recorded here; the inbox requests are withdrawn):

- **Reviewer scope:** libraries where the user has `write` or `admin`.
- **Audit rows:** the plugin's action records are listed in its inventory and deletable; each
  deletion writes one new audit row with what was deleted (category, counts, who, when).
- **Remote apps:** keep their native queue screens on the existing routes.
- **Video page fix:** stays in the core, with its undo and history routes.
- **Deleting suspect words while word check is on:** the dialog offers **Delete and stop
  checking** (turns the plugin off in the same step) next to plain **Delete**, and says
  that plain delete lets a recheck flag them again.

Deferred, with the reason:

- **Build an eval set from a form:** `POST /api/review/eval-sets` already creates a set; the
  sampled build stays on the CLI for now.
- **Remote apps drawing screens:** their native screens keep working.
- **The transcription plugin's inventory:** deleting transcripts cascades into
  `word_flags`, `transcript_edits` and `eval_items` (`0186`:45, `0187`:24, `0242`); it waits
  until the cascade-safe delete of 62.05 has run on review's own data.
- **Rules as their own stage:** the in-commit call stays (62.10); a stage would rebuild
  subtitles and the index after the fact.

## 14. Acceptance criteria

1. A first-party manifest with `[[trusted.screen]]`, `[[trusted.action]]` and
   `[[trusted.data]]` loads; the same keys elsewhere fail with `plugin_trusted_field`.
2. **The flow:** a reviewer with `write` on library A corrects a word in the queue, presses
   **Fix everywhere**, sees the preview count, starts the run with **Also fix future
   transcripts**, watches it on **Runs** to `done` with progress, opens the corrected lines,
   and undoes the run; a new transcript in A has the word fixed (exact) or suggested
   (folded). Every write has an `audit_log` row. In English and Arabic, by keyboard alone.
3. A run over 12,000 matches in 900 videos completes with no cap, resumes after a runner
   crash without editing a match twice, and undoes fully except edits changed since.
4. With the plugin off or removed: its screens and nav are gone, its actions and aliases
   answer `409 plugin_off`, `word_check` and `review_fix` jobs park, rules stop applying,
   every review row is unchanged, and the video page's fix, undo and history still work.
   Installing it again resumes all of it.
5. The data page shows every category with estimated sizes; a preview gives exact counts
   per table (`eval_runs` included); a confirmed delete runs in batches with progress, can be
   cancelled, and is recorded; deleting action records leaves one new audit row.
6. No route deletes on removal; a third-party plugin's data page itemises and deletes each
   built-in category on its own.
7. `ar-eval-v1` and its 2,909 pending clips are byte-identical after every migration, the
   plugin's install, and a removal and reinstall.
8. On a SQLite home, `similar` and `runs` are not listed, the `fix` button is absent, and
   `fix.start` answers `409 plugin_action_needs_postgres`; the queue, studio, rules, eval and
   vocabulary screens work.
9. On a home that never touched the `review.words` switch (no `components` row), rules
   apply in the transcript commit and no transcript is marked.
