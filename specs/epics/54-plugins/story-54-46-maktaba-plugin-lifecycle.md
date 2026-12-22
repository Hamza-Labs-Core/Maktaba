# Story 54.46 — Install and remove a Maktaba plugin

> Epic 54 · Phase 5 · Depends on: 54.44, 54.45, 54.38, Epic 51 (51.15, 51.16) · Needed by: 54.47, 54.48, 54.50 · Built

## Why

After 54.44 a Maktaba plugin can be turned on and off on its page, but its files are always on disk and its Remove is absent with the reason in words. This story lets an admin install and remove each Maktaba plugin like any store plugin, with one source of truth for its state and no lost jobs.

## Description

### 1. One source of truth

A Maktaba plugin keeps the Epic 51 component whose stages it implements as its desired row (README §15.7 as amended): `want` is `absent` (not on disk), `installed` (on disk, off) or `enabled`. The component gains the asset behaviour of 51.16 for the plugin's package: `not_installed`, `installing`, `removing`. No second row is created and `plugin.<id>` entries stay third-party only, so licence gates, bundles and per-machine overrides keep working unchanged.

### 2. Install

`POST /api/plugins/install` with `{store: {id, version}}` or a file installs a Maktaba package through the path third-party packages use (54.38): the supervisor verifies and unpacks it under `<data>/plugins/packages/`, then the component's required assets install (51.16). Its stage rows are created, or their `impl` set, only once the package is on disk.

### 3. Remove

`DELETE /api/plugins/{id}` sets `want: absent`. Running jobs drain; queued jobs of its stages are parked, not dropped, and say why (`component_off`). The files are removed after the drain. Data the plugin wrote (transcripts, thumbnails, tags) is Maktaba's own data and stays; a separate, explicit action clears it where a stage already has one. Removing a plugin others require is refused with what requires it (`component_required_by`).

### 4. The runner and the worker

A runner group loads only the plugins installed on its machine. A stage whose plugin is not installed is not claimed by any worker. The in-process path for the stage (54.36) is gone for a plugin that is not installed: there is no code to run.

### 5. The page

The Plugins page shows Remove and Install for Maktaba plugins, and `source` becomes `store` or `file`. The with-release refusals of 54.44 §4 go away.

## Tests

- Remove under load: no job lost or run twice; the queue shows the parked jobs with the reason; install again and they run.
- Remove refused while a dependant is on; allowed after it is off.
- Role tests: every route admin only.
- update-rehearsal: a home with some Maktaba plugins removed updates and rolls back with the same set.

## As built

- **One source of truth.** A Maktaba plugin's state is its component's desired row, as §1
  has it: `absent` means not installed (phase `not_installed`), `installed` means off, and
  `enabled` means on. The asset phases `installing` and `removing` do not occur: a store install
  is answered when it is done, and the package's files are not run. No `plugin.<id>` entry,
  `plugin_installs` row or grant is made.
- **Remove** (`DELETE /api/plugins/{id}`) sets the component's want to `absent` through the
  components service. That service refuses it with what needs it (`component_required_by`)
  while a component that is on requires it. The answer counts the queued jobs parked
  (`queued_jobs_parked`). Their stages wait with `component_off` and no worker claims them,
  since `absent` closes the gate as off does. Running jobs drain as for any component turned
  off. `?purge=true` checks whether another enabled component requires the plugin first
  (`component_required_by`, 409) and otherwise refuses the purge (`plugin_data_kept`, 409):
  what a Maktaba plugin wrote is the library's own and stays.
- **Install** (`POST /api/plugins/{id}/install`, `{"enable": bool}`) puts a removed Maktaba
  plugin back from the release: want `installed`, or `enabled`, and its parked jobs run again.
  Its code ships with the server, so nothing is downloaded. Any other id is `404` here and
  installs from a file or the store as before.
- **Install from the store.** `POST /api/plugins/install {store: {id, version}, enable}` with a
  `tv.maktaba.*` id:
  1. the catalog's rules hold as for any plugin: a fresh list of withdrawn plugins, the version
     in the signed catalog and not withdrawn, the package by its sha256 from the CDN. A list that
     is missing or old is fetched then, and a version the catalog lacks is looked for once more,
     so a first install needs no visit to Browse. The install also counts as using the store: it
     wakes the idle `api:plugins_catalog` loop, which then fetches for 7 days;
  2. the supervisor unpacks it (`POST /plugins/install?publisher=maktaba`) and holds it to 54.45
     §3 (`Files.InstallMaktaba`). It keeps it at `<state>/plugins/<id>/<version>_<sha12>/`, one
     version for each plugin. Nothing is preloaded: it has no sandboxed component;
  3. the component's want goes from `absent` to `installed`, or to `enabled` when asked. A
     refusal to turn it on leaves it installed and is answered in `enable_error`;
  4. where it came from is kept in one `app_settings` row (`plugins.package.<id>`: version,
     digest, folder, review level, developer key, times). Grants in the request are not read,
     since the plugin's rights are its manifest's. The row, the audit and the component's
     change commit together (`svc.Request.With`): an install that fails leaves none of them,
     and its files are deleted.

  A refused package changes nothing. Removing the plugin, or taking it back from the release,
  deletes the row and the folder.
- **What the release carries.** `Lifecycle.Bundled` says whether this release carries a plugin.
  Every release carries them all today, so the bundled path is unchanged. 54.50 sets it for Core.
  For a plugin the release does not carry, `POST /api/plugins/{id}/install` installs from the
  store at the server's version, and the page and Browse say it is downloaded. Both ways answer
  the page with `result` (`enabled`, `enable_error`, `enable_conflicts`), and the page says the
  plugin is on only when it is: else that it is installed and off, and what is in its way.
- **Versions.** A tagged release's server is `v0.7.0` and its packages are `0.7.0`. Every
  comparison of the two goes through `components.CleanVersion`.
- **Not in this story.** A package from a file is 54.49. The store's updates and the kill switch
  for an installed Maktaba plugin are 54.47: until then a withdrawn version is refused at its
  install, and one already installed keeps running. After a server update the plugin runs the new
  server's code and its kept package is the old version's until it is installed again. A home
  on SQLite runs no plugin supervisor routes, so it answers `plugins_unavailable`.
- **The runner and the worker (§4).** A removed plugin's stages are never claimed, so its code
  never runs: the runner imports a stage's module only for a job. The code stays in the signed
  pipeline wheel, which is the package's own code at the server's version (54.45 §3). Moving
  it out of the wheel waits for 54.47, which lets a plugin's version differ from the server's.
- **The page (§5).** A Maktaba plugin shows Remove, with words saying its jobs wait and its
  data stays. A removed one shows Install. The "cannot be removed yet" refusal is gone; the
  other with-release refusals (update, roll back, grants, schema settings) stay until 54.47.
  `source` is `release` for a plugin that came with the server and `store` for one installed
  from the store, whose page adds when. Browse marks a Maktaba plugin (`maktaba`, `bundled` in
  the catalog's answer): installed or not by its component, no update of its own, nothing to
  grant, rate or report, and only this server's version listed.
- **Tests.**
  - `api/internal/handlers/plugins/published_pg_test.go`: removal parks the queued job (still
    pending), the page says `absent`, installing again turns it on with the job still there,
    install without enable is off, purge is refused, and a third-party id is refused. Removing
    `transcription` while `subtitles` is on is `component_required_by`, and allowed once
    `subtitles` is off.
  - `TestEveryPluginRouteIsAdminOnly` lists the new route.
  - Installing from the store: `cmd/maktaba-server/internal/plugins/maktaba_test.go` (a package
    built from the embedded bundle and signed with test keys installs, replaces the version
    before and is removed; every refusal leaves nothing; the RECORD's source),
    `api/internal/plugins/storepackage_pg_test.go`, `catalog_pg_test.go` and
    `published_pg_test.go` (the want, the row, no third-party rows, a withdrawn version, removal,
    a plugin the release does not carry), `Browse.test.tsx` and `PluginsSection.test.tsx`.
  - `pipeline/tests/components/test_stage_groups.py`: an `absent` component's stages are off
    with `component_off`, and open again when enabled.
  - `PluginsSection.test.tsx`: Remove and its confirmation, Install of a removed plugin, the
    words in English and Arabic.
  - Update rehearsal scenario 15: a Maktaba plugin removed on the release under test stays
    removed through a failed update's rollback and through the next update.

