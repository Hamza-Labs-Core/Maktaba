# Installing and managing plugins

> **Status: on `main`.** Everything on this page is built. Plugins run on a home with
> Postgres, on macOS, Linux and Windows. A home checks a file's signatures
> ([Signing and the chain of trust](trust.md)); until the store opens, every file is
> **unreviewed**.

This is what the admin of a home does with your plugin, and what your plugin sees of it.

## Install from a file

1. **Allow unreviewed plugins.** Settings, Plugins, at the bottom of the page. Turning it on
   asks for the admin's password again (`PUT /api/plugins/policy`, `401 reauth_required`
   without it). Turning it off later stops every unreviewed plugin: they wait with
   `unreviewed_disallowed` and are held until the admin starts each one again.
2. **Install from a file.** The admin chooses the `.mkplugin` (at most 50 MB). The home unpacks
   it with its safe reader, validates the manifest and the settings form, and checks the
   component in the sandboxed host (the import audit and the compile) before anything is
   written. A refusal names its code: `manifest_*`, `package_*`, `plugin_forbidden_import`,
   `settings_secret_forbidden` and the others in the [plugin reference](reference.md).
3. **Type the plugin's name.** An unreviewed plugin installs only after the admin types its
   name, in English or Arabic, as your `i18n` files give it.
4. **Grant and turn on.** The plugin installs off. On its page the admin ticks the capabilities
   it may use and the libraries it may see, then turns it on.

The same steps from a script: `POST /api/plugins/install` (multipart: `grants`, `libraries`,
`all_libraries`, `enable`, `confirm_name`, then `file` last), admin-only.

## Grants and libraries

The admin sees each capability in Maktaba's own words, never yours. **Required** ones must
all be granted before the plugin can be turned on (`400 plugin_required_capability`);
optional ones may stay off. **No library is ticked by default**: until one is, every
library-scoped call answers `plugin_scope`. "All libraries, including new ones" covers
libraries added later. A change applies to your next call: a job that started with older
grants gets `plugin_grants_changed`.

Each plugin shows a **rating** from 1 to 6, advice for the admin: it starts at 6 and drops by
one for each medium-risk capability, by one with no store review, and by one more for reading
another plugin's data.

## Turning it on and off

| Action | What happens to your plugin |
|---|---|
| Turn on | Its stages take jobs. The host process starts if it was idle. |
| Turn off | It stops taking jobs within seconds; running jobs finish or are cancelled with their checkpoint within the drain (at most your `timeout_s`, capped at 120 s); queued jobs stay. **It stays off** through updates, reinstalls, server updates and restores until an admin turns it on. |
| Stop / Start | A hold: the same drain, until Start. |
| Stopped itself | The circuit breaker held it (below). Start lifts it. |

The Components page lists every plugin too, under Plugins, and its switches do the same.

## Updates and rollback

An update is the same install with a newer file of the same plugin id. The previous version
is kept for a rollback. An update that adds a required capability needs the admin to grant it
in the same step. Rolling back to a version with a lower `data_version` than the data's is
refused (`plugin_data_newer`) unless the admin chooses to clear the plugin's data; tags,
chapters and subtitles it wrote are kept.

### When Maktaba itself updates

A Maktaba release outside your manifest's `maktaba` range pauses your plugin: after the
update it waits as *incompatible*, its queue kept, and resumes when a version of it whose
range takes that release is installed. The update is never blocked by a plugin. Before the
update, the admin's Updates page lists the plugins it will pause, each with its version and
range, so give your range an upper bound you have tested and publish a new version before
a release you know you support.

## Removing it

Remove drops your plugin's queued jobs (the dialog says how many) and deletes its program
files. It never deletes data and never runs a migration that removes data or schema: what
your plugin stored, its artifact files, its suggestions, what it wrote, its settings and its
grants all stay. Settings → Plugins lists it under **Removed, data kept** until its data is
gone.

Deleting that data is a separate choice, on the plugin's data page
(`/settings/plugins/{id}/data`). The page shows exactly what will be deleted first:

| Category | What it shows | What a delete can name |
|---|---|---|
| Stored data | `plugin_data` by subject kind and key, with examples and bytes | all, one kind, or one key |
| Files | the artifact files under `plugins/artifacts/<id>/` and their bytes; a file a live row uses (a poster, a subtitle) is listed apart | the files no row uses |
| Suggestions | by status, with examples | the open ones, or the decided ones |
| Writes | split into **still revertible** (the value is still yours) and **changed since** (someone changed it) | the undone records, or the changed-since ones; the revertible ones go with **Undo its changes** |
| Health | its health, invocations, compute use and lineage rows | all |
| Action records | the `plugin.action` rows of the audit log | all |
| Settings | each setting with its current value | a reset of your plugin's declared section only |
| Grants | its capabilities and libraries | all, once it is removed |

Each delete is counted exactly, confirmed within 10 minutes, and run in batches that resume
after a restart ([the same flow as a Maktaba plugin's](first-party.md#a-plugins-data-the-inventory-and-its-deletes)).
`DELETE /api/plugins/{id}?purge=true` (and `DELETE /api/components/plugin.<id>?purge=true`)
answers `409 plugin_delete_itemised` with the data page's path, and changes nothing.

## Settings

If your manifest names `ui/settings.schema.json`, the plugin's page draws the form from it,
with your words in the admin's language. The home checks every value on save. See
[Settings](queue-and-api.md#settings) for the schema.

## Health and logs

The plugin's page shows its phase and why, jobs done and failed, its last error, its data use
against its quota, and each stage's queue. The phase is the home's decision even while the
pipeline is down: *Waiting* with the reason when its gate refuses it (a Maktaba version
outside your range, a capability not granted, unreviewed while the home does not allow it,
`isolation_held` on a home whose [isolation level](sandbox.md#isolation-levels-a-home-in-a-container-on-a-nas)
is Container until the admin allows it),
*Stopped* while held, *Running* when it may run. While the pipeline runs, its own state of
your stages (starting, failed) shows when the gate lets the plugin run. Your log lines (`log.write`) are kept in a log
segment of their own and open from **Its logs**. Your plugin's queues are the **Plugins** lane
on the Queues page.

The **circuit breaker** stops a plugin that keeps failing: 5 traps, timeouts or memory caps in
10 minutes, more than half of its last 20 jobs failing, or 50 refused API calls in 10 minutes.
It is held, the admins get one notice, and its jobs stay queued until an admin presses Start.

**Problem reports** leave your log lines out: they are your plugin's own text, and a report
goes to whoever reads it. An admin who wants them in ticks **Include its logs in problem
reports** on your plugin's page. Maktaba's host lines about your plugin (`plugins.host`) are
always included.

**Metrics.** The home's `/metrics` has, for each plugin: `maktaba_plugin_jobs_total{plugin,
outcome}` (`ok`, `failed`), `maktaba_plugin_job_seconds{plugin, quantile}` (0.5 and 0.95 over
its last 20 jobs), `maktaba_plugin_memory_peak_bytes{plugin}` (the highest of those jobs), and
`maktaba_plugin_refusals_total{plugin, code}` and `maktaba_plugin_api_calls_total{plugin,
route}` from the plugin API. The first-party plugins' database statements add
`maktaba_plugin_relay_connections_held`, `maktaba_plugin_relay_connections_held_by_plugin{plugin}`,
`maktaba_plugin_relay_plugin_max` and `maktaba_plugin_relay_waiting`.

`/metrics` is on the API's admin address, `http://127.0.0.1:9100/metrics` (`[server] admin_addr`
in `server.toml`). It listens on the home's own loopback only, so scrape it from that machine. The
web port (`:8088`) serves the app's pages: its `/metrics` answers 404 with the admin address.

## What it wrote

Every change your plugin makes to the library (a field, a tag, chapters, subtitles, artwork) is
recorded with the value before and after. The admin can select changes and revert them; a
change someone made after your plugin wins. The plugin's page counts them in two: **still
revertible** (the value is still yours) and **changed since**, by the same test the revert
uses (`shared/plugins/write_revertible.sql`).

## The store's lists, updates and withdrawn plugins

A home fetches the store's signed files straight from `plugins-cdn.maktaba.tv`, never through
Maktaba Cloud, and only while a plugin is installed or an admin opened Browse, or installed from
the store, in the last 7 days: a tiny `revoked-head.json` every 5 minutes, `revoked.json` when it changed (and every
hour), `catalog-1.json` every 6 hours, and `store-keys.json` with each. Each is verified
([Signing and the chain of trust](trust.md)) and kept in `<data>/state/plugins-lists/` and in
Postgres; a copy older than the newest seen is refused. The Plugins page says when withdrawn
plugins were last checked, and warns when the list has expired: plugins keep running, but
installs and updates from the store wait (`409 store_list_stale`) until a fresh list arrives.
An install fetches the lists it needs when they are missing or old, so the first one on a home
needs no visit to Browse; a catalog it cannot reach is `502 plugin_download_failed`.

When the store withdraws a plugin:

| Action | On this home |
|---|---|
| `disable` | held at once (*Waiting* `revoked`, its jobs kept), admins told why; it cannot be started (`409 plugin_revoked`), only removed. An install, update or rollback to a covered version is refused too. |
| `warn` | it keeps running with a warning on its card and page; the admin may turn it off |
| `delist` | nothing changes for the installed copy; no more updates |

A `disable` is separate from the admin's own keep-off: turning a plugin on never lifts it. If
the store lifts it later, the plugin stays held until an admin starts it, with a notice saying
so.

**Updates.** A store-signed plugin whose newer compatible version is in the catalog shows
Update. **Update automatically at night** (per plugin, off by default) installs, between 02:00
and 05:00, the updates that ask for no new capability; one that asks for more waits for the
admin. A store install is `POST /api/plugins/install` with JSON `{store: {id, version}}`; the
package comes from the CDN by its sha256 and is checked like any file.

**Maktaba's own plugins.** The same request with a `tv.maktaba.*` id installs one of Maktaba's
plugins from the store. It is held to [stricter rules](first-party.md#maktabas-plugins-in-the-store)
(`plugin_trusted_unsigned`, `plugin_trusted_version`), there is nothing to grant, and it installs
off unless `enable` is true. It never offers an update of its own: its version is the server's.
In `GET /api/plugins/catalog` such a plugin has `maktaba: true`, and `bundled: true` when this
Maktaba release carries it: install it then with `POST /api/plugins/{id}/install`, which downloads
nothing.

The routes, admin only (a viewer never makes the home fetch): `GET /api/plugins/catalog`,
`GET /api/plugins/trust`, `PUT /api/plugins/{id}/auto-update {on}`.

An offline home (`serve --offline`, `MAKTABA_OFFLINE=1`) fetches none of the lists and sends no
`seen` report: the kept lists age, an expired one warns and stops no plugin, and installs and
updates from the store answer `409 store_offline` until the home is online again.

## Browsing the store

Settings → Plugins → Browse the store (admins only) reads the catalog this home already keeps:
opening it makes no store call of its own. It shows each plugin's newest version that this
server's version, plugin API and platform can run; the switch "Show plugins that need a newer
Maktaba" adds the rest, marked. Search matches names, summaries and tags in English and Arabic
(letter forms and diacritics folded); filter by category, sort by rating, installs or newest.
A plugin's page shows its description, what it can do in Maktaba's own words, its review
level, the rating (shown from 5 ratings), its versions and Install (or Update). A plugin in a
flow also shows the whole flow drawn (the store's approved flow, carried in the signed
catalog) with the events it publishes and the ones it listens to. Install waits
while the catalog has expired or the store's signing is not trusted.

From the same page an admin rates the plugin (1 to 5 stars and optional text, sent to the
store signed by this home, counted against the home's linked store account once the plugin has
been installed for 24 hours) or reports it for malware, data misuse, not working, being
misleading, offensive content, copyright or another reason. A report of a plugin installed here
can attach its log lines from the last day, when the admin ticks it: only the plugin's own
lines, with passwords, tokens and keys removed by the same rules as problem reports, at most
200 lines and 256 KB, read only by the store's reviewers. The routes: `POST
/api/plugins/{id}/rate {stars, text}` and `POST /api/plugins/{id}/report {reason, details,
attach_logs}`; a home that is not linked gets `409 store_not_linked`, and an offline one `409
store_offline`.

The same catalog is public at plugins.maktaba.tv (and /ar, right to left): a page per plugin
at `/p/<id>` with Open in my Maktaba (`maktaba://plugins/<id>`, which the installed apps open)
and Download file for an offline install from a file. Where no Maktaba app is installed, the
page asks for the home's own address once (remembered in that browser only, never sent to the
store) and opens `<address>/settings/plugins?store=<id>`: Browse on that plugin.
The page of a plugin in a flow draws the whole flow (its plugins' stages, the Maktaba events
they start from and the events between them, this plugin outlined) and lists the events the
plugin publishes and the ones it listens to.

## Linking a home to a store account

A home needs a **plugin store account** only to rate plugins (and, in Phase 3, to buy them).
Free plugins install without one. The store is its own service on `plugins.maktaba.tv`, with
its own accounts, not Maktaba Cloud's.

On Settings, Plugins, **Store account**, the admin chooses **Link this home**. The home makes
an Ed25519 *home store key* (kept sealed in its secrets store), asks the store for a code and
shows it with a QR code for `plugins.maktaba.tv/link` (the code is never in the link). The admin
signs in to their store account on any device, opens `/link`, types the code, sees the home's
name, version and platform, and confirms. The home polls every 5 seconds and is linked within
seconds; the code lasts 10 minutes, and five wrong entries end it. Afterwards the home signs
each store request with its key (time-limited, each nonce once): there is no password or token
to leak. An account links up to 10 homes; **Unlink** works from either side.

The routes, admin only: `GET /api/plugins/store-account`, `POST …/link`, `POST …/poll`,
`DELETE /api/plugins/store-account`.

An offline home (`maktaba-server serve --offline`, `MAKTABA_OFFLINE=1`) never reaches the
store: linking and unlinking answer `409 store_offline` before any request is made.

## The admin's API

All admin-only (no sign-in 401; a viewer or a cloud-linked play sign-in 403):

| Route | What |
|---|---|
| `GET /api/plugins`, `GET /api/plugins/{id}` | the plugins, one plugin's detail |
| `POST /api/plugins/install`, `POST /api/plugins/{id}/update` | install or update from a file |
| `PUT /api/plugins/{id}/grants` | capabilities, libraries, all libraries |
| `PUT /api/plugins/{id}/report-logs` | `{"include": true}`: problem reports carry its log lines |
| `POST /api/plugins/{id}/enable`, `/disable`, `/start`, `/stop` | the switches |
| `POST /api/plugins/{id}/rollback` | to the kept version (`?clear_data=true` with `{"deletion_id", "token"}`: the confirmed count of its stored data) |
| `DELETE /api/plugins/{id}` | remove; answers `data_page` (`?purge=true`: `409 plugin_delete_itemised`) |
| `GET /api/plugins/{id}/writes` (`?state=revertible\|changed\|undone`), `POST …/writes/revert` (`{"ids": […]}` or `{"all": true}`) | what it wrote |
| `GET /api/plugins/{id}/data`, `GET /api/plugins/data-kept` | its data page; the removed plugins that left data |
| `GET`, `PUT /api/plugins/{id}/settings` | its settings |
| `GET`, `PUT /api/plugins/run-when` | when background work runs: `{"part": "<id>", "choice": "any"\|"quiet"\|"all"}`, no `part` for all of it (`422 plugin_run_when_invalid` for what a person waits on) |
| `GET`, `PUT /api/plugins/policy` | allow unreviewed plugins |
| `GET`, `PUT /api/plugins/isolation` | each machine's isolation level; `{"allow": true, "password": "…"}` allows plugins with container-only isolation (`401 reauth_required` without the password) |

### Every plugin in one list

`GET /api/plugins` answers `{plugins, policy, core}`. By default `plugins` is the plugins an
admin installed, as it always was: a client that lists them as installed plugins (a rule
picker, a script) keeps working. `GET /api/plugins?release=true` also lists the plugins
Maktaba publishes that came with this release, in the same list and the same shape; the
Plugins page asks for it. There is no `built_in` field. Beside the fields above, each plugin
has:

| Field | What |
|---|---|
| `publisher` | `{"id": "maktaba", "verified": true}` for a plugin Maktaba publishes, `{"id": ""}` otherwise |
| `source` | `release` (it came with this Maktaba release), `store` or `file`. A Maktaba plugin is `release` or `store` |
| `component` | the component its switch writes: its own for a Maktaba plugin, `plugin.<id>` otherwise |
| `stage_names`, `queues` | its stages, and their names in the queue (`GET /api/queues/failures?stage=` takes several, joined by commas) |
| `switch_locked` | why it cannot be turned on from its switch (`licence_missing`, `held`, `revoked`, …); absent when it can. Turning a plugin off is never locked |
| `activity` | `pending`, `running`, `done_24h`, `failed_24h`, `problems`, `avg_ms`, `p95_ms` |
| `response` | `interactive` when a person waits on it (what it loads stays ready), `background` when it works through the queue (what it loads goes when idle). It follows from the next two; a third-party plugin's come from its permissions |
| `starts`, `gives` | what its work starts from (`person`, `media`, `work`, `schedule`) and where its result goes (`answer`, `air`, `metadata`, `files`, `service`, `system`). `interactive` is `person` in `starts` or `air` in `gives` |
| `resources` | `processes` (each `{process, group, component, machine, rss_mb, scope, cpu_pct, cpu_scope, gpu_pct, gpu_scope, gpu_mb, models, stages, shared_with, shared_core}`), `shared`, and a third-party plugin's `data_rows`, `data_bytes`, `data_mb`, `memory_mb`, `peak_memory_mb` |

A process often runs several plugins (a runner group, the pipeline worker, the plugin host):
`rss_mb` is the whole process's memory, `cpu_pct` the share of one processor core the whole
process used over the supervisor's last five-minute sample (100 is one core; a busy process can
pass it), and `shared_with` names the other plugins. Nothing splits either number per plugin.
`scope` and `cpu_scope` say what each number covers: `process` (this process alone) or
`component` (every process of its component together). They can differ for one sample, just
after another process of the component starts. A process with no number yet has no `cpu_pct`.
Every number counts the processes it started that run when it is measured. `gpu_pct` is the share of the graphics processor
and `gpu_mb` the card's memory, on Macs (`gpu_pct` only) and NVIDIA cards; `models` is what the
process may keep loaded, each `{name, response, loaded}`.

`GET /api/plugins/usage` answers what everything uses: `processes` (every process once, with
the `plugins` that run in it, the database and the language model server included), `plugins`
(each with its `response`, its `work`: `off`, `working`, `waiting`, `idle` or `none` for one with
no queue, its jobs, and `db_pct`, its part of the time the database spent working) and
`database` (`window_s`, `busy_ms`, and `maktaba_pct`, the part no plugin's statements account
for).

`core` lists the parts of Maktaba itself that must always run. They are not plugins: they are
not in `plugins`, and `GET /api/plugins/{id}` answers `404 plugin_not_installed` for them.

`GET /api/plugins/{id}/downstream` answers what turning a plugin off does beside stopping it:
`stages` (other plugins' stages that go idle: for a Maktaba plugin, the third-party stages
that start on an event its stages raise), `also` (components that wait or run with less, the
direct dependants and theirs, each with its `plugin` when it has one), `fed` (the stages of
other plugins, or of Maktaba itself, that its stages hand work to), `processes`, `loops`,
`features`, `queued_jobs_parked` and `drain_s`.

`POST /api/plugins/{id}/enable` answers `409 component_conflicts` with `conflicts` (each
`{component, title_key, plugin}`) when something that is on cannot run beside it. Sending
`{"with_conflicts": true}` turns those off in the same change.

A plugin's `activity.problems` is counted by the rule of `GET /api/queues/failures`: it equals
the number of items that list shows for the plugin's stages.

A plugin Maktaba publishes (`publisher.id: "maktaba"`) is switched with `enable`, `disable`, `start` and `stop`
like any other. `DELETE /api/plugins/{id}` removes it: its component's `want` becomes
`absent`, its queued jobs wait (`queued_jobs_parked`), and what it wrote stays; `?purge=true`
answers `409 plugin_delete_itemised`, as for any plugin. A plugin that components still on need answers
`409 component_required_by`, naming them. `POST /api/plugins/{id}/install` (`{"enable": true}`
to turn it on too) installs it again: from the Maktaba release when the release carries it, with
nothing to download, else from the store. The answer is the plugin's page with `result`:
`enabled` says whether the plugin is on now. A plugin from the store that could not be turned on
stays installed and off, with `enable_error` (such as `component_conflicts`) and
`enable_conflicts`, what is in its way. Its
update, rollback, grants, settings and writes routes answer `409 plugin_with_release`: it is
updated with Maktaba.
