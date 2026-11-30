#!/usr/bin/env bash
# Builds the server payload Maktaba.app carries in Contents/Resources/server (Epic 36,
# story 36.7), for macOS arm64:
#
#   bin/       maktaba-server (web UI embedded) maktaba-api maktaba-streaming maktaba-launcher
#              maktaba-plugind (Epic 54: the plugin host, Rust; cargo builds it)
#   postgres/  bin/ lib/ share/          PostgreSQL 16, relocatable, with pgvector
#   postgres-18/                         PostgreSQL 18 with pgvector and pg_textsearch (Epic 49,
#                                        story 49.1), its bin/postgres built from source with
#                                        postgres-patches/ (postgres-server.sh)
#   ffmpeg/    ffmpeg ffprobe            static
#   ollama/    ollama llama-server       the language model server (arm64; the full flavour only)
#   python/    CPython 3.12              python-build-standalone, stdlib precompiled
#   pipeline/  maktaba_pipeline-<v>-py3-none-any.whl constraints.txt constraints-core.txt
#   migrations/                          the database's schema (shared/db/migrations): maktaba-api finds them beside bin/
#   licenses/  the third-party licences and where their sources are
#   payload.json                         what is inside, with versions and checksums
#
# Third-party pieces come from pins.env and are checked against its SHA-256s. The MLX /
# torch wheels and the models (the language model too) are not here: the app downloads
# them on first run (36.3, setup step llm).
#
# With a signing identity every Mach-O file is signed (hardened runtime, secure timestamp;
# python3 with entitlements/python.plist). Without one nothing is signed and the payload
# still runs (Go and the downloaded binaries carry their own ad-hoc signatures).
#
# It also writes <build>/tauri.mac-app.conf.json, the config overlay `tauri build --config`
# takes to bundle the payload and the LaunchAgent.
#
# Two flavours (Epic 51 story 51.17): full (today's) and core, which leaves out ollama (a
# Core home adds the language model later as the runtime.ollama pack). payload.json says
# which.
#
# Usage: payload.sh [--version VERSION] [--build DIR] [--cache DIR] [--sign IDENTITY] [--flavour full|core]
#   --version  release tag (default: git describe)
#   --build    work directory (default: build/mac-app); the payload is <build>/server
#   --cache    downloads (default: <build>/downloads, or $MAC_APP_CACHE)
#   --sign     codesign identity (default: $APPLE_SIGNING_IDENTITY; empty = unsigned,
#              "-" = ad-hoc without the hardened runtime, for local tests)
#   --flavour  full (default) or core (no ollama/)
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/../../.." && pwd)"

die() { printf 'payload: error: %s\n' "$*" >&2; exit 1; }
log() { printf '\033[1;36m[payload]\033[0m %s\n' "$*" >&2; }

VERSION="${VERSION:-}"
BUILD="$REPO_ROOT/build/mac-app"
CACHE="${MAC_APP_CACHE:-}"
IDENTITY="${APPLE_SIGNING_IDENTITY:-}"
FLAVOUR="${MAC_APP_FLAVOUR:-full}"
while [ $# -gt 0 ]; do
    case "$1" in
        --version) [ $# -ge 2 ] || die "--version needs a value"; VERSION="$2"; shift 2 ;;
        --build)   [ $# -ge 2 ] || die "--build needs a value"; BUILD="$2"; shift 2 ;;
        --cache)   [ $# -ge 2 ] || die "--cache needs a value"; CACHE="$2"; shift 2 ;;
        --sign)    [ $# -ge 2 ] || die "--sign needs a value"; IDENTITY="$2"; shift 2 ;;
        --flavour) [ $# -ge 2 ] || die "--flavour needs a value"; FLAVOUR="$2"; shift 2 ;;
        -h|--help) sed -n '2,/^set -e/p' "$0" | sed -e '$d' -e 's/^# \{0,1\}//'; exit 0 ;;
        *)         die "unknown option '$1'" ;;
    esac
done
case "$FLAVOUR" in full|core) ;; *) die "--flavour is full or core, not '$FLAVOUR'" ;; esac
[ "$(uname -s)" = Darwin ] || die "the Mac app payload is built on macOS (codesign, ditto)"
for t in go cargo uv pnpm curl unzip shasum codesign file lipo make xcrun; do
    command -v "$t" >/dev/null 2>&1 || die "$t is required"
done
[ -n "$VERSION" ] || VERSION="$(git -C "$REPO_ROOT" describe --tags --dirty --always 2>/dev/null || echo dev)"

# shellcheck source-path=SCRIPTDIR source=pins.env
. "$SCRIPT_DIR/pins.env"

mkdir -p "$BUILD"
BUILD="$(cd "$BUILD" && pwd)"
CACHE="${CACHE:-$BUILD/downloads}"
mkdir -p "$CACHE"
OUT="$BUILD/server"
WORK="$BUILD/work"
rm -rf "$OUT" "$WORK"
mkdir -p "$OUT"/{bin,postgres,postgres-18,ffmpeg,pipeline,licenses} "$WORK"

# sha256, fetch (download once, always checked against pins.env), check_pins
# shellcheck source-path=SCRIPTDIR source=lib.sh
. "$SCRIPT_DIR/lib.sh"
check_pins >&2 || die "pins.env is incomplete (above)"

# the license-server key (Epic 16): a release's workflow writes it before this
# script; a local build embeds it when MAKTABA_LICENSE_PUBKEY is set
"$REPO_ROOT/tools/release/license-key.sh"

# --- Go binaries (the release envelope: -trimpath, stamped, web UI embedded) -----------------
log "building the Go binaries for darwin/arm64 ($VERSION)"
make -C "$REPO_ROOT" --no-print-directory server build-go \
    GOOS=darwin GOARCH=arm64 VERSION="$VERSION" BIN_SUBDIR=darwin-arm64/ >/dev/null
cp "$REPO_ROOT/cmd/maktaba-server/bin/darwin-arm64/maktaba-server" \
   "$REPO_ROOT/api/bin/darwin-arm64/maktaba-api" \
   "$REPO_ROOT/streaming/bin/darwin-arm64/maktaba-streaming" \
   "$REPO_ROOT/cloud/bin/darwin-arm64/maktaba-cloudlink" "$OUT/bin/"
(cd "$REPO_ROOT/cmd/maktaba-launcher" && \
    GOOS=darwin GOARCH=arm64 CGO_ENABLED=0 \
    go build -trimpath -ldflags "-s -w -X main.Version=$VERSION" -o "$OUT/bin/maktaba-launcher" .)

# --- the plugin host (Epic 54, story 54.03: plugins.host; Wasmtime, its Seatbelt profile built in)
log "building maktaba-plugind for darwin/arm64"
[ "$(uname -m)" = arm64 ] || die "maktaba-plugind is built on an Apple silicon Mac (this is $(uname -m))"
RUSTFLAGS="${RUSTFLAGS:-} --remap-path-prefix=$REPO_ROOT=." \
    cargo build --locked --release --quiet --manifest-path "$REPO_ROOT/plugind/Cargo.toml" -p maktaba-plugind
cp "$REPO_ROOT/plugind/target/release/maktaba-plugind" "$OUT/bin/"

# --- PostgreSQL ----------------------------------------------------------------------------------
log "PostgreSQL $POSTGRES_VERSION"
pg_tgz="$(fetch "$POSTGRES_URL" "$POSTGRES_SHA256" "postgresql-$POSTGRES_VERSION.tar.gz")"
tar -xzf "$pg_tgz" -C "$WORK"
pg="$WORK/postgresql-$POSTGRES_VERSION-aarch64-apple-darwin"
[ -x "$pg/bin/postgres" ] || die "unexpected PostgreSQL archive layout"
mkdir -p "$OUT/postgres/bin"
# what the supervisor runs (36.1) and what a backup, a restore, an upgrade or a person needs
# (a full node's copy of its home's database is a logical subscription: these, and pgoutput
# and libpqwalreceiver from lib/)
for b in postgres initdb pg_ctl pg_dump pg_dumpall pg_restore psql pg_isready pg_upgrade pg_controldata pg_resetwal; do
    cp "$pg/bin/$b" "$OUT/postgres/bin/"
done
# libraries (libpq, OpenSSL, the extensions) and share/ (catalogs, extensions, time zones),
# without static libraries and build files
(cd "$pg" && tar -cf - --exclude='*.a' --exclude=pgxs --exclude=pkgconfig lib share) | (cd "$OUT/postgres" && tar -xf -)
# no logical decoding output plugin but pgoutput (a full node's copy): a machine's replication
# role may make a slot with any plugin the home's server has, and another one (test_decoding)
# decodes every table, past what is published to it (specs/epics/37-node-replica)
find "$OUT/postgres/lib" -type f ! -name 'pgoutput.*' -exec grep -l -a -F _PG_output_plugin_init {} + 2>/dev/null |
    while IFS= read -r f; do rm -f "$f"; done || true
cp "$pg/COPYRIGHT" "$OUT/licenses/postgresql.txt"
cp "$pg/LICENSE" "$OUT/licenses/postgresql-binaries.txt"

# --- pgvector (semantic search in Postgres, specs/epics/43-pgvector-search) ------------------
log "pgvector $PGVECTOR_VERSION"
tar -xzf "$(fetch "$PGVECTOR_URL" "$PGVECTOR_SHA256" "pgvector-$PGVECTOR_VERSION.tar.gz")" -C "$WORK"
pgv="$WORK/pgvector-$PGVECTOR_VERSION"
[ -f "$pgv/Makefile" ] && [ -f "$pgv/vector.control" ] || die "unexpected pgvector archive layout"
# built against the PostgreSQL above (its pg_config, pgxs). PG_SYSROOT: the archive's
# build files name its builder's Xcode SDK. OPTFLAGS empty: no -march=native, so the
# module runs on every Apple silicon Mac. Signed below with every other Mach-O file.
make -C "$pgv" --no-print-directory PG_CONFIG="$pg/bin/pg_config" PG_SYSROOT="$(xcrun --show-sdk-path)" OPTFLAGS="" \
    >"$WORK/pgvector.log" 2>&1 || { tail -20 "$WORK/pgvector.log" >&2; die "pgvector did not build"; }
[ -f "$pgv/vector.dylib" ] || die "pgvector built no vector.dylib"
cp "$pgv/vector.dylib" "$OUT/postgres/lib/"
cp "$pgv/vector.control" "$pgv"/sql/vector--*.sql "$OUT/postgres/share/extension/"
cp "$pgv/LICENSE" "$OUT/licenses/pgvector.txt"

# --- PostgreSQL 18, pgvector and pg_textsearch (Epic 49, story 49.1) ---------------------------
# The next major in postgres-18/, picked as 16 is above, without what the theseus-rs 18 build
# adds and Maktaba never loads: LLVM (JIT, 118 MB), PL/Python and its Python, the bitcode.
# pgvector (the same source) and pg_textsearch are built against it, with_llvm=no (no bitcode
# without LLVM) and no -march=native; signed below with every other Mach-O file.
log "PostgreSQL $POSTGRES18_VERSION"
mkdir -p "$WORK/pg18"
tar -xzf "$(fetch "$POSTGRES18_URL" "$POSTGRES18_SHA256" "postgresql-$POSTGRES18_VERSION.tar.gz")" -C "$WORK/pg18"
pg18="$WORK/pg18/postgresql-$POSTGRES18_VERSION-aarch64-apple-darwin"
[ -x "$pg18/bin/postgres" ] || die "unexpected PostgreSQL $POSTGRES18_VERSION archive layout"
mkdir -p "$OUT/postgres-18/bin"
for b in postgres initdb pg_ctl pg_dump pg_dumpall pg_restore psql pg_isready pg_upgrade pg_controldata pg_resetwal vacuumdb; do
    cp "$pg18/bin/$b" "$OUT/postgres-18/bin/"
done
(cd "$pg18" && tar -cf - --exclude='*.a' --exclude=pgxs --exclude=pkgconfig --exclude=bitcode \
    --exclude='libLLVM*' --exclude='llvmjit*' --exclude='*plpython*' --exclude='Python' --exclude='python3*' \
    --exclude='plperl*' --exclude='*_plperl*' --exclude='pltcl*' --exclude='libecpg*' --exclude='libpgtypes*' --exclude='libsqlite3*' lib share) | (cd "$OUT/postgres-18" && tar -xf -)
find "$OUT/postgres-18/lib" -type f ! -name 'pgoutput.*' -exec grep -l -a -F _PG_output_plugin_init {} + 2>/dev/null |
    while IFS= read -r f; do rm -f "$f"; done || true
cp "$pg18/COPYRIGHT" "$OUT/licenses/postgresql-18.txt"
# bin/postgres from source with Maktaba's patches (postgres-patches/: open() retried on EINTR,
# which macOS returns under vnode pressure and 18.7 PANICs on for a WAL segment), checked to
# be a drop-in for the theseus-rs one it replaces; the other programs stay theseus-rs's
log "PostgreSQL $POSTGRES18_SRC_VERSION server, patched"
"$SCRIPT_DIR/postgres-server.sh" \
    "$(fetch "$POSTGRES18_SRC_URL" "$POSTGRES18_SRC_SHA256" "postgresql-$POSTGRES18_SRC_VERSION.tar.bz2")" \
    "$pg18" "$SCRIPT_DIR/postgres-patches" "$WORK/pg18-src" "$OUT/postgres-18/bin/postgres"
PG18_PATCHES="$(cd "$SCRIPT_DIR/postgres-patches" && for f in 18-*.patch; do printf '"%s", ' "$f"; done)"
PG18_PATCHES="[${PG18_PATCHES%, }]"
log "pgvector $PGVECTOR_VERSION for PostgreSQL $POSTGRES18_VERSION"
mkdir -p "$WORK/pgv18"
tar -xzf "$(fetch "$PGVECTOR_URL" "$PGVECTOR_SHA256" "pgvector-$PGVECTOR_VERSION.tar.gz")" -C "$WORK/pgv18"
pgv18="$WORK/pgv18/pgvector-$PGVECTOR_VERSION"
make -C "$pgv18" --no-print-directory PG_CONFIG="$pg18/bin/pg_config" PG_SYSROOT="$(xcrun --show-sdk-path)" OPTFLAGS="" \
    with_llvm=no >"$WORK/pgvector18.log" 2>&1 || { tail -20 "$WORK/pgvector18.log" >&2; die "pgvector did not build for PostgreSQL 18"; }
[ -f "$pgv18/vector.dylib" ] || die "pgvector built no vector.dylib for PostgreSQL 18"
cp "$pgv18/vector.dylib" "$OUT/postgres-18/lib/"
cp "$pgv18/vector.control" "$pgv18"/sql/vector--*.sql "$OUT/postgres-18/share/extension/"
log "pg_textsearch $PGTEXTSEARCH_VERSION"
tar -xzf "$(fetch "$PGTEXTSEARCH_URL" "$PGTEXTSEARCH_SHA256" "pg_textsearch-$PGTEXTSEARCH_VERSION.tar.gz")" -C "$WORK"
pgts="$WORK/pg_textsearch-$PGTEXTSEARCH_VERSION"
if ! { [ -f "$pgts/Makefile" ] && [ -f "$pgts/pg_textsearch.control" ]; }; then die "unexpected pg_textsearch archive layout"; fi
make -C "$pgts" --no-print-directory -j"$(sysctl -n hw.ncpu)" PG_CONFIG="$pg18/bin/pg_config" \
    PG_SYSROOT="$(xcrun --show-sdk-path)" with_llvm=no \
    >"$WORK/pg_textsearch.log" 2>&1 || { tail -20 "$WORK/pg_textsearch.log" >&2; die "pg_textsearch did not build"; }
[ -f "$pgts/pg_textsearch.dylib" ] || die "pg_textsearch built no pg_textsearch.dylib"
cp "$pgts/pg_textsearch.dylib" "$OUT/postgres-18/lib/"
cp "$pgts/pg_textsearch.control" "$pgts"/sql/pg_textsearch--*.sql "$OUT/postgres-18/share/extension/"
cat "$pgts/LICENSE" "$pgts/NOTICE" >"$OUT/licenses/pg_textsearch.txt"

# --- ffmpeg --------------------------------------------------------------------------------------
log "ffmpeg $FFMPEG_VERSION"
unzip -oq "$(fetch "$FFMPEG_URL" "$FFMPEG_SHA256" "ffmpeg-$FFMPEG_VERSION.zip")" -d "$OUT/ffmpeg"
unzip -oq "$(fetch "$FFPROBE_URL" "$FFPROBE_SHA256" "ffprobe-$FFMPEG_VERSION.zip")" -d "$OUT/ffmpeg"
chmod 0755 "$OUT/ffmpeg/ffmpeg" "$OUT/ffmpeg/ffprobe"
cat >"$OUT/licenses/ffmpeg.txt" <<EOF
ffmpeg and ffprobe $FFMPEG_VERSION, built by Martin Riedl (https://ffmpeg.martin-riedl.de),
configured with --enable-gpl --enable-version3: licensed under the GNU General Public
License version 3 (https://www.gnu.org/licenses/gpl-3.0.html).

Binaries: $FFMPEG_URL
          $FFPROBE_URL
Source:   https://ffmpeg.org/releases/ffmpeg-$FFMPEG_VERSION.tar.xz
Build scripts and the versions of every library linked in:
          https://git.martin-riedl.de/ffmpeg/build-script
          https://ffmpeg.martin-riedl.de/download/macos/arm64/1783011502_8.1.2/versions.txt
EOF

# --- Ollama (the language model server of the LLM stages) ----------------------------------------
# the full flavour only: a Core app installs it later as the runtime.ollama pack
if [ "$FLAVOUR" = full ]; then
log "Ollama $OLLAMA_VERSION"
mkdir -p "$WORK/ollama" "$OUT/ollama" "$OUT/licenses/ollama"
tar -xzf "$(fetch "$OLLAMA_URL" "$OLLAMA_SHA256" "ollama-$OLLAMA_VERSION-darwin.tgz")" -C "$WORK/ollama"
# ollama runs GGUF models (qwen2.5:7b) in llama-server, its llama.cpp runner, with the Metal
# backend built in: both self-contained on arm64. The release is universal: the x86_64
# halves and CPU backends (lib*.so, lib*.dylib) and the MLX engine (mlx_metal_v*/, only for
# MLX-format models, ~400 MB) stay out.
for b in ollama llama-server; do
    [ -f "$WORK/ollama/$b" ] || die "unexpected Ollama archive layout (no $b)"
    case " $(lipo -archs "$WORK/ollama/$b") " in
        *" arm64 "*) ;;
        *) die "Ollama's $b has no arm64 code" ;;
    esac
    if [ "$(lipo -archs "$WORK/ollama/$b")" = arm64 ]; then
        cp "$WORK/ollama/$b" "$OUT/ollama/$b"
    else
        lipo "$WORK/ollama/$b" -thin arm64 -output "$OUT/ollama/$b"
    fi
    chmod 0755 "$OUT/ollama/$b"
done
for f in "$WORK"/ollama/*LICENSE* "$WORK"/ollama/*NOTICE*; do
    case "${f##*/}" in MLX*) continue ;; esac   # the MLX engine is not shipped
    if [ -f "$f" ]; then cp "$f" "$OUT/licenses/ollama/"; fi
done
cat >"$OUT/licenses/ollama.txt" <<EOF
Ollama $OLLAMA_VERSION (ollama, llama-server), by Ollama, licensed under the MIT License
(https://github.com/ollama/ollama/blob/v$OLLAMA_VERSION/LICENSE). The licences of what it
builds in (llama.cpp, ggml, Go, cpp-httplib, fmt, …) are in licenses/ollama/.

Binaries: $OLLAMA_URL (arm64 halves)
Source:   https://github.com/ollama/ollama/tree/v$OLLAMA_VERSION
EOF
else
    log "core flavour: no Ollama"
fi

# --- Python --------------------------------------------------------------------------------------
log "Python $PYTHON_VERSION"
tar -xzf "$(fetch "$PYTHON_URL" "$PYTHON_SHA256" "cpython-$PYTHON_VERSION.tar.gz")" -C "$WORK"
py="$WORK/python"
[ -x "$py/bin/python3" ] || die "unexpected python-build-standalone layout"
# Tk, IDLE and the Tcl runtime are never used by the pipeline (~10 MB).
rm -rf "$py"/lib/tcl* "$py"/lib/tk* "$py"/lib/itcl* "$py"/lib/thread* "$py"/lib/libtcl* "$py"/lib/libtk* \
       "$py"/lib/python3.12/idlelib "$py"/lib/python3.12/tkinter "$py"/lib/python3.12/turtledemo \
       "$py"/lib/python3.12/lib-dynload/_tkinter.* "$py"/bin/idle3*
# Precompile the standard library with hashes that are never re-checked: Python then never
# writes __pycache__ into the signed app (a new file there breaks its seal).
"$py/bin/python3" -I -m compileall -q -j 0 --invalidation-mode unchecked-hash "$py/lib/python3.12" >/dev/null || true
cp "$py/lib/python3.12/LICENSE.txt" "$OUT/licenses/python.txt"
mv "$py" "$OUT/python"

# --- the pipeline: the same wheel and constraints a node release ships ---------------------------
log "pipeline wheel"
# a release tag (v1.2.3, v1.2.3-rc.1) is PEP 440 after the "v"; anything else (a CI run, a
# local `git describe`) is a dev version
if [[ "$VERSION" =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-(rc|alpha|beta|a|b)\.?[0-9]+)?$ ]]; then
    pyver="$VERSION"
else
    pyver="0.0.0.dev0"
fi
"$REPO_ROOT/deploy/packaging/node/build-release.sh" --version "$pyver" --out "$WORK/node" >/dev/null
whl=("$WORK"/node/maktaba_pipeline-*-py3-none-any.whl)
cons=("$WORK"/node/maktaba-pipeline-*-constraints.txt)
cons_core=("$WORK"/node/maktaba-pipeline-*-constraints-core.txt)
[ "${#whl[@]}" -eq 1 ] && [ -f "${whl[0]}" ] || die "expected one pipeline wheel"
[ -f "${cons_core[0]}" ] || die "expected the core constraints (build-release.sh)"
cp "${whl[0]}" "$OUT/pipeline/"
cp "${cons[0]}" "$OUT/pipeline/constraints.txt"
# a venv with no ML extras (story 51.17): the runtime's pins alone
cp "${cons_core[0]}" "$OUT/pipeline/constraints-core.txt"

# --- the database's migrations: setup's finish and the api's auto-migrate run from the user's
# data directory, never a checkout, so the payload carries them (maktaba-api: beside bin/) -------
log "database migrations"
cp -R "$REPO_ROOT/shared/db/migrations" "$OUT/migrations"

# --- payload.json --------------------------------------------------------------------------------
WHEEL_NAME="$(basename "${whl[0]}")"
OLLAMA_LINE=""
if [ "$FLAVOUR" = full ]; then
    OLLAMA_LINE="\"ollama\": {\"version\": \"$OLLAMA_VERSION\", \"source\": \"$OLLAMA_URL\", \"sha256\": \"$OLLAMA_SHA256\"},"
fi
cat >"$OUT/payload.json" <<EOF
{
  "schema": 1,
  "version": "$VERSION",
  "platform": "darwin-arm64",
  "flavour": "$FLAVOUR",
  "postgres": {"version": "$POSTGRES_VERSION", "source": "$POSTGRES_URL", "sha256": "$POSTGRES_SHA256"},
  "pgvector": {"version": "$PGVECTOR_VERSION", "source": "$PGVECTOR_URL", "sha256": "$PGVECTOR_SHA256"},
  "postgres_18": {"version": "$POSTGRES18_VERSION", "source": "$POSTGRES18_URL", "sha256": "$POSTGRES18_SHA256",
                  "dir": "postgres-18",
                  "server": {"source": "$POSTGRES18_SRC_URL", "sha256": "$POSTGRES18_SRC_SHA256", "patches": $PG18_PATCHES}},
  "pg_textsearch": {"version": "$PGTEXTSEARCH_VERSION", "source": "$PGTEXTSEARCH_URL", "sha256": "$PGTEXTSEARCH_SHA256"},
  "ffmpeg": {"version": "$FFMPEG_VERSION", "source": "$FFMPEG_URL", "sha256": "$FFMPEG_SHA256",
             "ffprobe_source": "$FFPROBE_URL", "ffprobe_sha256": "$FFPROBE_SHA256"},
  "python": {"version": "$PYTHON_VERSION", "source": "$PYTHON_URL", "sha256": "$PYTHON_SHA256"},
  $OLLAMA_LINE
  "pipeline": {"wheel": "$WHEEL_NAME", "sha256": "$(sha256 "$OUT/pipeline/$WHEEL_NAME")",
               "constraints_sha256": "$(sha256 "$OUT/pipeline/constraints.txt")",
               "constraints_core_sha256": "$(sha256 "$OUT/pipeline/constraints-core.txt")"}
}
EOF
rm -rf "$WORK"
xattr -cr "$OUT" 2>/dev/null || true

# --- signing -------------------------------------------------------------------------------------
# Each Mach-O file is signed on its own (no --deep, and there are no nested bundles), so
# python3's entitlements stay on python3 only.
if [ -n "$IDENTITY" ]; then
    log "signing every Mach-O file as '$IDENTITY'"
    machos="$BUILD/machos.txt"
    find "$OUT" -type f -print0 | xargs -0 file | awk -F': ' '/Mach-O/ {print $1}' >"$machos"
    # "-" (ad-hoc, local tests): no hardened runtime, whose library validation needs the
    # Team ID only a Developer ID gives (Postgres loading its own libssl would be refused).
    opts=(--force --timestamp --options runtime)
    [ "$IDENTITY" = "-" ] && opts=(--force)
    while IFS= read -r f; do
        ent=()
        case "$f" in
            "$OUT"/python/bin/python3*) ent=(--entitlements "$SCRIPT_DIR/entitlements/python.plist") ;;
            "$OUT"/bin/maktaba-plugind) ent=(--entitlements "$SCRIPT_DIR/entitlements/plugind.plist") ;;
        esac
        codesign "${opts[@]}" ${ent[@]+"${ent[@]}"} --sign "$IDENTITY" "$f"
    done <"$machos"
    log "signed $(wc -l <"$machos" | tr -d ' ') files"
else
    log "no signing identity: unsigned payload (local builds run it as is)"
fi

# --- the tauri config overlay --------------------------------------------------------------------
# The LaunchAgent comes from the app shell (story 36.5); bundled when it exists.
PLIST="$REPO_ROOT/apps/desktop/src-tauri/LaunchAgents/com.hamzalabs.maktaba.server.plist"
files="{}"
if [ -f "$PLIST" ]; then
    files="{\"Library/LaunchAgents/com.hamzalabs.maktaba.server.plist\": \"$PLIST\"}"
else
    log "no LaunchAgent plist yet at ${PLIST#"$REPO_ROOT"/}: bundled without it"
fi
# Signing the app: with an identity, that identity and the hardened runtime. Without one the
# app is still signed ad hoc as a bundle ("-"): macOS registers the server's login item
# (SMAppService) only for a signed bundle, and the linker's signature of the executable alone
# fails it ("Codesigning failure loading plist", -67056), leaving the app on its welcome screen.
signing='"signingIdentity": "-", "hardenedRuntime": false'
if [ -n "$IDENTITY" ] && [ "$IDENTITY" != "-" ]; then
    signing='"hardenedRuntime": true'
elif [ -n "${MAKTABA_MAC_SIGN_IDENTITY:-}" ]; then
    # Without a Developer ID, a stable identity of our own (Maktaba's self-signed
    # code-signing certificate): macOS keys the privacy grants (Full Disk Access, which
    # reading the NAS share needs) to the app's designated requirement. Ad hoc that is
    # the build's hash, a new app on every update, so each update lost the grant and
    # the workers' NAS reads stalled; with a certificate it is "this identifier signed
    # by this certificate", the same for every build. Not notarized (no Apple identity).
    signing="\"signingIdentity\": \"$MAKTABA_MAC_SIGN_IDENTITY\", \"hardenedRuntime\": false"
fi
# web/dist is built above (make server), so tauri does not rebuild it.
cat >"$BUILD/tauri.mac-app.conf.json" <<EOF
{
  "build": {"beforeBuildCommand": ""},
  "bundle": {
    "resources": {"$OUT/": "server/"},
    "macOS": {
      "minimumSystemVersion": "15.0",
      $signing,
      "files": $files
    }
  }
}
EOF
log "payload: $OUT ($(du -sh "$OUT" | awk '{print $1}'))"
