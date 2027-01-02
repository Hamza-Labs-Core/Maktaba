# Maktaba's own plugins

> **Status: the foundation is on `main`** (Epic 54 Phase 4, stories 54.22-54.27): the trusted
> manifest, the native runner and its sandbox, the named statements and their roles, the
> graph from manifests with the per-stage switch, and the parity proof. **Wave 1 has moved**:
> `promo_links`, `clip_groups`, `topic_collections` and `rate_style` run in
> `tv.maktaba.classify` ([its folder](https://github.com/Hamza-Labs-Core/Maktaba/tree/main/plugins/first-party/classify)).
> **Wave 2 has moved**: `thumb_small` and `chapter_thumbs` run in `tv.maktaba.thumbnails`, and
> `subtitle_gen` in `tv.maktaba.subtitles`, the first stages that read media, run ffmpeg and
> write files. **Wave 3 has moved**: `transcribe` and `second_listen` run in
> `tv.maktaba.transcription`, and the search index, chapters and topics in
> `tv.maktaba.semantic-search`. **Wave 5 has moved**: the conversion to MP4 runs in
> `tv.maktaba.convert`, and finding and merging duplicates, the file trash and restoring
> from it in `tv.maktaba.dedup`. **Wave 6 has moved**: the YouTube listings, downloads and
> exact dates run in `tv.maktaba.youtube`, and the repair of broken downloads in
> `tv.maktaba.repair`, the first stages that reach the network. **Wave 7 has moved**: the
> channel planner and writer run in `tv.maktaba.livetv`, and staging, swapping, rolling back
> and cleaning up TV changes in `tv.maktaba.livetv-slots`. **Wave 8 has moved**: Plex Live
> TV runs in `tv.maktaba.plex`, through the home's service door (the Plex library sync and
> the dizqueTV plugin were removed since). **Wave 4 has moved**: `detect`, `tag`, `check_tags`,
> `check_clips`, `books` and `review_pages` run in `tv.maktaba.classify`, the model's questions
> through the plugin API's `compute.generate`; `enrich` stays in the worker for now. **Wave 9
> has moved the core stages**: finding the videos, reading their length, identity, thumbnail
> and audio fingerprints, linking them to their YouTube pages and the access check run in
> `tv.maktaba.core-media`; `thumbnail` joins `tv.maktaba.thumbnails` and `extract` joins
> `tv.maktaba.transcription`. Two stages stay in the core: `component_catchup` and
> `categorize`.

Maktaba's own stages (thumbnails, transcription, the classifiers, the YouTube downloads and
the rest) become **first-party plugins**: the same manifest, the same tokens and the same plugin
API as yours, with a few rights no third-party plugin can have. This page says what those are,
how they are kept in check, and how a stage moves.

## Native, trusted, behind the same interface

A first-party plugin runs as Python in `maktaba-plugin-runner`, one process per **runner group**
(`light`, `files` for the plugins that rewrite or move library files, `ml`, `index`, `net`,
`service`, and `fp` for fingerprints). A shared group's runner starts when the worker has a
job for it and stops after an idle minute, so an idle home runs none; until it is up, the
worker runs the job itself. A group whose components are all off is held: nothing starts it.
A runner has no
database password and no secrets: the supervisor strips them from its environment and the
runner refuses to start if any is there. Before it imports a plugin it

1. checks that the first-party bundle and every file of its group's plugins are the bytes the
   release's signed wheel installed (`plugin_trusted_unsigned` otherwise);
2. applies its OS sandbox to itself: Seatbelt on macOS; Landlock and seccomp on Linux. The
   sandbox allows only what the group's manifests declare: the files of its areas, its media
   tools, the GPU, and the network only for a group that lists hosts. On Windows the runner
   runs in its group's own AppContainer and Job Object, which the supervisor's launcher
   applies before it starts, and the runner refuses to serve outside it (see
   [the sandbox](sandbox.md)).

The queue worker dispatches a job to the runner with the same kind of per-job token as a
third-party plugin's. The job's progress, log and events go back to the worker, which is the
only one that writes the queue's tables.

### What a runner may publish

A runner's live events (the `publish` request on the job's connection) go onto the `jobs`
channel that every web client and app reads, so the worker checks each one before it
publishes it:

| Kind | Payload |
| --- | --- |
| `job.progress` | `{"job": JobRef}`: the job's id, stage, state, subject and library, its label, attempts, times and progress document; no other key |
| `job.log` | `job_id`, `stage`, `level` (`debug`, `info`, `warn` or `error`), `kind`, `message`, and optionally `subject_label` and a `data` object; no other key |

1. **Only these kinds.** `job.started`, `job.finished` and `job.failed` are the worker's
   own; any other kind is refused (`unknown_kind`).
2. **At most 64 KiB** of compact JSON (`oversize`).
3. **The kind's schema**: every required key, no unknown key, each value of its type, strings
   of at most 4096 characters (`schema`).
4. **Only its own topic**: the job id and stage the payload names are the running job's
   (`topic`).
5. **Only ids in its scope**: a `job.progress` ref's subject kind, subject id and library id
   are the job's, compared as uuids, the way the plugin API compares a statement's ids
   (`scope`).

A refused event is an error back to the runner's code (`plugin_publish_refused: <reason>:
<detail>`), nothing is published, and the worker logs `plugin_publish_refused` with the
plugin, the kind, the reason and the payload's size; never the payload, which can carry a
title. The job's progress and log lines have their own requests, which the worker writes
with the job's own values, so a stage rarely publishes at all.

## The trusted manifest

A first-party manifest is the [manifest](manifest.md) you know with a `[trusted]` table and
richer `[[stage]]` entries. Every key marked `x-trusted-only` in the schema is refused in any
other manifest with `plugin_trusted_field`, and so is the `dup_group` subject. (A stage of
yours may share a name with one of Maktaba's: its queue is always `p_<hash>_<name>`.) Only
the manifests built into the release are read with
their `[trusted]` table: the server embeds them, and nothing on disk can add one.

```toml
id         = "tv.maktaba.classify"
runtime    = "native-python"

[trusted]
runner     = "light"
component  = "classify"            # its Epic 51 component: the Components page's switch
db.read    = ["series_seasons", "videos", "app_settings"]
db.write   = ["promo_links"]
settings   = ["groups", "detect"]  # the rules.* sections it reads

[[stage]]
name       = "promo_links"         # the exact name: queue rows carry over
subject    = "library"
pool       = "cpu"
lane       = "seasons"
lane_order = 22
version    = 1
entry      = "maktaba_fp_classify.stages.promo_links:IMPL"
```

### A plugin with a speech engine

Every plugin needs at least one `[[stage]]`, with one exception: a plugin of Maktaba's that gives
transcription a **speech engine**. `tv.maktaba.tinyasr` is the first (story 54.55):

```toml
id        = "tv.maktaba.tinyasr"

[trusted]
component = "transcription.tinyasr"   # its switch: off until an admin turns it on
speech    = "tinyasr"                 # the engine `transcribe` may use while it is on
settings  = ["tinyasr"]
```

The engine is a program with its models in an asset pack (`tool.tinyasr`), which the component
requires, so turning the plugin on installs it. The `transcribe` stage of
`tv.maktaba.transcription` runs the program inside its own runner: that plugin's manifest lists it
in `exec`, and the sandbox lets the runner start the pack's own copy and no other. The
`second_listen` stage, in the same runner, asks it about the places where Whisper and Cohere
disagree and Cohere does not repeat itself, as a witness whose own words are never used. The worker
reads the switch and sends it with each job. The engine is not part of either stage's fingerprint, so
turning it on or off queues nothing again.

`speech` is a trusted key: a third party's manifest that has it is refused with
`plugin_trusted_field`, and a manifest with neither a stage nor `speech` with
`manifest_missing_key`.

### Screens, actions and data

A built-in plugin can also bring pages to the web app, the actions those pages call, and the
rows it keeps that Settings can count and delete (Epic 62). Only the trusted mode reads these
keys. A third party's manifest that has them is refused with one `plugin_trusted_field` per
key, for example `trusted.screen`.

```toml
[trusted]
owns     = ["word_flags"]                       # the tables its data categories cover
host_ops = []                                   # host operations its actions may call
catchup  = { review_fix = "review.fix_catchup_libraries" }  # a read per stage it catches up

[[trusted.screen]]
id   = "queue"
path = "/review"                  # under the plugin's prefixes (shared/plugins/screen-routes.json)
file = "ui/screens/queue.json"    # a screen@1 document (shared/plugins/screen.schema.json)
role = "reviewer"                 # reviewer or admin
apps = ["web"]
nav  = { section = "manage", label = "screen.queue.nav", icon = "check", order = 10 }
db   = "any"                      # or postgres

[[trusted.action]]
name      = "flags.resolve"
kind      = "statement"           # a statement it names, or kind = "host" with op = "..."
statement = "review.flags_resolve"
role      = "reviewer"
input     = "actions/args.json"   # the JSON Schema its arguments must meet
undo      = "flags.reopen"
confirm   = "confirm.resolve"     # an i18n key

[[trusted.data]]
id        = "word_flags"
label     = "data.word_flags.title"
what      = "data.word_flags.what"
on_delete = "data.word_flags.on_delete"
tables    = ["word_flags"]
estimate  = ["word_flags"]
count     = "review.data_word_flags_count"
delete    = ["review.data_word_flags_delete"]
batch     = 5000                  # 100 to 20000 rows a pass
```

The rules each validator applies (Go, Rust, Python and the TypeScript SDK agree on the shared
corpus in `shared/plugins/testdata/manifests`):

- **A screen's path** is under one of the plugin's prefixes. A path a core page already takes
  is refused unless the plugin's entry in `screen-routes.json` lists it under `replaces_core`.
  Its `:params` are the only `$param.<name>` its screen may read. Refused:
  `manifest_bad_screen`.
- **An action** names a statement its package has, or a host operation the host knows. Its
  `input` file is a JSON object of at most 16 KiB. Its `undo` is another of its actions. A
  reviewer's read must be scoped to the libraries the reviewer may see (`-- scope: libraries
  $n`). Refused: `manifest_bad_action`.
- **A data category** counts with a read, and deletes with writes scoped to the inventory, one
  table each, in pages of `batch` rows. A category with `groups` has a `_group` twin of each
  delete. Its categories together cover every table in `owns`. Refused: `manifest_bad_data`.
- **Every i18n key** a screen, action or category names is in both `i18n/en.json` and
  `i18n/ar.json` (`manifest_missing_string`).

A screen@1 file is at most 64 KiB of JSON: a `title`, a `layout` (`workbench`, `list`, `form`
or `dashboard`), named `sources` (each an action and its arguments), and 1 to 20 `blocks` of
fixed types (`header`, `filters`, `queue`, `table`, `lines`, `clip_player`, `transcript_line`,
`word_picker`, `actions`, `form`, `progress`, `kv`, `badges`, `text`, `notice`). Each string is
at most 200 characters, with no HTML and no script. A value that starts with `$` is a binding:
`$param.<name>`, `$filter.<key>`, `$sel.<block>.<field>`, `$checked.<block>`, `$value.<block>`,
`$row.<field>` or `$result.<field>`. A button's `key` may not clash with a key its blocks
reserve, such as `J` and `K` in a queue. `tools/plugins/bundle.py` checks each built-in
manifest this way with its package's files, and carries those files in the bundle.

### The screens and actions API

The API serves these screens and runs their actions itself (`api/internal/plugins/actions`).
None of these routes is open to a restricted account, a cast session or a Maktaba Cloud
sign-in, and `GET /api/capabilities` answers `plugin_screens: "on"` on a server that has them.

| Route | What it does |
|---|---|
| `GET /api/plugin-screens` | The screens the person may open, each with its menu entry in their language. An admin sees every screen, with `state` `on` or `off`. |
| `GET /api/plugins/{id}/screens/{screen}` | One screen's document, with the plugin's strings it uses in the person's language. |
| `POST /api/plugins/{id}/actions/{name}` | Runs one action. The body is the action's input. |
| `POST /api/plugins/{id}/uploads` | Keeps one CSV file (`text/csv`, at most 8 MiB) for 10 minutes. An action reads it once by its `upload_id`, for the same person and plugin only. |
| `GET /api/plugins/{id}/downloads/{token}` | Serves a file an action made, once, to the person it was made for, within 5 minutes. |

A screen's strings include the words of the values its blocks show, which the document names no
key for. Give each value a word in English and Arabic: `badge.<value>` for a badge,
`kv.<field>` and `kv.<field>.<value>` for a record's field and its values, `header.<field>` for
a count, `reason.<code>` for why a word is flagged and `source.<code>` for where a suggestion
comes from. A value with no word is shown as its identifier with spaces ("Auto apply").

An action's checks run in this order, and the first that fails answers:

1. signed in (`401`);
2. the plugin on (`409 plugin_off`, with `reason` `component_off:<component>`);
3. the action's role (`403 plugin_action_forbidden`): `admin`, or `reviewer` for a person who
   holds the review right;
4. the body against the action's `input` schema (`422 plugin_action_invalid`);
5. every library the action touches is one the person may change, `write` or `admin` in
   `library_acl` (`403 plugin_action_library`).

**The review right.** A person who is not an admin passes a `reviewer` check only while they
hold the `review` right (`user_rights`), on a sign-in of their own: a sign-in through Maktaba
Cloud, a restricted TV and a cast session hold no right. An admin holds every right. One rule,
`authz.CanReview(ctx, source, principal, library)` in `api/internal/auth/authz/review.go`,
decides it: an admin, or the right and a `write` or `admin` role on that library.
`authz.ReviewLibraries` is the set a session scope binds. An admin grants the right in
Manage → Users, or through the API:

| Route | What it does |
|---|---|
| `GET /api/users/{id}/rights` | `{"rights": ["review"]}`: the rights the user holds (every right for an admin). Admins only. |
| `PUT /api/users/{id}/rights/review` | Grants it. A change writes one `audit_log` row (category `admin`, action `user.right.grant`). Admins only. |
| `DELETE /api/users/{id}/rights/review` | Revokes it (`user.right.revoke`); the person's next action answers `403`. Admins only. |

`GET /api/auth/me` answers the session's `rights`, and a change sends `user.rights` (no
payload) on `/ws/home`, so an app reads its session again and shows or hides its review
entry. A deleted user's rights go with them; their edits keep their user id.

The `input` schema is a strict part of JSON Schema: `type`, `properties`, `required`,
`additionalProperties`, `enum`, `const`, `pattern`, `minLength`, `maxLength`, `minimum`,
`maximum`, `items`, `minItems`, `maxItems`, `uniqueItems` and `format: uuid`. Annotations
(`title`, `description`, `default`, `$schema`) and `x-` keys are ignored. Any other keyword
makes the action fail, so a schema can never let through a value it was meant to refuse. A
statement action lists its positional arguments in `x-args`, in order: each is a property of
the input, and `libraries` is the slot the host fills.

A statement action runs as `session:<user>`. Its header says `-- scope: libraries $n`, and the
host writes the person's libraries into `$n`, whatever the screen sent: every library for an
admin, otherwise those the person may change. A row the statement names by id must be in one
of them. A session may not call a statement scoped to a job (`subject`, `library` and the
rest), and a job may not call a `libraries` statement. A statement scoped `inventory` (the
deletes of a data category) is never served through the plugin API at all: only Settings
runs it. A read answers `{rows, more}`, at most 200 rows. A write answers `{count}`.

A host action calls an operation of the host's closed list
(`api/internal/plugins/hostops`, exported to `shared/plugins/hostops.json` by
`go run ./cmd/hostops-export`, which `-check` keeps current). An operation decodes its own
input, names the libraries it touches, and runs a write in one transaction with its audit
row.

Every action that writes adds an `audit_log` row: category `data`, action `plugin.action`,
target the plugin, `actor_source` `screen`. Its payload holds the action's name, the ids
it touched and its counts, never a text the person typed. The body is at most 64 KiB, an
answer at most 1 MiB, and a person may run 20 actions a second (40 at once), then `429`.

### How the web app draws a screen

The web app draws a screen itself, from its document, in `web/src/components/PluginScreen`.
A plugin ships no code to the browser. The screen's answer also carries `name` (the plugin's
name in the person's language) and `actions`: for each action the screen calls that has an
`undo` or a `confirm`, those two names. When the screen has a Fix everywhere button, `actions`
also lists `fix.preview` and `fix.start`.

- **Where it opens.** A screen at a path a core page uses (`replaces_core` in
  `shared/plugins/screen-routes.json`) takes that page's place while the plugin is on. When
  the plugin is off, the core page shows. A screen at a new path opens there. When its plugin
  is off, an admin sees "{name} is off." with a link to Manage → Components, and anyone
  else sees the app's 404. A screen with a `nav` entry joins the web app's Manage menu, in place
  of the core entry with the same path and in that entry's group. An entry at a new path joins the
  group its path belongs to (`/review` is in Processing; `screens` in `web/src/nav/entries.ts`),
  and the Plugins group otherwise. A reviewer who is not an admin gets the switch between Watch
  and Manage, and a Manage menu with only these entries.
- **Values are text.** A value from a source or an answer is shown as plain text, never as
  HTML. A link opens only on this home. A clip is played only from a path on this home. A
  download is followed only from the plugin's own download route. A lint rule keeps
  `dangerouslySetInnerHTML` and `innerHTML` out of the renderer.
- **Bindings.** An argument is `$param.x`, `$filter.x`, `$sel.<block>.<field>`,
  `$sel.<line>.changed`, `$checked.<block>`, `$value.<block>`, `$row.<field>` or
  `$result.<field>`, with at most three names after the root. Any other string is a literal,
  and the app never evaluates it. An argument whose value is absent is left out of the call.
- **Paging.** A source with `page: "cursor"` is asked for its next page with a `cursor`
  argument. The app takes the cursor from the answer's `next` or `cursor`, else from the last
  row's `cursor` or `id`.
- **After an action.** `then: "next"` takes the item off the queue and moves to the next one.
  `refresh` reads the sources again; it is the default. `stay` changes nothing, `download`
  follows the file, and `navigate:<screen>` opens another screen. An action with an `undo`
  that answers `undo_args` goes on the plugin's undo stack, and U, Ctrl+Z or the toast's
  Undo button runs the undo action. An action with a `confirm` asks first.
- **A correction.** A `transcript_line` shows what the person changed in the line, word by
  word, as "before → after" spans in code points. The Fix everywhere button opens a dialog
  that previews the matches per library with `fix.preview` ("at least" while the count is
  incomplete), with three example lines and their clips. The dialog offers the matching
  mode, `exact` or `folded`, and the switch "Also fix future transcripts". A future fix from
  an exact run is applied automatically. A future fix from a folded run is only suggested in
  review. For an admin, the dialog also offers the libraries (this one, all, or some) and the
  scope of the future rule. It starts the run with `fix.start`
  `{before, after, match_mode, libraries, future: {on, scope}}`.
- **Keys.** Shortcuts use the physical key (`KeyboardEvent.code`), so they work the same on
  an Arabic layout. J and K (or ↓ and ↑) move, Space plays, Shift+Space plays slowly, R
  replays, L loops, [ and ] nudge, E edits the line, 1 to 5 pick a candidate, X checks and P
  plays a row, / searches, U undoes and ? lists the keys. A button's `key` runs it. In the
  line, Enter runs the Enter button, Esc leaves the line and Alt+Space replays. A focused
  button keeps Enter and Space.
- **A refusal.** Each problem the actions API answers has its own words in English and
  Arabic (`plugins.error.*`). `plugin_off` turns the open screen into its off state.

### A plugin's data: the inventory and its deletes

Settings shows each plugin's declared data at `/settings/plugins/{id}/data`, from
`GET /api/plugins/{id}/data` (admins only, story 62.05). The page works with the plugin on, off
or removed: the categories come from the manifest built into the release, and no plugin code
runs. Each category shows its tables with their rows and size **about**: the planner's
estimates (`pg_class.reltuples` and `pg_total_relation_size`; on SQLite a count under 100,000
rows, else `sqlite_stat1`), never a count on demand. Its examples and groups are its own reads,
run as the plugin's role for at most 5 seconds. Every plugin also has its **action records**,
the `plugin.action` rows of `audit_log` that name it.

Deleting is always a separate choice, in three steps:

1. **Count exactly.** `POST /api/plugins/{id}/data/deletions` with `{"items": [{"category",
   "group"}]}` records the deletion as `counting` and queues the core stage
   `plugin_data_delete`, which runs each category's `count` read (its `_group` twin, with `$1`
   the group, for one group) and moves the deletion to `previewed`.
2. **Confirm.** The admin who asked reads the confirm token once from
   `GET …/deletions/{did}`. `POST …/deletions/{did}/confirm` with it, within 10 minutes of the
   count, queues the deletion; later it answers `409 plugin_delete_token` and the deletion is
   `expired`.
3. **Run.** The same stage runs the category's deletes in order, leaf tables first, `batch`
   rows a transaction. After each batch it stores the running totals and the keyset cursor in
   the deletion's row, in that transaction, so a restart resumes there; `POST …/cancel` stops
   it after the batch it is in. On Postgres each transaction is `SET LOCAL ROLE
   maktaba_fp_<plugin>`; where this machine cannot take that role the deletion fails with
   `plugin_role_unusable` and deletes nothing with the worker's rights. When it ends, one
   `plugin.data_delete.finished` row in `audit_log` says what was deleted, by whom and when.

The stage keeps one job: deletions run one at a time, oldest first, and a later one shows as
**Waiting**. Action records are deleted by the core, `(occurred_at, id)` a page over the
`audit_log_target` index: `audit_log` stays append-only, except that a grant in
`audit_log_delete_grants` bound to `txid_current()` lets the transaction that wrote it delete
that plugin's `plugin.action` rows (slot 0246).

A delete statement is one table's keyset page, and only this form is accepted (the validators
and `tools/plugins/statements_build.py check`); the `_group` twin adds `group_col = $3 AND`
in both places:

```sql
DELETE FROM eval_items WHERE id > $2 AND id <= (
  SELECT id FROM (SELECT id FROM eval_items WHERE id > $2 ORDER BY id LIMIT $1) page
  ORDER BY id DESC LIMIT 1)
RETURNING id
```

The form `id IN (SELECT … LIMIT $1)` is refused: Postgres plans it as a scan of the whole table
when the page is large. `statements_build.py check --db sqlite --db postgres` also checks each
category against a migrated database: a key that cascades or sets null into a category's table
must come from a table in the category, a grouped delete needs an index on (group column,
primary key), and the deletes go leaf tables first.

### The categories every plugin has

The same page and the same count, confirm and run steps serve every plugin, a third-party one
included (story 62.06). Beside a Maktaba plugin's declared categories, `builtin` in
`GET /api/plugins/{id}/data` lists, in order:

| `id` | What it holds | Its groups |
|---|---|---|
| `stored_data` | `plugin_data` by subject kind and key, with examples and bytes | `kind:<kind>`, `key:<kind>:<key>` |
| `files` | the files under `<data>/plugins/artifacts/<id>/`; `used_files` are those a live row uses (a video's poster, a subtitle not deleted), each with the write that made it | `unused` |
| `suggestions` | `plugin_suggestions` by status | `open`, `decided` |
| `writes` | `plugin_writes` as `revertible`, `changed` (since) and `undone`, by the shared test `shared/plugins/write_revertible.sql` | `undone`, `changed` |
| `health` | `plugin_invocations`, `plugin_compute_usage`, `plugin_write_lineage`, `plugin_health` | none |
| `action_records` | the `plugin.action` rows of `audit_log` | none |
| `settings` | each setting of the plugin's declared sections, with its value: `rules.<section>` for a Maktaba plugin's `[trusted] settings`, `plugins.<id>` for any other | none |
| `grants` | `plugin_grants`, deletable only once the plugin is removed | none |

The core stage deletes these as the worker, never as the plugin's role, a page of row addresses
at a time (`ctid` on Postgres, `rowid` on SQLite), so a restart resumes where it stopped. A
revertible write is never deleted: **Undo its changes** (`POST /api/plugins/{id}/writes/revert`
with `{"all": true}`) reverts it first. A file a live row uses stays; the settings reset takes
the same lock and writes the same `settings.reset` audit row as the Components page's reset.
`GET /api/plugins/data-kept` lists the removed plugins that left any of this.

Removing a plugin deletes none of it, and runs no migration: `DELETE /api/plugins/{id}?purge=true`
and `DELETE /api/components/{id}?purge=true` (for a component a plugin implements) answer
`409 plugin_delete_itemised` with `data_page`, and `maktaba-server plugins remove --purge` does the
same. A rollback to a version that cannot read the data (`plugin_data_newer`) clears only
`plugin_data`, with the token of a confirmed count of that category: `{"deletion_id", "token"}`.

## Named statements

A first-party plugin never runs SQL text. Its code keeps the pipeline's database interface
(`db.fetch(...)`, `db.execute(...)`, `async with db.transaction()`), so the same code runs in
the worker and in the runner; in the runner every call looks its text up in the plugin's
`queries/*.sql` and sends the plugin API only the statement's **name** and its arguments. The
API runs the text it registered from the release, in a transaction that is
`SET LOCAL ROLE maktaba_fp_<plugin>` (a role granted only the manifest's tables) with
`maktaba.origin` set to the plugin, and checks the statement's scope against the job's token:

```sql
-- name: promo_links.run.2
-- mode: write
-- scope: library $1
-- tables: promo_links*
DELETE FROM promo_links WHERE library_id = $1
```

`tools/plugins/statements_build.py sync <plugin>` writes `queries/` from the code (it reads
every statement the code passes to the database, and the parse tree of each for its tables,
mode and scope); `check` in CI fails when they drift, when a statement touches a table the
manifest does not list, writes a queue table or `videos.state`, or is built at run time. A
statement the runner meets that the plugin did not register never leaves the process: that
one job runs in the worker instead, and the parity proof fails.

### The scope a write must meet

A write is checked against the job, never bound to it by the plugin's own code: its header
lists a check for **every** id that binds the rows it touches, and the API runs each one before
the statement (any one outside the job's scope is `403 plugin_scope`):

```sql
-- name: promo_links.run.3
-- mode: write
-- scope: subject $1, library $2, series $3, season $4
-- tables: promo_links*
INSERT INTO promo_links (video_id, library_id, series_id, season_id, ...) VALUES ($1,$2,$3,$4, ...)
```

`sync` writes these checks itself, from the statement's parse tree and
`tools/plugins/scope_tables.toml`, which says which column of which table holds which kind of
id: `subject` (a video), `library`, or a row the API looks up (`season`, `series`,
`transcript`, `segment`, `audio_track`, `file_action`, `dup_group`, `clip_group`,
`topic_collection`, `audio_cache`, `youtube_source`, `youtube_channel`, `youtube_playlist`,
`youtube_video`, `collection`, `job`, `job_subject`). `check` fails a write that does not meet
these rules:

- an `UPDATE` or `DELETE` ties its rows to an owner column by a top-level `AND` term of its
  `WHERE`: `col = $N`, `col = ANY($N)`, or `col IN (SELECT r.c FROM r WHERE …)` whose inner rows
  are bound the same way (an `OR` binds nothing); an owner column its `SET` fills from a `$N`
  is checked too;
- an `INSERT` checks every owner column it fills from a `$N`, and fills at least one;
- `ON CONFLICT … DO UPDATE` has an owner column in its conflict target (or a
  `DO UPDATE … WHERE t.col = EXCLUDED.col`), so the update cannot reach another scope's row;
- a table no library owns is listed under `[home]` in `scope_tables.toml` with its reason; one
  marked `catalog_only` (the TV lineup) is written only by a plugin whose stages all take the
  catalog as their subject;
- a table only your plugin has gets its owner columns in your `statements.toml`
  (`[tables.<table>]`), and a write the parse tree cannot bind gets its checks by hand,
  with the reason they are right, reviewed with the plugin:

```toml
[scope."pgstore.write_vectors"]
checks = "subject $1, library $2, segment $5"
reason = "each row's segment_id comes from unnest($5), the conflict target"
```

The API passes an id when no row has it (an insert's new id), when the row belongs to no
library, or when it is the job's library's (and, for a video job, the job's own video's); a
job whose subject is the catalog spans every library. A YouTube row is in the scope of every
library that follows its channel or downloads it. An array argument is checked element by
element, and every id is compared as a uuid, never as text.

### The scope a read by id must meet

A read is checked the same way. Wherever a statement compares a column to a `$N` (in a
`WHERE`, a join's `ON`, a subquery, or the source rows of a write), that `$N` chooses whose row
it reads, so `sync` lists a check for it when the column holds a kind of id, and the API runs
it before the statement:

```sql
-- name: propagate.last_success
-- mode: read
-- scope: job_subject $2
-- tables: processing_jobs
SELECT id, output_hash FROM processing_jobs WHERE subject_kind = $1 AND subject_id = $2 AND ...
```

Every comparison counts, not only the top-level `AND` terms of a write: `col = $N`,
`col IS NOT DISTINCT FROM $N`, `col = ANY($N)`, `col IN ($N, $M)` and
`col IN (SELECT … FROM json_each($N))` (or `unnest($N)`). A read of another library's row, or,
from a video job, of another video's, is `403 plugin_scope`. A job's own row is `job $N` (its
library, and its video when its subject is one), and a job's `subject_id` is `job_subject $N`
(a video, a library, a series or a season, whichever has the id). `check` fails a read that
compares a `$N` to:

- a column of a table `scope_tables.toml` does not list (under `[tables]` or `[home]`);
- an id-named column (`id`, `…_id`) of a listed table that is no owner column, unless
  `[not_ids]` lists it with the reason a read by it needs no check (a public YouTube video id,
  for example, names no one library's row);
- an id-named column the build cannot place in one table: qualify it (`t.video_id`).

A header with fewer checks than its comparisons need is stale, and `check` fails it until
`sync` rewrites it. A read the parse tree cannot type gets its checks by hand in
`statements.toml`, with its `reason`, as a write does.

### The API's connections for statements

The plugin API runs every plugin's statements on a pool of its own, apart from the API's
(`api/internal/plugins/statements/pool.go`), so plugins can never take the connections logins and
pages need. It holds at most 12 connections at once (kept between calls, running a statement or
holding a transaction). One plugin holds at most two thirds of them (8): the rest are there for the
other plugins, whose next call starts at once however long one plugin's statements run. A call
of a plugin that holds its whole share waits up to 2 minutes for one of its own connections: the
job slows down instead of failing. A call that finds all 12 busy waits up to 10 s, then fails
as retryable (`503 plugin_database`, `DatabaseUnavailable` in the SDK), and the job is tried
again. A freed connection goes to the waiting plugin that holds the fewest. The admin's health
shows what each plugin holds (`plugin_relay.held_by_plugin`).

## Where a stage runs: the switch

`job_stages.impl` says, per stage, `inproc` (the worker) or `plugin` (the runner). Each wave's
release flips its stages at update; an admin can flip one back in seconds:

```sh
maktaba-server stages impl promo_links inproc
```

or with **Runs in** on the stage's page under Queues (`PUT /api/queues/{stage}/impl`, admin
only, audited). A flip stops new claims of the stage, lets its running jobs finish (or pauses
them with their checkpoints: no attempt is spent), sets the stage and resumes. No job is lost
or rerun. A machine whose runner does not serve the stage runs it in the worker, which writes
the same data.

Each such fallback is counted: per machine, stage and reason, the worker adds what it counted
to `stage_fallbacks` every 30 seconds. An admin reads them with `GET /api/queues/fallbacks`
(`?stage=` for one stage) or under **Ran in the worker instead** on the stage's page. The
reasons are `runner_not_serving_here`, `windows_share_library`, `role_unusable`,
`index_store_chroma`, `runner_areas_stale`, `unregistered`, `sandbox_refused`,
`fingerprint_inproc` (the fingerprint runner did not answer) and `sqlite` (on SQLite every
built-in plugin stage runs in the worker). A stage set to `inproc` by hand is not counted.

## The parity proof

Each wave must prove its stages do **exactly** what they did. `tools/plugins/parity.py` runs
the same jobs on two copies of one seeded database, in-process on one and through the plugin on
the other (the real plugin API, its statements and its role), and compares the rows of every
table the plugin writes, the files under its areas, each job's result and the jobs it
enqueued, every subject's fingerprints, and the job times (p50 at most 1.10 times, p95 at most
1.15 times the in-process path). Any difference fails, naming the table, the key and the
column.

## An example: `tv.maktaba.classify`

`plugins/first-party/classify/` is a whole first-party plugin:

- `manifest.toml`: four `[[stage]]` entries, each field the stage had in the graph, and the
  tables its statements read and write (`db.read`, `db.write`), the `rules.*` sections it reads
  (`groups`, `detect`), runner group `light`.
- `src/maktaba_fp_classify/stages/`: the four stages' code, moved from the pipeline unchanged
  but for its imports.
- `statements.toml`: the shared pipeline modules whose statements the stages also run (the
  leftovers loader, the season helpers, the rules reader).
- `queries/`: 36 named statements, written by `statements_build.py sync classify`.
- `parity.toml` and `tests/test_classify_parity.py`: a seeded channel library (two shows, a playlist
  across both, clips, questions, a promo, talks) drained through the whole graph on two
  databases, the four stages in-process on one and through the plugin on the other.

When the release that moved a stage starts, each worker's graph sync sets the stage to run in
its plugin (a stage set back by hand stays as it was).

## The language model and the encyclopedia: the rest of `tv.maktaba.classify`

Wave 4 (story 54.31) moves the rest of classify: `detect`, `tag`, `check_tags`, `check_clips`,
`books` and `review_pages` join the wave 1 stages in `tv.maktaba.classify`.

- **The model through the plugin API.** `check_tags` and `check_clips` no longer call the model
  server themselves. In the runner they ask `compute.generate` with the same messages, format
  and options. For a first-party stage that names `model_rules = "tagcheck"`, the API forwards
  them unchanged to `rules.tagcheck`'s server and model, so a node that asks a model on another
  machine still does, and recorded answers match. A third-party plugin only ever gets the
  home's own model, and may not send chat messages. A model that is down fails the job as it
  did before.
- **One stage in the `net` group.** `books` looks the book up in the encyclopedia
  (`ar.wikipedia.org`, the manifest's `net`). It sets its own `runner = "net"`. Only the `net`
  runner gets a socket, so classify's other stages in `light` still have none. A stage that runs
  outside its plugin's own group brings only the network there: the `net` runner does not get
  classify's thumbnails or reports folder.
- **The review pages** read the small thumbnails (`files.read: data.thumbnails`) and write each
  library's page in the reports folder (`files.write: data.review`).
- **Parity with the model on.** A fake model server answers both sides over HTTP (the plugin's
  questions reach it through `compute.generate`). The encyclopedia is a recorded answer, and
  the test fails if the plugin looks a book up on a host its manifest does not list. The
  questions, the lookups, the rows, the review pages and the jobs must all be the same.

`enrich` (Find metadata) stays in the worker for now. It reads whatever page a web search
links to, and its search keys are sealed in the home's secrets, which the plugin API does not
serve. A declared host list cannot cover either.

## Files and tools: `tv.maktaba.thumbnails` and `tv.maktaba.subtitles`

A stage that reads media or writes files names its **file areas** and its **tools**:

```toml
[trusted]
runner      = "light"
files.read  = ["library"]
files.write = ["data.thumbnails"]   # tv.maktaba.subtitles: ["library.subtitles"]
exec        = ["ffmpeg"]
```

- **The areas are this machine's folders.** The worker writes them for its runners
  (`areas.json`: the library roots through the machine's share-path mapping, the thumbnail
  cache). A runner builds its sandbox from them, and starts again when they change (a library
  was added); until it has, a stage that reads or writes files runs in the worker.
- **`library.subtitles`** is the library's folders, written only by the names Maktaba gives
  subtitle files (`<video stem>.<lang>.srt|vtt`). On macOS the sandbox matches the name; on
  both systems the runner refuses any other name there, and the job fails `plugin_scope`.
- **`exec`** lets the runner start only those tools (and loads their own libraries); a shell
  or any other program is refused.
- **A file the sandbox refuses** for another reason (a folder the runner was not started
  with) runs the job in the worker instead (`plugin_sandbox_refused` in the log), so the job
  still writes what it always wrote.

The parity proof of a file-writing plugin gives each side the same files to start from, and
compares the files each side leaves (`files` in `parity.toml`, a sha256 per file), along with
the rows, jobs and log lines.

### A library that is read-only for Maktaba

On a NAS, Maktaba's user often may read a library's folders but not write them. Maktaba
checks each library's folders (at setup, when a library is added or its folders change, from
**Check access** on the library's page, and after a write fails on a permission) and keeps
one of three states: `rw` (read and write), `ro` (read only) or `none` (it cannot list the
folder). A library never checked counts as `rw`. A read-only library is supported, not an
error, and the manifest decides what runs there:

- **A stage whose `files.write` names `library` or `trash` is not run** on a library that is
  `ro` or `none`: the conversion, merging duplicates, restoring from the trash, the YouTube
  downloads and the repair. Nothing in its folders is touched.
- **`library.subtitles` still runs.** On a read-only library its subtitle files are written to
  the database (`subtitle_files.content`, by video and language) instead of beside the video,
  and streaming serves them like side-car files: a side-car file beside the video first, then
  the row.
- **Reading stages are unchanged**: scans, thumbnails, transcripts and playback only read.

The admin API refuses an action that would write in such a library with a problem `409`,
`type` `https://maktaba.tv/problems/library-read-only` and `code` `library_read_only`, before it
queues anything:

| Route | |
|---|---|
| `POST /api/libraries/{id}/convert`, `/dedup-scan` | conversion, the duplicate search |
| `POST /api/libraries/{id}/youtube/refresh`, `/youtube/backfill`, `/youtube/retry`, `/youtube/tartube`, `/youtube/sources` | YouTube downloads into this library |
| `DELETE /api/videos/{id}`, `DELETE /api/libraries/{id}?purge=true` | deleting files |
| `POST /api/queues/duplicates/{gid}/apply`, `POST /api/queues/file-actions/{id}/restore` | a merge, a restore |

With `all=true`, `convert`, `dedup-scan` and `youtube/refresh` leave read-only libraries out
instead: their results carry `"outcome": "library_read_only"` and the answer counts them in
`skipped_read_only`. A scan of a library that is `none` answers `409` `library_no_access`.

Each library's JSON carries `access` (`rw`, `ro`, `none`, or `null` when never checked),
`access_checked_at` and `access_partial` (some sampled files, or a later write, failed). An
admin reads the details with `GET /api/libraries/{id}/access` and checks again with
`POST /api/libraries/{id}/check-access`. Both answer, per folder, its state, up to five files
it could not read, whether the folder is mounted read-only in the container, and the fix in
the platform's terms (`fix.key` is `library.fix.dsm`, `library.fix.truenas`,
`library.fix.unraid` or `library.fix.other`, with string `params`), along with the last five
writes that failed, the user and group Maktaba runs as (`runs_as`) and the detected
`platform`.

## Heavy work: the ml and index runners

`tv.maktaba.transcription` (Whisper and the second listen) and `tv.maktaba.semantic-search`
(the embedder) load large models, so they run in runners of their own rather than the
shared ones:

- **`ml`**, one per transcription worker. A machine's `pipeline/stt-<i>` claims the GPU jobs
  and runs them in its own `plugin-runner/ml-<i>`, which holds the model and has the
  worker's slot and settings. With `gpu = "preferred"` its sandbox opens the GPU (Metal on
  macOS, the NVIDIA devices on Linux).
- **Memory.** On Apple Silicon an `ml` runner holds Whisper (about 1.6 GB) and the second
  listen's Cohere model (about 3.8 GB) in MLX, plus the files it is decoding and MLX's cache
  of freed buffers, capped at `MAKTABA_STT_GPU_CACHE_GB` whichever model loads first. After
  `MAKTABA_STT_UNLOAD_IDLE_S` seconds without transcription work (default: the
  background idle time below; 0 keeps them) it lets both models go and logs
  `stt.model_unloaded`; the next job loads them again. The CTranslate2 and torch models do the same.
- **Loading and unloading.** Every plugin that keeps something large loaded follows one rule
  (`maktaba_pipeline/idle.py`). Its component's `starts` and `gives` in `shared/components/catalog.toml`
  say what starts its work and where the result goes, and Maktaba works out from them whether a
  person waits on it: `interactive` when a person starts it or it feeds live TV, else
  `background`, which an admin may also let run only while nobody is watching. `background`: what it loaded is let go after
  `MAKTABA_IDLE_BACKGROUND_S` seconds with nothing to do (default 120). `interactive`: it stays
  ready (`MAKTABA_IDLE_INTERACTIVE_S`, default 0, which keeps it). Load on the first job, never
  at import; put the model under the rule with `idle.keep(name, response, loaded=, unload=)`,
  and wrap each use in `use()`. What is loaded then shows on **Resource use**.
- **`index`**, beside `pipeline/index`, which keeps answering search. The vectors are in
  Postgres (`segment_embeddings`, pgvector), and the runner writes them like any table.
- **No network.** A runner reads the model caches (`files.read = ["models"]`) with the
  Hugging Face libraries offline; a stage whose model is not downloaded yet runs in the
  worker, which fetches it.
- **Upkeep stays in the worker.** A stage's `refresh` (rules read and jobs queued before
  each selection) runs in the worker; `statements.toml` names such functions under `worker`
  so their statements are not registered.

## Changing the owner's media: what the worker does for a plugin

A stage that rewrites, merges or moves media writes some things no plugin role may hold.
The plugin asks the worker for them over the run's connection, and the worker checks each
against the job before it writes it with its own database connection:

| Ask | What the worker checks |
|---|---|
| `enqueue` (from `enqueue_job`) | the stage is the job's own, one it may request, or joined to it by an edge, or where the graph starts a new subject (`probe` for a video); the subject is of the job's library |
| `dedup_commit` (a duplicate group's merge) | the group is the job's subject, and the keeper and the others are its members |
| `unsupersede` (a restored duplicate) | the video is a superseded video of the job's library |
| `tv_commit`, `tv_rollback` (a TV change on the air, or the previous release back) | only `tv_swap` / `tv_rollback` may ask; the worker runs it for the change in the job's own payload, and the plugin sends nothing else |
| `service_request` (a Plex call on a joined machine) | the service is one the stage's plugin lists; the worker forwards it through its channel to the home's service door |
| `advance` (a video's state, from `advance_after_stage`) | only `probe`, `thumbnail` and `extract` may ask, each by its own trigger, and only for the job's own video; the state machine checks the outcome |
| `requeue_failed` (a video's failed stages queued again) | `access_check` for the job's own video, `scan` for a video of the job's library |
| `cancel_backfill` (a library's waiting word-review backfill jobs cancelled) | only `word_check` may ask, for the job's own library, from that library's plan |
| `storage_canonicalize` (the home's path conversion) | only that stage's job may ask; the worker runs the conversion with its own mounts, and the plugin sends nothing else |

The same code runs in-process, where these calls write directly. Writes go only to the
library's folders and their trash (`files.write = ["library", "trash"]`), each move recorded
in the file-action journal first.

Within those folders a runner job is narrower still. Before a job of `convert_mp4` (for a
video), `dedup_apply` or `file_restore` starts, the runner reads its subject's files through
the plugin's statements: the video's file and its MP4, the duplicate group's members, or the
journal rows the restore names. Its audit hook then refuses, as `plugin_scope`, any write,
rename or removal of another library file; the swap's staged copy and the subtitle files
beside the job's own files are allowed, and the trash (`.maktaba/`) is not checked, since a
file enters or leaves it only by a checked move. The job fails, not retried, even when its
code caught the error, and the file stays where it is. In-process jobs keep no such scope.

## The network: `tv.maktaba.youtube` and `tv.maktaba.repair`

Wave 6 moves the stages that reach YouTube: `youtube_sync` lists a channel or playlist,
`youtube_fetch` and `youtube_backfill` download what it found into the library,
`exact_dates` fetches the exact upload day of series members, and `repair_broken` fetches a
broken download again and swaps the good copy in, keeping the broken one beside it.

```toml
[trusted]
runner      = "net"
settings    = ["exactdates"]                # the rules sections the plugin reads
files.read  = ["library"]
files.write = ["library", "data.cache"]     # data.cache: the downloads' work folder
exec        = ["yt-dlp", "ffmpeg", "ffprobe"]
net         = ["www.youtube.com", "youtube.com", "*.googlevideo.com", "www.googleapis.com", "i.ytimg.com"]
```

- **The `net` group** is the only runner with sockets beyond its own and the plugin API's.
  The sandbox opens outbound connections for it as a whole; it does not filter by host
  (YouTube's media hosts change from one download to the next). The `net` list is what the
  plugin is meant to reach: reviewed with the manifest and shown on the Plugins page.
  Every night, `.github/workflows/youtube-hosts-nightly.yml` runs the real yt-dlp with the
  command lines the stages build (a channel listing, one public video with its thumbnail and
  subtitles) through a proxy that notes each host it contacts (`tools/ci/youtube_hosts.py`);
  a host outside the list fails the run. The fix is a reviewed edit of the manifest, never a
  wider sandbox. When YouTube refuses the CI runner (its bot check), that step is a warning
  for the night, and the hosts reached before it are still checked.
- **A download starts a new video's pipeline.** The video row is written in the plugin's own
  transaction, which the worker cannot see yet, so the worker holds the `probe` the download
  asks for and queues it once the job's writes are committed, after the same checks.
- **Rules are scoped too.** A stage reads a rules section only when the manifest lists it in
  `settings` (`exactdates` for `exact_dates`, `repair` for `repair_broken`); any other is
  refused as `plugin_scope`.
- **Parity** runs a channel listing, two downloads and a back-catalogue fill with a recorded
  yt-dlp, the five ways a repair can go, and the exact dates of a series, the same on both
  sides; files, rows, the queue and the job log are compared, then N16.

## Live TV: `tv.maktaba.livetv` and `tv.maktaba.livetv-slots`

Wave 7 moves the channel planner (`plan_channels`), the channel writer (`write_channels`) and
Epic 33's TV change stages (`tv_stage`, `tv_swap`, `tv_rollback`, `tv_gc`). The loops that
keep the channels playing (top-up, the change controller, streaming's TV loops) stay where
they are.

- **Channel sources.** An explicit source takes precedence over a legacy `series_id`,
  then a Shuffle filter, then the channel library (all libraries if unset). A slot can
  supply its own queue. Manual queues keep repeated picks and skip deleted videos and
  videos without a positive duration.
- **Dynamic sources.** The worker evaluates filters and smart collections for TV catalog
  jobs. The `tv_source_ids` operation returns ordered video IDs to the runner, which reads
  those videos under its existing role. A collection based on a viewer's watch history
  yields no videos on a shared channel.
- **Files.** `plan_channels` writes the plan's page to the reports folder
  (`files.write = ["data.review"]`). Both plugins read the channels' art (`data.channels`):
  the art an admin uploaded and the logo and watermark folders the planner's rules name. The
  worker writes these folders into the runners' areas; a changed rule restarts the runner
  with the new folders.
- **The stored TV settings stay the engine's.** A swap puts the release's TV settings on the
  air in the same transaction as its lineup, and only the queue engine writes
  `app_settings`. So the worker runs the swap commit and the rollback for the plugin's job
  (`tv_commit`, `tv_rollback` above), for the change the job's payload names.
- **Extensions add to the plan.** An extension may add data to each channel of the plan
  (a plan exporter; no built-in extension registers one today). A runner loads no extension, so the worker sends the names it has
  registered with every job, and the runner takes the same functions from the extensions it
  finds. A name it cannot load runs the job in the worker.
- **Parity** plans a library into channels with staging off (written to the air) and on (a
  staged TV change), and takes a TV change through stage, swap, rollback and clean-up, with
  the TV clock frozen on both sides.

## Services through the home's door: `tv.maktaba.plex`

Wave 8 moves the Plex stage (`plex_livetv`, Plex Live TV) into the `service` runner, which
has no network at all.

```toml
[trusted]
runner    = "service"
component = "ext.plex"            # the extension keeps its settings and its health check
service   = ["plex"]              # the services its calls may reach, through the door
```

- **Every Plex call goes through the home's service door.** The plugin's Plex client sends
  each request to the plugin API (`trusted/service`); the API hands it to the door, which
  checks it against the allow-list, adds the Plex token and scrubs the token out of the
  answer. On a joined machine the runner asks its worker, which forwards the call through its
  channel to the home's door. A call off the allow-list is refused `plugin_service_path`.
- **The plugin never learns the token or Plex's address.** Its jobs get the extension's
  settings without secret fields, and `service:plex` in place of the address.
- **Live TV is the home's.** The door allows the Live TV calls `plex_livetv` makes (DVRs,
  tuners, the channel map, guide reloads) only for a caller on the home.
- **Parity** runs the Plex stage against a fake Plex behind HTTP on each side: the calls Plex
  receives (method, path, query and the token) are identical, then N16.

## The core stages: `tv.maktaba.core-media`

Wave 9 moves the stages every home always runs, the stages of `core.pipeline`: `scan`,
`probe`, `content_hash`, `thumb_hash`, `link`, `fingerprint`, `style_sample`, `fp_gate`,
`storage_canonicalize` and `access_check`.

```toml
[trusted]
runner      = "light"
component   = "core.pipeline"          # part of the server: never switched off
files.read  = ["library", "data.thumbnails"]
files.write = []
exec        = ["ffprobe", "ffmpeg"]    # chromaprint runs through ffmpeg
settings    = ["queue_health"]
```

- **The component stays part of the server.** `core.pipeline` is not switchable: every write
  to it on `/api/components` is `409 not_switchable`, whichever process runs its stages.
- **Only the engine writes a video's state.** `probe` (and `thumbnail`, `extract`) move a
  video along its states through `advance_after_stage`; in a runner the worker applies the
  transition (`advance` above). The same is true of a failed stage queued again
  (`requeue_failed`) and of the path conversion, which pauses stages and writes the share map
  (`storage_canonicalize`).
- **Each stage sits with its component.** A plugin's stages are its component's, so
  `thumbnail` runs in `tv.maktaba.thumbnails` (`media.thumbnails`) and `extract` in
  `tv.maktaba.transcription`. `extract` runs in the `ml` runner; a machine whose workers have
  no plain `ml` runner runs it in the worker.
- **What stays in the core.** The filesystem watcher and the manual scans only queue `scan`.
  `component_catchup` is the engine's own upkeep. `categorize` is a placeholder in the graph
  with no handler; whether it becomes a stage of this plugin is still to be decided.
- **No SQL built at run time.** The signal upserts that built their column list per call are
  three fixed statements, so each is a named statement of its own.
- **Parity** scans a library of real files, probes it (a talk, a silent video, one ffprobe
  cannot read), links a video from its yt-dlp sidecar, then runs each video's identity,
  fingerprint, style sample and access check; the video's state is written by the engine on
  both sides. Rows, the queue and the job log are compared, then N16.

## Word review: `tv.maktaba.review`

Story 62.07 moves `word_check`, the stage of the `review.words` component, into
`tv.maktaba.review`. The stage keeps its name, so its queued jobs carry over when the
release's graph sync switches it to the plugin.

```toml
[trusted]
runner     = "light"
component  = "review.words"
settings   = ["word_review"]
files.read = ["models"]         # the language packs (lang.*) are in this area
owns       = ["correction_rules", "eval_items", "eval_runs", "eval_sets",
              "vocab_pairs", "vocabulary", "word_flags"]
```

- **Its data stays where it is.** The plugin owns the review tables, but none moves or is
  rewritten: word flags, rules, vocabulary and evaluation sets keep their rows. Settings lists
  them as four categories (suspect words, correction rules, vocabulary, evaluation sets) and
  the action records.
- **The backfill plan.** A library job of `word_check` queues the library's unchecked
  transcripts, or, with the backfill off, cancels the backfill jobs still waiting. In a runner
  the cancel is the worker's (`cancel_backfill` above).
- **Tables granted ahead.** `statements.toml` may list under `[ahead]` a table the manifest
  grants before any statement uses it, each with its reason (the next story's statements).
  `statements_build.py check` refuses an entry with no reason, one the manifest does not grant,
  and one a statement now uses.
- **The language packs.** In a plugin database `language_packs.registry.load` reads the packs
  but does not write their report to `language_packs`: that stays the worker's.
- **Parity** checks two libraries' transcripts: new flags, a resolved flag kept, a gone flag
  deleted, a flag the vocabulary now knows accepted, the backfill planned and run, and a
  library with its backfill off cancelling its waiting job.

### Its screens and host operations (story 62.08)

The review pages are the plugin's screens now, at the same URLs and with the same keys:
`queue` (`/review`), `studio` and `studio_video` (`/review/studio`, `/review/studio/:videoId`),
`eval` (`/review/eval/:setId`), `similar` (`/review/similar`), `rules`, `history`,
`vocabulary` and `settings` (`/review/settings`, admins only). Their words are in the plugin's
`i18n/`, in English and Arabic.

- **Host operations.** The review handlers moved to `api/internal/plugins/hostops/review/` as
  32 host operations (`review.flags`, `review.similar_apply`, `review.rule_create` and the
  rest), listed in the manifest's `host_ops` and in `shared/plugins/hostops.json`. Each one
  that writes does it, and its audit row, in one transaction. `review.vocabulary_import`
  reads an upload (up to 8 MiB) and `review.corrections_export` and
  `review.vocabulary_export` answer a one-use download.
- **Who may do what.** A reviewer works in the libraries they may write to. A reviewer's
  rules are `library` rules of those libraries; `global`, `channel` and `speaker` rules are
  for admins (a reviewer's list leaves them out, and a write answers
  `403 plugin_action_library`). Creating an evaluation set and a library's word review
  settings are for admins.
- **Fix checked.** The `similar` screen applies a correction to the matches you checked (at
  most 500) in one transaction, as one batch that U undoes. Saving it as a rule is in the same
  transaction: if the rule fails, nothing is applied.
- **Postgres only.** Find Similar searches with Postgres' trigram index, so `similar.search`
  and `similar.apply` declare `db = "postgres"`. On a SQLite home the `similar` screen is not
  listed, and the screen and its actions answer `409 plugin_action_needs_postgres`. A screen's
  Fix everywhere button shows only once the home can run `fix.start`.
- **The old routes are aliases.** `/api/review/*`, `/api/vocabulary` and
  `/api/libraries/{id}/word-review` stay for the apps, each one the plugin's action
  (`Door.Alias` in `api/internal/plugins/actions/alias.go`): the same checks, audit and
  answer, and `409 plugin_off` while the plugin is off.
- **What stays in the core.** The video page's word fix (`POST
  /api/videos/{id}/transcript/words`), its undo (`POST /api/review/edits/{id}/undo`,
  `POST /api/review/batches/{id}/undo`), a video's edit history, the segment clip and
  `GET /api/language-packs` work with the plugin off. The screens reach them through thin
  host operations (`transcript.undo`, `transcript.undo_batch`, `transcript.history`,
  `transcript.fix_word`, `clip.segment`), so a fix made from a screen is audited too.

### Fix everywhere and fix runs (story 62.09)

Fix everywhere applies one correction to every matching line of a library, or, for an admin,
of several. Each library gets a run: a `review_fix_runs` row (slot 0248) with its words, its
matching (`exact` or `folded`), its state and its counts. The videos it visits are listed in
`review_fix_run_videos`.

- **The actions.** `fix.preview` counts the matches per library among the 2,000 best-scoring
  videos of the keyword index, for at most 3 seconds. When there may be more, the dialog says
  "at least". `fix.start` writes one run per library under one `group_id` and enqueues the
  stage `review_fix` for each library, in the same transaction. Its undo is `fix.undo_run`,
  which takes a `run_id` or a `group_id`. `fix.cancel` cancels a waiting or running run.
  `runs.list` and `runs.get` read the runs. Fuzzy matching is not offered: a fuzzy match needs
  a person to look at it, on the similar screen.
- **Who may do what.** A reviewer fixes the one library of the line, and only a library they
  may write to. An admin may name several, or none for every library. A reviewer sees and
  undoes only the runs of their libraries.
- **The stage.** `review_fix` is a library stage placed on the home. Its job carries no run:
  it drains the library's waiting runs one at a time, oldest first. There is one live job per
  library, so the runs never race. A run started while the job runs sets `rerun_requested`,
  and the engine runs one more job when this one ends. The stage's Python only loops. Each
  page is a host operation that the runner calls through `trusted/hostop`:
  - `review.fix_page` first lists the run's videos, 5,000 a call. The listing keeps the
    videos whose search document matches (the same BM25 score as Find Similar's, as a
    filter, by video id from a cursor), and the videos with no document yet. Both passes
    read the same range of ids in one statement, so a document rewritten meanwhile never
    hides a video. Without the keyword index, every video with an active transcript is
    listed. Then each call fixes the next 50 videos: every match in their active
    transcripts, with `ApplyEdit` under the run's `batch_id`. A line that changed meanwhile
    is skipped and counted. There is no cap on the number of matches.
  - `review.undo_page` undoes 200 of the run's edits a call, newest first. An edit that a
    person changed since is kept and counted.
  - `review.fix_fail` marks a run the stage gave up on.

  Each page is one transaction that moves the run's cursor. A killed job resumes where it
  stopped, and no match is edited twice.
- **`trusted/hostop`.** A first-party runner may call a host operation only when its
  manifest lists it in `host_ops` and the registry marks it `Runner`. Otherwise the call
  answers `403 plugin_capability`. The operation gets the job from the token and checks that
  the run is of the job's library. A joined machine refuses the route.
- **Undo.** Undo run undoes the run's edits as one batch and disables the rule the run made.
  A person's later edit on a fixed line stays. A waiting run is cancelled. A running run is
  undone after its current page.
- **Future transcripts.** With "also fix future transcripts", the start also saves a
  correction rule. An exact run's rule applies automatically. A folded run's rule only
  suggests, because an automatic rule needs exact matching. The dialog says so.
- **The runs screen.** `/review/runs` lists the runs, newest first, with their state, videos,
  fixed and skipped lines, who started them and when. Each run has Show lines (Find Similar
  on its new words), Undo run, Undo all its libraries and Cancel. The selected run's progress
  bar follows its job and reads the run again every 5 seconds while it is active.
- **Data.** Settings lists the runs as the category "Fix runs". Deleting it forgets the runs;
  the lines they fixed stay fixed.
- **Postgres only.** The listing filters by the keyword index, so every Fix everywhere action
  and the runs screen declare `db = "postgres"`. On a SQLite home the screen is not listed,
  the Fix everywhere button does not show, and the actions and `trusted/hostop` answer
  `409 plugin_action_needs_postgres`. The SQLite migration has the two tables only.

### Correction rules while review is off (story 62.10)

The correction rules stay in the transcription plugin's commit, so a new transcript is saved
already fixed, before its subtitles and index are built. They follow the review switch.

- **The gate.** The worker reads the home's own state of `review.words` (`review_on`:
  `_own` over the home's `components` row; no row, or `enabled` with no hold, is on) and
  sends it in the job frame of `transcribe` and `second_listen`. It is the home's state, not
  the machine's: a machine that cannot run `word_check` still applies the rules the home
  wants. `carry_over_edits` always runs.
- **Off.** The commit applies no rule and writes no flag. On Postgres it marks the new
  transcript `metadata.rules_skipped = true` in the same savepoint. A SQLite home marks
  nothing, because it has no fix runs to catch up with.
- **The catch-up.** The runs screen lists, per library, the active transcripts marked
  `rules_skipped` that an enabled automatic rule covers (`rules.catchup_offer`). **Apply rules
  to transcripts made while Review & correct was off** (`rules.catchup`) starts one group of
  fix runs: one per enabled `auto_apply` rule and library in the rule's scope. Each run carries
  its rule (`rule_id`, `rule_scope`, `rule_scope_id`) and `only_rules_skipped`, and lists only
  the marked transcripts in that scope: the library, or the speaker. When every run of the
  group is done, the stage's next calls clear the marks of the transcripts the group listed.
  A group with a cancelled or failed run keeps its marks, so the catch-up is offered again.
  Undoing a catch-up run leaves its rule on: the run did not make it. `suggest` rules are not
  caught up: they only propose flags, and `word_check` still checks those transcripts.
- **Nothing to apply.** A mark that no enabled automatic rule covers would never go. When
  `review.words` opens again (`component_catchup`) and before the offer is answered, those
  marks are cleared: an `UPDATE` in batches of 5,000, each its own transaction, with no
  cursor (a cleared row leaves the partial index of slot 0248). A rule covers a transcript as
  the commit would have applied it: enabled, `auto_apply` with exact matching, in the
  transcript's language, and global, of its library, or of one of its video's speakers. A
  channel rule covers nothing, because the commit resolves no channel. Marks on transcripts
  no longer active, or on deleted videos, are cleared the same way.
- **Apply to existing transcripts.** The rules screen's button (`rules.apply_existing`) starts
  a fix run from the rule's wrong and right text, its mode and its language, in its library.
  A global rule starts one run per library, and a speaker rule one run over that speaker's
  videos; both are an admin's. A channel rule answers `422`.
- **Postgres only.** The three actions declare `db = "postgres"`, like the other fix-run
  actions.

### Off, removed and installed again (story 62.11)

Turning Review & correct off (`POST /api/plugins/tv.maktaba.review/disable`) or removing it
(`DELETE /api/plugins/tv.maktaba.review`, its component's want `absent`) hides it and parks
its work. It never deletes a row or a file, and never runs a migration.

- **Screens and actions.** `GET /api/plugin-screens` lists its screens to an admin with
  `state: "off"` and to no one else, so the Manage entry goes. Its actions and the old
  `/api/review/*`, `/api/vocabulary` and `/api/libraries/{id}/word-review` routes answer
  `409 plugin_off` from the plugin's door. The router lists those routes as the plugin's
  (`PluginRoutes` in `api/internal/router/components_routes.go`). The `component_off`
  exemption covers only the core's routes: an edit's and a batch's undo, the video routes
  and `GET /api/language-packs`. A new `/api/review/` route is in neither list until someone
  puts it in one.
- **Jobs.** `word_check` and `review_fix` jobs stay pending with
  `component_off:review.words`, and a running one is paused with its checkpoint. Rules stop
  applying in the transcript commit (story 62.10).
- **What keeps working.** The video page's word fix, its undo and its history. The language
  packs moved to Manage → Components (`/settings/components/languages`), and
  `/review/languages` leads there. The removal's answer names the data page
  (`/settings/plugins/tv.maktaba.review/data`), which lists every category and stays
  reachable after the removal.
- **Installed again.** `POST /api/plugins/tv.maktaba.review/install` with `{"enable": true}`
  turns the component on. The components leader queues `component_catchup` whenever
  `review.words` opens again, whatever opened it: its switch, a released hold, or
  `runtime.lang` back on. `review_fix` has no graph edge, so an enqueue made while it was off
  made no job (`skipped_component_off`). After its edge walk the catch-up runs the stage's
  `catchup` statement, `review.fix_catchup_libraries`. It reads the statement from the
  release's bundle and runs it as `maktaba_fp_review`, or as the worker when the machine may
  not take that role, as an in-process stage does. It enqueues `review_fix` for each library
  with a run `queued`, `running`, `undo_queued` or `undoing`. A library whose job survived
  coalesces with it. The runs resume at their cursor.
- **The old pages.** The hand-written review pages are gone. `/review`, `/review/studio`,
  `/review/studio/:videoId`, `/review/eval/:setId`, `/review/similar`, `/review/rules`,
  `/review/history` and `/review/vocabulary` stay core paths that open the plugin's screen.
  With the plugin off, an admin is told it is off and given the data page, and anyone else
  gets the 404. `screen-routes.json` keeps them in `replaces_core`, so old bookmarks keep
  working. A library's page links to `/review/settings?library=<id>`.

## The repo layout

```
plugins/
  sdk/python/maktaba_plugin_sdk/   the native mode, the named statements, the parity helpers
  first-party/<name>/              one folder per plugin, as each wave adds it:
    manifest.toml  i18n/  queries/*.sql  statements.toml  parity.toml
    src/maktaba_fp_<name>/         its stages, fingerprints and domain code
    tests/                         unit, contract and parity tests
```

The plugins ride in the release's signed pipeline wheel; the server embeds their bundle
(`shared/plugins/firstparty.json`, `tools/plugins/bundle.py`).

## The release's packages

Each release also builds one package per plugin, `tv.maktaba.<name>-<version>.mkplugin`, with
its `files.json` beside it as `tv.maktaba.<name>-<version>.files.json`:

```
python3 tools/plugins/build.py --version 0.3.152 --out dist [plugin ...]
```

A package holds the manifest with `version` and `maktaba = "=<version>"` stamped from the
release, the strings, the compiled statements (`statements.json`, the same the server embeds)
and the plugin's code as a wheel of its own (`wheels/maktaba_fp_<name>-<version>-py3-none-any.whl`).
It is packed by the home's own writer (`shared/go/componentpack/cmd/mkplugin`) and is
reproducible: the same commit gives the same bytes. A plugin with no stage is refused.

The release lists both files in its signed `checksums.txt`. A first-party package is trusted
only when its `files.json` is listed there and its version is the server's
(`firstparty.CheckPackage`). After signing, the release runs `api/tools/fp-packages` over its
files. That command also checks that each package's manifest, strings and statements are the
ones the server embeds, and that its wheel holds the same code as the release's signed pipeline
wheel, file for file. CI runs it on a dry run of the build. The packages are release
files only: homes still run the code from the pipeline wheel, and nothing installs a package
yet.

## Maktaba's plugins in the store

Each of Maktaba's plugins except core's (`tv.maktaba.core-media`; core is not a plugin) is also
a store package, signed by Maktaba's developer key (`build.py --developer-key`) and countersigned
by the store. A home trusts such a package only when every rule below holds. Anything else is
refused with `plugin_trusted_unsigned`, and nothing of it runs.

- The store countersigned it.
- Its developer key is one the server binary pins (`shared/plugins/maktaba-keys.json`).
- Its manifest, strings and statements are exactly the server's own, at the server's version.
- Its code is exactly the plugin's code in the pipeline installed on the home, by the digests in
  that installation's `RECORD`. A developer's checkout (an editable install) has no such list, so
  it installs no Maktaba plugin from the store.

The package's code is compared, not run: a home always runs the plugin's code from its own signed
pipeline, whether the plugin came with the release or from the store. So both run the same.
Installing one sets its component's `want`, as turning it on and off does.

A Maktaba plugin's database statements change only with a server release, so a store package
can never bring SQL the server did not ship.

In the store, only Maktaba's publisher account, which a store admin sets, may submit a
`tv.maktaba.*` id; the community prefixes `tv.maktaba.community.*` stay open to everyone. The
store reads such a package's manifest in the trusted mode. A native package has no component to
audit or run, so the store checks that it holds exactly its manifest, strings, statements and
wheel.

Each release submits its packages to the store itself (`api/tools/fp-submit`, the
`plugin-store` job of `release.yml`), each with its source archive and notes in English and
Arabic. The requests are signed by the same developer key; no session or password is involved.
A pre-release has no packages and submits none. The job fails when the store refuses a package
or has not finished checking it; run again, it goes on where it was. A person reviews a plugin's first version,
and any later one that:

- adds a capability, a panel or a stage;
- changes its `[trusted]` table;
- draws a warning from a check;
- comes while a malware or data-misuse report on the plugin is open.

Any other version from a release is approved automatically once its checks pass. If you change a
plugin's `[trusted]` table, expect its next version to wait for a reviewer: until then, homes on
that release cannot install it from the store.
