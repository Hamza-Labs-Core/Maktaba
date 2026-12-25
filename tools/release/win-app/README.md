# The Windows app's server payload (Epic 38, story 38.11)

The Windows app (`Maktaba.exe`, the Tauri shell) carries the whole server in `<install>\server`,
so one Windows install runs everything. This directory builds the payload and the installer.

| File | What it does |
|---|---|
| `payload.sh` | builds `build/win-app/server` (layout below), writes the tauri overlay `build/win-app/tauri.win-app.conf.json` |
| `check.sh` | smoke test of the payload and, with `--installer`, a silent install over a client-only app, a reinstall, an update (`/UPDATE`), the same where there is no room (a small VHD) and an uninstall of the installer |
| `test-hooks.sh` | the installer hooks on both kinds of `Maktaba.exe`, with stand-ins (no app build needed, only makensis) |
| `run-watched.ps1` | runs an installer for `check.sh` in a job object and reports every process it starts |
| `build-app.sh` | payload → `tauri build --bundles nsis` → check. `make win-app` runs it |
| `pins.env` | the third-party downloads: version, URL, SHA-256 |
| `payload_tool.py` | reads PE import tables: the DLLs Postgres needs, and the check that nothing loads from outside the payload (`test_payload_tool.py`) |
| [`apps/desktop/src-tauri/windows/installer-hooks.nsh`](../../../apps/desktop/src-tauri/windows/installer-hooks.nsh), `knows-server-flags.ps1` | the NSIS installer's hooks, and how the installer tells from the shell's source that the `Maktaba.exe` it packs takes their flags (below) |

```bash
make win-app            # the NSIS installer (unsigned locally), then a test install + uninstall
make win-app-payload    # only the payload, then check.sh
```

Run in Git Bash (Git for Windows) on Windows x64. Needs Go, uv, pnpm (web deps installed), Rust
(MSVC), GNU make (windows-latest: MinGW's `make`; on a PC for example Strawberry Perl's: `gmake
win-app`) and Visual Studio or its Build Tools with the C++ redistributable
(`Microsoft.VisualStudio.Component.VC.Redist.14.Latest`, part of the C++ tools Rust needs).
Output: `<target>/release/bundle/nsis/Maktaba_<version>_x64-setup.exe`, with `<target>` =
`apps/desktop/src-tauri/target` or `$CARGO_TARGET_DIR`.

## Layout

```
%LOCALAPPDATA%\Maktaba\        the NSIS install: current user, no administrator
  Maktaba.exe  uninstall.exe
  server\
    bin\       maktaba-server.exe (web UI embedded) maktaba-api.exe maktaba-streaming.exe
               maktaba-launcher.exe maktaba-cloudlink.exe
    postgres\  bin\{postgres,initdb,pg_ctl,pg_dump,pg_dumpall,pg_restore,psql,pg_isready,
                    pg_upgrade,pg_controldata,pg_resetwal,pg_basebackup}.exe
                   + the DLLs they and the extensions load + the Visual C++ runtime
               lib\  share\
    ffmpeg\    ffmpeg.exe ffprobe.exe
    python\    CPython 3.12 (python.exe), stdlib precompiled
    pipeline\  maktaba_pipeline-<v>-py3-none-any.whl  constraints.txt  constraints-cuda.txt
    migrations\  the database's schema (shared/db/migrations): maktaba-api finds it beside bin\
    licenses\  postgresql*.txt msvc-runtime.txt ffmpeg*.txt python.txt
    payload.json   versions, sources, SHA-256s (the supervisor compares it across updates)
  server.toml  keys\  data\  postgres\  venv\  logs\ …   the state: never the installer's
```

Not in the app: the CUDA / torch wheels and the models. The first run builds the venv from
`pipeline\` with the bundled Python and downloads them (38.7).

Size (2026-10-21, main 0e106fa5): payload 432 MB on disk, 3956 files — ffmpeg 195 MB (two
static programs), Go binaries 89 MB, Postgres 87 MB (ICU's data 28 MB, message translations
22 MB), Python 61 MB, pipeline 1.6 MB. The installer (NSIS, solid LZMA) is 115 MiB; making
it takes makensis about 5 minutes.

## Where each piece comes from

| Piece | Source | Why | Licence |
|---|---|---|---|
| Go binaries | this repo, `make server build-go` (windows/amd64, `-tags embed_web`, release ldflags) + the launcher, copied to `.exe` names | the same envelope as `release.yml` | this repo's |
| PostgreSQL 16.15 | [theseus-rs/postgresql-binaries](https://github.com/theseus-rs/postgresql-binaries) `x86_64-pc-windows-msvc` zip (EDB's Windows build), SHA-256 from the release asset's digest | every contrib extension, OpenSSL and ICU beside the programs, pg_dump/psql/pg_basebackup; the archive pgbin pins for windows/amd64 (Epic 37). Major 16 = compose and CI | PostgreSQL Licence; the DLLs' (OpenSSL Apache-2.0, ICU, zlib, libxml2/libxslt, lz4, zstd, gettext / libiconv / winpthreads LGPL) in `postgresql-third-party.txt` |
| pgvector 0.8.7 | [pgvector/pgvector](https://github.com/pgvector/pgvector) source tag `v0.8.7` (the Mac's and Linux's), built by `payload.sh` with the build machine's Visual C++ (`vcvars64.bat`, `nmake /F Makefile.win PGROOT=<the PostgreSQL above> OPTFLAGS=`: no `/arch`) | semantic search's vectors in Postgres (`halfvec` + HNSW, Epic 43). Without the C++ build tools, or when the build fails, the payload goes without it (`payload.json` `"pgvector": null`, semantic search off, full-text search as before); the CI gate sets `WIN_APP_REQUIRE_PGVECTOR=1` so that is an error there | PostgreSQL Licence |
| PostgreSQL 18.7 (`postgres-18\`) | [theseus-rs/postgresql-binaries](https://github.com/theseus-rs/postgresql-binaries) `18.7.0`, `x86_64-pc-windows-msvc.zip` (theseus-rs's own MSVC build, not EDB's), SHA-256 in `pins.env` | the next major (Epic 49, story 49.1), unused until the updater's upgrade (49.2): the programs and the DLLs they load (the archive's `bin\` also holds a Python for PL/Python, which the closure leaves out) beside the same Visual C++ runtime; pgvector 0.8.7 built against it as above | PostgreSQL Licence |
| pg_textsearch 1.5.1 | [timescale/pg_textsearch](https://github.com/timescale/pg_textsearch) source tag `v1.5.1`; built by `payload.sh` with Visual C++ (`nmake /F Makefile.win PGROOT=<PostgreSQL 18>`, with the object list of its Makefile: 1.5.1's `Makefile.win` lacks six of them) | BM25 ranked keyword search (Epic 49); it works only preloaded, and the bundled server preloads it whenever its install's `lib\` has it (`pgbundle`). The same rule as pgvector: `WIN_APP_REQUIRE_PGVECTOR=1` makes a failed build an error | PostgreSQL Licence (`licenses\pg_textsearch.txt`, with its NOTICE) |
| Visual C++ runtime | the build machine's Visual Studio: `VC\Redist\MSVC\<v>\x64\Microsoft.VC14x.CRT` of whichever installed Visual Studio (vswhere; every redistributable folder it keeps) holds one of `pins.env`'s `MSVC_RUNTIME_VERSION` (Visual Studio 2026's: 14.52.37029.0 or 14.51.36247.0, the two windows-latest images rolling out); each DLL checked to be signed by Microsoft and to carry that FileVersion, else the build stops; the version is in `payload.json` | Postgres's DLLs are built with Visual C++ and a PC without the Redistributable has no `msvcp140.dll` (ICU's). python-build-standalone carries `vcruntime140.dll` only, and the set must come from one release. App-local, as [Microsoft documents](https://learn.microsoft.com/cpp/windows/determining-which-dlls-to-redistribute) | Visual Studio's Distributable Code |
| ffmpeg / ffprobe 8.1.2 | [gyan.dev](https://www.gyan.dev/ffmpeg/builds/) "essentials" build from its GitHub mirror [GyanD/codexffmpeg](https://github.com/GyanD/codexffmpeg), SHA-256 from the release asset's digest | static; has what the TV runs on Windows: `h264_nvenc`, `-hwaccel cuda` (`scale_cuda`), libx264, loudnorm, subtitles. The "full" build only adds codecs Maktaba does not use (its zip is 266 MB, not 110) | **GPLv3** (`--enable-gpl --enable-version3`) — see below |
| CPython 3.12.15 | [astral-sh/python-build-standalone](https://github.com/astral-sh/python-build-standalone) `install_only_stripped`, SHA-256 from the release asset's digest | relocatable, what uv itself installs; the Mac's release | PSF; the bundled libraries' in `python.txt` |
| pipeline wheel + constraints | `deploy/packaging/node/build-release.sh` (the node release's; it makes its Windows zip with Python's zipfile where there is no `zip`, as in Git for Windows) | one build of the pipeline for every install | this repo's |

### The Visual C++ runtime

The runtime is the build machine's, pinned by version (`MSVC_RUNTIME_VERSION` in `pins.env`), so a
release always carries the runtime that was reviewed. When GitHub updates `windows-latest`'s Visual
Studio, the win-app gate and the release's Windows leg stop with
`no Visual Studio here has the Visual C++ runtime <pinned> … (found: <new> …)`. The fix is a reviewed
change to that line: set it to the version found, and check in that change's win-app job that the log
shows all three DLLs (`vcruntime140.dll`, `vcruntime140_1.dll`, `msvcp140.dll`) at it, one line each
(`[payload] Visual C++ runtime: <dll> <version>, signed by Microsoft`). The build checks the version
and the signature of each and stops naming the one that differs. Nothing else changes: the payload
records the version in `payload.json`, and `licenses\msvc-runtime.txt` names it.

Left out of the Postgres archive: StackBuilder and its wxWidgets DLLs, `include\`, the import
libraries, the client tools and test programs, and PL/Perl, PL/Python and PL/Tcl (their
runtimes are not in the payload, so they could never load). `payload.sh` finds the DLLs the
programs and the extensions need by reading their import tables (`payload_tool.py closure`),
and `check.sh` fails on any PE file that imports what neither the payload nor Windows has.
Left out of Python: Tcl/Tk, IDLE, turtledemo.

Bumping a piece: change `pins.env` (version, URL, SHA-256 from the publisher's release),
`make win-app`, and the CI gate re-runs `check.sh`.

**GPL (ffmpeg).** As on the Mac: ffmpeg runs as separate programs, so Maktaba's own code is
not affected, but distributing the binaries carries the GPL's source obligation.
`licenses\ffmpeg.txt` points at ffmpeg's source and the commit the build was made from, and
`ffmpeg-build.txt` lists every library linked in; mirroring `ffmpeg-8.1.2.tar.xz` as a release
asset settles it for good (follow-up). The LGPL DLLs of the Postgres build (libintl, libiconv,
winpthreads) are dynamically linked and replaceable; their sources are upstream's.

## The installer and its hooks

`payload.sh`'s overlay makes the NSIS installer current-user (`%LOCALAPPDATA%\Maktaba`, no
administrator), puts the payload in `server\` and includes `installer-hooks.nsh` (Epic 38's
`contract-agent.md`, "Installer hooks"):

| Hook | Runs | Why |
|---|---|---|
| `NSIS_HOOK_PREINSTALL` | `"$INSTDIR\Maktaba.exe" --server-stop`, when the installed one takes the flags, then removes the whole old payload (`server\`, when its `payload.json` says it is ours); else deletes only `server\pipeline\maktaba_pipeline-*.whl` | the payload's files are in use while the server runs; an update (`/UPDATE`, the app's updater) installs over the old files without uninstalling them, so a file the new payload renamed or dropped (a migration, a library) would stay and be found; the state beside `server\` stays. The wheel's name carries its version, and the server builds the pipeline's venv from exactly one wheel |
| `NSIS_HOOK_POSTINSTALL` | `"$INSTDIR\Maktaba.exe" --server-start`, when the new one takes them | starts the server from the new payload (nothing on a first install: setup registers the task) |
| `NSIS_HOOK_PREUNINSTALL` | `--server-stop`, then `--server-remove`, when the installed one takes them; not during an update (`$UpdateMode` 1) | no sign-in task is left pointing at a removed program |

The uninstaller removes only the files the installer wrote; the state beside them stays
(`check.sh --installer` installs into a folder that holds one and checks it is untouched).

**Which `Maktaba.exe` takes the flags.** Only a shell with story 38.3 does. One from before it
(the client-only app, which installs to the same `%LOCALAPPDATA%\Maktaba` under the same name,
and this branch's own shell until 38.3 is merged) opens its window for any argument and never
exits, so a hook would hold the install until someone closed it. So the hooks ask only a
`Maktaba.exe` known to take them:

- the one this installer packs: decided when makensis compiles the installer, from the
  shell's source in this tree (`knows-server-flags.ps1`: the quoted literals `"--server-start"`,
  `"--server-stop"` and `"--server-remove"` in the code, not a comment, of
  `apps/desktop/src-tauri/src/*.rs`), which the same `tauri build` compiled into that
  `Maktaba.exe`. Not from the program: a release build need not hold the flags' text at all
  (LLVM compiles `arg == "--server-remove"` into a length and integer compares), so reading
  the binary says "no" for a build that takes them;
- the one already installed (before an install, an update, an uninstall): the installer that
  put a flag-taking `Maktaba.exe` there recorded its size and time as `MaktabaServerFlags` in
  the uninstall key, and the hook compares them with the file there now. A client-only
  install has no record; a `Maktaba.exe` replaced since (a client-only installer over a server
  install) no longer matches it; the uninstaller deletes the key, so the record goes with the
  install. A reinstall of the same build, and an update between two flag-taking builds, find
  their record.

A file in the payload (`server\payload.json`) would not do: it tells a server build from the
client-only app, but not a server build whose shell predates 38.3 (this branch's today).

`test-hooks.sh` tests the hooks on both kinds of `Maktaba.exe` with stand-ins and stand-in
sources (a fresh install, a reinstall, an update to a build from before the flags, the
client-only app there with or without a stale record, an uninstall, the uninstall an update
runs); `make win-app` runs it after the build. `check.sh --installer` decides as the installer
does, from this tree's source, and checks that against the program: the installed
`Maktaba.exe --server-start` must exit by itself when the source takes the flags and keep
running (its window) when it does not. It installs over a client-only app (a stand-in
`Maktaba.exe` that takes no flag and never exits, with its registration and a stale record),
reinstalls, updates as the app's updater does (`/S /UPDATE`, over an older release's pipeline
wheel: one wheel must be left, the one `payload.json` names) and uninstalls, and fails on any hook still running after 20 s; where the shell
takes the flags, on a missing record or when the hooks did not run `Maktaba.exe` with exactly
the flags each step calls for (`run-watched.ps1` runs each installer in a job object, which
tells of every process it starts, so even a hook run of a few milliseconds is seen with its
command line); where it takes none, on any run of `Maktaba.exe` by a hook at all.

`check.sh --installer` changes this user's registry while it runs (the uninstall entry, the
`maktaba://` links, `HKCU\Software\<publisher>\Maktaba` for the last install folder) and puts
it back. It refuses to run where Maktaba is installed for the user, its sign-in task exists or
`maktaba://` is registered. Where the user has no Maktaba shortcut it installs with them and
removes them (a new install makes the Start menu's and no desktop one, a reinstall and an update
keep the desktop one); else it installs with `/NS` (no shortcuts). The hooks' app runs with
`LOCALAPPDATA` and WebView2's data in its scratch folder; an empty
`%LOCALAPPDATA%\com.hamzalabs.maktaba` a shell window would make is removed afterwards.

## The installer's pages (story 13.14)

The `-setup.exe` is tauri's NSIS installer from Maktaba's own template,
[`apps/desktop/src-tauri/windows/installer.nsi`](../../../apps/desktop/src-tauri/windows/installer.nsi)
(`bundle.windows.nsis.template`): tauri-bundler 2.10.3's, with its welcome, folder and finish
pages replaced by two of Maktaba's (the mockups `installer-welcome` and `installer-progress` in
`docs/design/desktop/`). What installs, updates and uninstalls, and every command-line flag
(`/S`, `/P`, `/UPDATE`, `/NS`, `/R`, `/ARGS`), is tauri's but for Maktaba's parts, marked
`Maktaba (13.14)`: the pages, the room on the disk and the desktop shortcut's default (below).

- **Welcome:** the brand pane (the wordmark, the version and size, the arch), the title in
  Maktaba Display, a line on what it installs, the folder with Change, the Start menu and desktop
  shortcuts, the licence. Skipped by `/P` and `/S`. It stands where tauri's folder page did, after
  the reinstall page, so on a first install it is the first page. The desktop box starts ticked
  when the PC has the shortcut already or has the WiX `.msi` this installer replaces (an
  upgrade's uninstall removes the shortcut, and this install makes it again). A silent or passive
  install follows the same rule without the box: no desktop shortcut on a new install, an
  existing one kept; an update (`/UPDATE`) makes none, and neither does `/NS`.
- **Installing:** tauri's progress page drawn as Maktaba's: the brand pane, the title, a brass
  progress bar, the steps (the app, the server and its tools, the Start menu and shortcuts) and
  "Open Maktaba when it's done". It closes itself when done; a failure keeps it open and shows
  the details, the status line and "Show details" (the page's leave function, which MUI calls as
  the install ends, with `IfAbort`).
- The reinstall page (only over an earlier install) and the uninstaller's pages are MUI's, their
  header in the chrome colour; no copyright line under any page (`BrandingText " "`; it stays in
  the exe's version info). English and Arabic (`languages`), by Windows' language; Arabic is
  right to left.

### The room on the disk

The hooks stop the server and delete its old payload before the new one is copied, so an install
that runs out of room half way would leave a home with no server. The installer looks first
(`MaktabaRoom`), before anything is stopped, deleted or downloaded:

- **What it asks for:** tauri's `ESTIMATEDSIZE` (every file it copies) and 64 MB on the install
  folder's drive, less what of the install there makes room (`MaktabaOld`): the app, which is written
  over; and the old payload when the hooks will delete it first (the installed app takes the flags,
  and `server\payload.json` is there), else the files in it that are written over in place, so a retry
  of an upgrade that stopped half way is not asked for two payloads. Sizes are on the disk, links
  left out, a `server\` that is a link too; and the new files' size again on `%TEMP%`'s drive, where a solid
  installer unpacks all it holds as it goes (NSIS's `fileform.c`), in one sum when that is the same
  volume. So an update needs about one payload free on one drive, as it did before the look. 64-bit,
  in KB; a folder not there yet is judged by its nearest parent; a drive or a share that does not
  say (an error, a total of 0) refuses nothing.
- **The app's own update** looks before it stops the server (`room.rs`), for what its installer will
  ask, never more: what that unpacks is in its version information (`MaktabaUnpackedKB`). Its attempt
  says the disk is full. One the installer refuses after that leaves
  `%LOCALAPPDATA%\Maktaba\updates\installer-no-room` (the release it would have installed) before it
  starts the home again: the agent and the app both settle the attempt, whichever starts first, and
  both read it there; the app tells the person, once (`attempts.rs` `REFUSED_FILE`).
- **A person at the window:** the welcome page's leave (and the reinstall page's, before it runs
  the old uninstaller) says where, how much it needs and how much is free, in English or Arabic,
  and stays on the page.
- **`/S`, `/P` and `/UPDATE`:** refused in `.onInit`, exit code **112** (Windows'
  `ERROR_DISK_FULL`; `attempts.rs` `INSTALLER_NO_ROOM`). An update (`/UPDATE`) first runs the
  installed `Maktaba.exe --server-start` (the app's updater stopped the server and held it before
  it started the installer) and opens the app again when the updater asked (`/R`), so the home runs
  on the release it has. A passive run says why in a message, in front of the app just opened; the agent's (`/P /UPDATE`, no `/R`)
  does not, as nobody is there to close it. The agent reads the exit code and the home's run fails
  with `disk_full` at once (`agent_orders.rs` `installer_ended`).
- **Section Install** looks once more right before the hooks, in every mode.

`GetInstDirError` is not used: NSIS answers it only on its own directory page.

The art is `apps/desktop/src-tauri/windows/installer/*.bmp` (the brand pane and the two titles,
English and Arabic, at 100, 150 and 200%: the template picks one by the window's DPI), drawn by
`docs/design/desktop/installer-art.mjs`. The template learns that folder from the hooks file
(`installer-ui.nsh`, which `installer-hooks.nsh` includes). `nsis_template.py` renders the
template as tauri does, for `tools/ci/tests/test_installers.py`, and compiles it with any
makensis 3.13 (`--makensis makensis --tauri <tauri-bundler>/src/bundle/windows/nsis --plugins
<folder with nsis_tauri_utils.dll>`; the server build's hooks run `powershell.exe` at compile
time). A tauri CLI update fails that test until the template is taken again from the new
bundler and Maktaba's marked parts are put back.

## Signing

A release's Windows files are Authenticode-signed with Maktaba's Certum Open Source Code Signing
certificate. Its key stays in Certum's SimplySign cloud; there is no .pfx. A local build and a
pull request's build are unsigned (SmartScreen warns on the first run of a downloaded unsigned
installer: "More info", then "Run anyway").

How a release job signs (`.github/actions/certum-sign`, `tools/release/win-sign/`):

1. `connect.ps1` installs Certum's SimplySign Desktop, pinned (version, URL and SHA-256 in the
   script, the installer's Asseco/Certum signature checked), and signs in with the account's
   e-mail (`CERTUM_USERNAME`) and the one-time code of the SimplySign app, computed from its seed
   (`CERTUM_TOTP_SECRET`) by `totp.py` (RFC 6238: HMAC-SHA256, 6 digits, 30 s). It tries the client's
   `/autologin <e-mail> <code>` first, then types into the login window. Each attempt uses a
   fresh code early in its 30 s step. SimplySign then registers the certificate in
   `Cert:\CurrentUser\My`, and its thumbprint goes to `MAKTABA_WIN_SIGN_THUMB`.
2. `sign.ps1` signs with `signtool sign /fd SHA256 /tr http://time.certum.pl /td SHA256 /sha1
   <thumbprint>`, retrying, and checks every file with `signtool verify /pa`.

What is signed:

- **The desktop app** (`desktop-release.yml`, Windows leg): the payload's own programs
  (`server\bin\maktaba-*.exe`) before bundling, then `Maktaba.exe`, the NSIS installer and its
  uninstaller by tauri through `bundle.windows.signCommand` (`tauri_sign.py` adds it to the
  overlay). tauri signs the installer before it writes the updater `.sig`, so the updater
  signature is of the signed file. The publish job checks every `.sig` against the apps' key.
  The portable .zip holds the same signed `Maktaba.exe`.
- **The Player** (`desktop-release.yml`, Windows player leg): the launcher in the app image
  (`build.gradle.kts`, `-Pmaktaba.winSign`), then the `.msi`, before its updater signature.
- **The server's Windows archive** (`release.yml`, `sign-windows-archive`): its programs, put
  back by `rezip.py` with every entry's name, order, time and attributes kept.

The payload's third-party programs (Python, PostgreSQL, ffmpeg) stay as upstream ships them. The
Visual C++ runtime is Microsoft's and is signed. tauri asks for every unsigned `.exe`/`.dll`
among its resources, and `sign.ps1` skips the ones under the payload (`MAKTABA_WIN_SIGN_SKIP_UNDER`).

Without the secrets (a fork) the files are built unsigned, with a warning. With them, a failed
sign-in or signing fails the job: a release never ships unsigned what it meant to sign. Only a
tag's release jobs and `sign-check.yml` use the secrets, never a pull request's.

**Check it before a tag**: `gh workflow run sign-check.yml --ref main` signs a small test program
through the same action and prints the signer (`signtool verify /pa /v`). Run it after changing
the SimplySign pin, renewing the certificate or rotating the seed. A new SimplySign Desktop
version means a new `$SimplySignVersion` and `$SimplySignSha256` in `connect.ps1`, from
`https://files.certum.eu/software/SimplySignDesktop/Windows/`. If the account ever holds more
than one code-signing certificate, the `CERTUM_THUMBPRINT` variable names the one to use.

The updater key (`TAURI_SIGNING_PRIVATE_KEY(_PASSWORD)`, `plugins.updater.pubkey`) is separate
from this.
