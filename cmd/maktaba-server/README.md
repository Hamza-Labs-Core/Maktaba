# maktaba-server

The unified Maktaba binary: one Go executable that supervises the API,
streaming, and pipeline services, serves the embedded web UI, and
carries every CLI subcommand an installer needs.

## Architecture

`maktaba-server` owns **lifecycle and configuration**, not service logic.
The three services already live in their own modules (`api/`,
`streaming/`, Python `pipeline/`) and are fully driven by environment
variables. This binary:

1. Reads a single human-facing `server.toml`.
2. Translates it into the per-service environment each role already
   understands (`internal/supervisor/env.go`).
3. Launches the role binaries as **managed child processes** and owns
   their graceful shutdown (`internal/supervisor`). Each child is watched
   on its own: a crash or a hang (failed `/healthz` probes) restarts only
   that child, with backoff and a crash-loop guard, and the state is
   served at `GET /processes` on `[supervisor] admin_addr` (default
   `127.0.0.1:9103`). The api shows it at `/api/system/processes`
   (Story 22.9; settings in `deploy/server.toml.example`). On shutdown
   each child is asked to stop, then killed with its process tree once
   `--shutdown-grace` (default 30 s) is over: SIGTERM on Linux and
   macOS; on Windows CTRL_BREAK to the child's own process group (Go
   roles see `os.Interrupt`, the pipeline `SIGBREAK`), and
   `pg_ctl stop -m fast` for Postgres. A `serve` without a console
   (started detached by a program that has none) cannot send
   CTRL_BREAK, so it kills those children at once and says so in its
   log.
4. Serves the embedded SPA in-process and reverse-proxies `/api` to the
   API service, so the whole app is reachable from one origin.

Because the role binaries stay unchanged, their existing test suites and
CI gates are untouched.

```
maktaba-server serve
  ├─ web      (in-process: embedded SPA + /api reverse proxy)
  ├─ api      → exec maktaba-api serve
  ├─ streaming→ exec maktaba-streaming serve
  └─ pipeline → exec python -m maktaba_pipeline
```

## Subcommands

| Command      | Purpose                                                        |
|--------------|----------------------------------------------------------------|
| `serve`      | Start all roles (or one with `--role api\|streaming\|pipeline\|web`); `--offline` makes no outbound call |
| `setup`      | The desktop app's setup steps in the terminal (check, admin, libraries, Plex, finish) plus where the data goes and the database → writes `server.toml`, creates and migrates the database, seeds the admin |
| `update`     | Self-update from GitHub Releases, verified in process (Sigstore bundle, exact release-workflow identity, `release.json`, no downgrade); `--check`, `--version`, `--rollback`. In the Linux app's runtime copy with owner `headless`: installs the release's payload tarball as a new runtime and switches the service to it (an app-owned runtime is updated by the app) |
| `uninstall`  | Guided teardown (`--purge` for non-interactive full removal)   |
| `models`     | Whisper model management (`list`, `download <name>`, `active`); `models llm [model…] [--check]` downloads the language model(s) of the LLM stages into the model server (default `[llm] models`, `qwen2.5:7b`), showing the disk space first; resumable |
| `migrate`    | Database migrations (delegates to `maktaba-api`)               |
| `adduser`    | Seed the first admin user (delegates to `maktaba-api`)         |
| `keys`       | JWT signing-key management (delegates to `maktaba-api`)        |
| `migrate-from-dev` | Move a Mac running `tools/dev/stack.sh` + Docker Postgres into Maktaba.app (`--dry-run`, `--verify`, `--finalize`; [runbook](../../specs/epics/36-mac-app/migrate-from-dev.md)) |
| `adopt` | The Maktaba a PC runs outside the Windows app: list it, `--plan <id>` (what moving it in does), `--verify` (after the move: removes the old task), `--undo` (runs the old install again); the move itself is setup's `adopt` step ([spec](../../specs/epics/38-windows-app/move-an-install.md)) |
| `setup --json --step <name>` | The desktop app's setup screens, one step per run: `status`, `check`, `admin`, `libraries`, `models`, `plex`, `venv`, `llm` (the language model, Epic 36 story 36.11), `finish`, `adopt` (find / plan / move / verify an install this PC runs) ([contract](../../specs/epics/36-mac-app/contract-setup.md)) |
| `service`    | The Linux app's systemd user unit: `install` (`--start`, `--replace`), `uninstall`, `start`, `stop`, `restart`, `linger [--off]`, `status`; `--json` for the app ([contract](../../specs/epics/39-linux-app/contract-runtime.md#5-maktaba-server-service--linux-a-systemd-user-unit)) |
| `runtime`    | The Linux app's runtime copy of the payload: `install` (`--from`, `--owner`, `--activate`; the first one becomes `current`), `activate <dir\|previous>`, `status`, `prune`; a version older than the newest this machine ran needs `--allow-downgrade`; `--json` for the app ([contract](../../specs/epics/39-linux-app/contract-runtime.md#3-maktaba-server-runtime-)) |

**The language model server (`[llm]`).** Maktaba.app bundles Ollama
(`Contents/Resources/server/ollama/`). A `serve` of the whole machine runs it as the
`ollama` role: `ollama serve` on `127.0.0.1:11533` (a free loopback port when another
program holds 11533; a user's own Ollama keeps 11434), its models in
`<state>/models/ollama`, its output in `~/Library/Logs/Maktaba/ollama.log`, restarted like
every role. Every role gets its address as `MAKTABA_OLLAMA_URL`; the pipeline uses it as
the model server of `rules.tagcheck` (check-tags, check-clips, enrich, display titles)
unless the Settings name one. The supervisor downloads a configured model it does not
have in the background, and serves the server's state in `/processes` (`llm`) and at
`GET /llm` (200 when every model is there, 503 otherwise).

```toml
[llm]
enabled = "auto"         # auto (when the payload carries ollama) | on | off
# binary = "/path/to/ollama"   # else $MAKTABA_OLLAMA_BIN, else the payload's
# port = 11533           # set: never moved
# url = "http://192.168.1.30:11434"   # an Ollama elsewhere; the bundled one does not run
models = ["qwen2.5:7b"]  # what the server keeps
pull = "auto"            # auto: the supervisor downloads a missing model | off
```

**Offline (`serve --offline`, `MAKTABA_OFFLINE=1`).** A test stack, a branch's scratch
stack or a home with no internet: the server and every role make no outbound call of
their own. Offline turns off the update check and downloads (`MAKTABA_UPDATE_DISABLE=1`),
pack and model downloads (`[components] packs = "off"`), the bundled Ollama's model pulls
(`[llm] pull = "off"`), usage data (`[telemetry] enabled = "off"`,
`MAKTABA_TELEMETRY_URL=off`), the licence refresh and the relay agent's link to Maktaba
Cloud (`[cloud] enabled = false`), and the pipeline's Hugging Face downloads
(`HF_HUB_OFFLINE=1`). A pack install an admin asks for is refused (`packs_disabled`); the
other calls an admin starts (a Plex sign-in, a web search) run only when an admin acts.
`ports.Outbound` (`shared/go/ports/outbound.go`) lists every outbound
call with its switch, and its test fails on a host in the code that it does not list.

**Usage data (`[telemetry]`, Epic 16 stories 16.5, 16.7).** Anonymous usage data goes
to Maktaba Cloud, for Maktaba's makers, never to a sink on this server. Two separate
consents, both off by default: an admin's switch (Settings → Usage data) for the server's
own daily report (its version, system, install kind, ranges of its size and use, its
features and its errors scrubbed of paths, file names and addresses), and each app's
own user for that app's batches, which the app posts to this server and the server
forwards as they are. Ids are random per install; no IP address, user or title is sent.
Batches wait in `telemetry_outbox` and are retried with backoff; one a week old is
dropped. `off` here overrides both: nothing leaves the server, its own data nor any
app's (`MAKTABA_TELEMETRY_ENABLED=false`). `MAKTABA_TELEMETRY_URL` sends elsewhere than
the license server's Maktaba Cloud (`off`: nowhere).

```toml
[telemetry]
enabled = "on"           # on (default): the consents decide | off: nothing is sent
```

**Components (`[components]`, Epic 51 story 51.04).** The whole machine's supervisor
reads this machine's desired state (the `components` tables) and starts or stops the
processes of switchable components live: the stt workers (`transcription`), the index
worker (`search.semantic`), ollama (`llm`), the relay agent (`cloud.link`), the TV slots
(`livetv.slots`), and its own loops, mDNS (`discovery.mdns`) and the nightly dump
(`backups`; a dump under way ends first). Requirements start first and dependents stop
first; a component turned off has its drain grace plus 10 s before its process is killed
(transcription: 130 s), and is not restarted. A component with no row runs as this file
builds it. It reports `component_status` rows of part `supervisor`, and keeps the last
desired state in `state/components.json` under the state root, from which it sets the
gates at boot before the database answers (a held component never starts during an
update's restart). Where that desired state disagrees with `[tv] slots`, `[llm] enabled`
or `[cloud] enabled`, it decides what is built for the boot (the database wins, said in
the log). A
single `--role` and a SQLite database run no reconciler. `off` is the kill switch: the
processes are the ones this file builds, as before Epic 51, status still says
`reconcile_off`, and every role gets `MAKTABA_COMPONENTS_RECONCILE=off` so its own
runner acts on nothing either. `capabilities_gate = "off"` (story 51.09) gives the api
`MAKTABA_COMPONENTS_CAPABILITIES_GATE=off`: `GET /api/capabilities` answers every feature
on and no route answers `409 component_off`.

```toml
[components]
reconcile = "on"         # on (default) | off: report only, act on nothing
packs = "on"             # on (default) | off: install no pack or model (packs_disabled)
capabilities_gate = "on" # on (default) | off: every feature on, no component_off
```

**Asset components (Epic 51 story 51.16).** The supervisor installs and removes the
asset components (runtime.ml, tool.yt-dlp, the Hugging Face models) under
`<state>/components/<id>/`: a pack is downloaded to `.partial/` (resumed with HTTP
Range), checked against the release's signed component index (size, then sha256),
unpacked into a staging folder by the safe unpacker, prepared (runtime.ml: the venv
rebuilt from the pack's wheels, never PyPI), renamed to `<version>_<digest12>/` and
named by the `current` pointer file. Models go into the Hugging Face cache the
pipeline reads, with `rev_<revision12>/model.json` as their record. A crash is
tidied at the next boot (staging deleted, `current` repointed). Status rows are
part `packs`. `packs = "off"` installs nothing new and reports what is on disk.

**Plugins (Epic 54).** On a whole home on Postgres (not Windows yet), the supervisor
builds the plugin host, `maktaba-plugind` (role `plugins`, the catalog's `plugins.host`),
dormant: the reconciler starts it only while a plugin is enabled, not held and passing its
gates, and reports `plugins.host` running with `idle` otherwise. Exit 78 (its OS sandbox
could not be applied) is not restarted: `plugins.host` reads failed, `sandbox_unavailable`,
with the failed step; a partial sandbox reads degraded, `sandbox_partial`. The API gets the
plugin API's unix socket (`MAKTABA_PLUGIN_API_SOCKET`), the pipeline the host's dispatch
socket (`MAKTABA_PLUGIND_SOCKET`), both in `<data>/run` (or `/tmp/maktaba-<hash>/` when that
path is too long for a unix socket). The API streams a package to `POST /plugins/install` on
the loopback admin (per-boot token): it is unpacked by the safe reader, validated, checked
in the sandboxed host (`maktaba-plugind --preload`) and put in
`<state>/plugins/<id>/<version>_<sha12>/`. The plugins runner then follows `plugin_installs`
(the `current` pointer, one previous version kept), removes a plugin whose want is `absent`
once its jobs drained (its queued jobs dropped, its data kept), reports part `plugins`, and
restarts the main pipeline worker when the installed set changes (it loads plugin stages at
its start). Each plugin's log lines go to `<data>/logs/segments/plugin.<id>/`.

```toml
[plugins]
install = "on"           # on (default) | off: refuse every install (plugins_install_off)
```

**Streaming on a cluster node (Epic 32.1).** On a machine that joined a home
(Epic 31, `node.json` holds its database credential), `maktaba-server serve
--role streaming` runs the streaming service as a cluster node: the home's
database through the node's own role, its node id, the path map from the
cluster; no extra flag. A node serves only the channel routes the home's front
door forwards (signed with the cluster stream key) and never advertises
HDHomeRun. It takes channels once the Live TV page's "Stream on this machine"
and the setting `tv_cluster.nodes_stream` are both on.

## Building

```sh
make server        # production: builds the SPA and embeds it (-tags embed_web)
make server-dev    # dev: skips the embed for a faster compile
```

The embedded UI is gated behind the `embed_web` build tag so dev builds
compile without reading every file under `web/dist`. `make server` copies
`web/dist` into `internal/webui/dist` before building; those copied
assets are git-ignored (only `.gitkeep` is tracked).

## Storage backends

The `[database].url` scheme selects the driver (`internal/dsn`):

- `postgres://…` → lib/pq (owned by the api binary)
- `sqlite://…`   → modernc.org/sqlite (pure-Go, CGO-free)

The migration tree already ships `.sqlite.sql` parity siblings and the same
`migrate up|status|version` command works against either backend. For `sqlite://`
DSNs it applies the twins itself (`api/migrate_sqlite.go`) instead of goose: stock
SQLite has no `ADD COLUMN IF NOT EXISTS`, which twelve legacy twins use, so the
runner turns it into a `PRAGMA table_info`-guarded `ADD COLUMN`, and it adds the
`videos` columns the 0004 rebuild needs before slot 0007 creates them. Old twins
are never edited. Rollbacks (`down`) are Postgres only.
