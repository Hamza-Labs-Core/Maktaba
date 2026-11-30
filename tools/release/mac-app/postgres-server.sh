#!/usr/bin/env bash
# Builds the PostgreSQL 18 server binary (bin/postgres) Maktaba.app carries, from the pinned
# source (pins.env: POSTGRES18_SRC_*) with Maktaba's patches (postgres-patches/18-*.patch), to
# stand in for the theseus-rs build's own bin/postgres. Everything else in postgres-18/ (the
# other programs, lib/, share/) stays the theseus-rs build's.
#
# Why: macOS can fail an open() with EINTR (a vnode table at kern.maxvnodes makes the open
# sleep, and a signal interrupts it), and PostgreSQL 18.7 does not retry it, so a WAL segment
# open PANICs the cluster and a relation open fails a query (postgres-patches/18-0001; the
# live home crashed this way twice on 2026-11-30). Upstream has a patch, not a release.
#
# The binary must be a drop-in for the one it replaces:
#   - the same source tag as the theseus-rs build (its source-input.json names it),
#   - its configure flags (pg_config --configure), minus --with-llvm and --with-python, which
#     only build the JIT and PL/Python modules payload.sh leaves out,
#   - its prefix, so the compiled-in relative paths to lib/ and share/ are the same,
#   - the same pg_config.h but for the lines those two flags, the arguments and the compiler
#     write (an ABI difference with the extensions built against the theseus-rs headers would
#     show there),
#   - linked to exactly the libraries the theseus-rs binary loads, by the same
#     @loader_path/../lib names (their majors are in the names: ICU's symbols carry theirs).
# Any difference stops the build.
#
# Usage: postgres-server.sh SOURCE_TARBALL THESEUS_DIR PATCH_DIR WORK OUT
#   SOURCE_TARBALL  postgresql-<v>.tar.bz2, already checked against its pin
#   THESEUS_DIR     the unpacked theseus-rs archive of the same version
#   PATCH_DIR       the directory of 18-*.patch files, applied in name order
#   WORK            an empty scratch directory
#   OUT             where the built bin/postgres goes
# Needs Homebrew's headers of the libraries the theseus-rs build used (installed if missing).
set -euo pipefail

die() { printf 'postgres-server: error: %s\n' "$*" >&2; exit 1; }
log() { printf '\033[1;36m[postgres-server]\033[0m %s\n' "$*" >&2; }

[ $# -eq 5 ] || die "usage: postgres-server.sh SOURCE_TARBALL THESEUS_DIR PATCH_DIR WORK OUT"
SRC_TARBALL="$1" THESEUS="$2" PATCHES="$3" WORK="$4" OUT="$5"
[ -f "$SRC_TARBALL" ] || die "no source tarball $SRC_TARBALL"
[ -x "$THESEUS/bin/postgres" ] && [ -x "$THESEUS/bin/pg_config" ] || die "$THESEUS is not a theseus-rs PostgreSQL build"
command -v brew >/dev/null 2>&1 || die "Homebrew is required (the libraries' headers)"

# the source: the theseus-rs build's tag, unpacked and patched
version="$("$THESEUS/bin/pg_config" --version | awk '{print $2}')"
tag="$(sed -n 's/.*"tag": *"\([^"]*\)".*/\1/p' "$THESEUS/source-input.json" | sed -n 1p)"
[ "$tag" = "REL_${version//./_}" ] || die "the theseus-rs build is $version from tag '$tag'"
case "${SRC_TARBALL##*/}" in "postgresql-$version.tar.bz2") ;; *) die "${SRC_TARBALL##*/} is not PostgreSQL $version's source" ;; esac
mkdir -p "$WORK"
tar -xjf "$SRC_TARBALL" -C "$WORK"
src="$WORK/postgresql-$version"
[ -f "$src/configure" ] || die "unexpected source archive layout"
major="${version%%.*}"
n=0
for p in "$PATCHES/$major"-*.patch; do
    [ -f "$p" ] || continue
    log "patch ${p##*/}"
    patch -d "$src" -p1 --forward --batch --quiet <"$p" || die "${p##*/} does not apply to PostgreSQL $version"
    n=$((n + 1))
done
[ "$n" -gt 0 ] || die "no $major-*.patch in $PATCHES"

# the configure flags, from the theseus-rs build itself: each '...' quoted argument, the
# Homebrew paths kept (they are where the headers are), LLVM and Python dropped
args=()
while IFS= read -r a; do
    case "$a" in
        --with-llvm|--with-python|LLVM_CONFIG=*|CLANG=*|PYTHON=*) ;;
        *) args+=("$a") ;;
    esac
done < <("$THESEUS/bin/pg_config" --configure | grep -o "'[^']*'" | sed "s/^'//; s/'\$//")
prefix=""
for a in "${args[@]}"; do [ "$a" = --prefix ] && prefix=next && continue; [ "$prefix" = next ] && prefix="$a"; done
[ -n "$prefix" ] && [ "$prefix" != next ] || die "no --prefix in the theseus-rs build's configure flags"

# the Homebrew formulas those paths name (/opt/homebrew/opt/<formula>/...)
formulas=()
while IFS= read -r f; do formulas+=("$f"); done < <(printf '%s\n' "${args[@]}" | grep -o '/opt/homebrew/opt/[^/]*' | sed 's,.*/,,' | sort -u)
missing=()
for f in "${formulas[@]}"; do brew list --versions "$f" >/dev/null 2>&1 || missing+=("$f"); done
if [ "${#missing[@]}" -gt 0 ]; then
    log "brew install ${missing[*]}"
    HOMEBREW_NO_AUTO_UPDATE=1 HOMEBREW_NO_INSTALL_CLEANUP=1 brew install --quiet "${missing[@]}" >&2
fi

# the theseus-rs binary's minimum macOS
minos="$(otool -l "$THESEUS/bin/postgres" | awk '/LC_BUILD_VERSION/{f=1} f&&/minos/{print $2; exit}')"
[ -n "$minos" ] || die "the theseus-rs postgres names no minimum macOS"

log "configure PostgreSQL $version (macOS $minos+)"
(cd "$src" && MACOSX_DEPLOYMENT_TARGET="$minos" ./configure "${args[@]}" >"$WORK/configure.log" 2>&1) ||
    { tail -30 "$WORK/configure.log" >&2; die "configure failed"; }

# pg_config.h: the theseus-rs one but for what the dropped flags write (LLVM, Python), the
# arguments, and what names the compiler (the version string, and the printf format
# attribute newer clangs check as __syslog__: a compile-time check, no ABI)
strip_h() { grep -v -i -e 'CONFIGURE_ARGS' -e 'LLVM' -e 'PYTHON' -e 'PG_VERSION_STR' -e 'PRINTF_ATTRIBUTE' "$1"; }
if ! diff <(strip_h "$THESEUS/include/pg_config.h") <(strip_h "$src/src/include/pg_config.h") >"$WORK/pg_config.diff"; then
    cat "$WORK/pg_config.diff" >&2
    die "pg_config.h differs from the theseus-rs build's (above)"
fi

log "build the server"
# the generated headers and the port and common libraries first: a parallel make of
# src/backend alone races them
jobs="$(sysctl -n hw.ncpu)"
{ export MACOSX_DEPLOYMENT_TARGET="$minos"
  make -C "$src/src/backend" generated-headers &&
    make -C "$src/src/port" -j"$jobs" && make -C "$src/src/common" -j"$jobs" &&
    make -C "$src/src/backend" -j"$jobs"; } >"$WORK/make.log" 2>&1 ||
    { { grep -E -A3 'error:|\*\*\*' "$WORK/make.log" | grep -v '^gcc ' | awk 'NR <= 40' >&2; } || true; die "the server did not build (make.log in $WORK)"; }
bin="$src/src/backend/postgres"
[ -x "$bin" ] || die "the build made no postgres"
# (counted, not grep -q: an early exit would SIGPIPE nm under pipefail)
[ "$(nm -g "$bin" | grep -c ' T _pg_open$')" = 1 ] || die "the built postgres has no pg_open (the patch did not take)"

# the libraries: each Homebrew path renamed to the theseus-rs layout, then the whole list
# compared with the theseus-rs binary's
deps() { otool -L "$1" | tail -n +2 | awk '{print $1}'; }
while IFS= read -r d; do
    case "$d" in
        /opt/homebrew/*|/usr/local/*) install_name_tool -change "$d" "@loader_path/../lib/${d##*/}" "$bin" ;;
    esac
done < <(deps "$bin")
if ! diff <(deps "$THESEUS/bin/postgres" | sort) <(deps "$bin" | sort) >"$WORK/deps.diff"; then
    cat "$WORK/deps.diff" >&2
    die "the built postgres loads other libraries than the theseus-rs one (above)"
fi
for d in $(deps "$bin"); do
    case "$d" in @loader_path/../lib/*) [ -f "$THESEUS/lib/${d##*/}" ] || die "$d is not in the theseus-rs lib/" ;; esac
done
strip -x "$bin" 2>/dev/null || true
# install_name_tool and strip break the linker's ad-hoc signature: an arm64 binary without
# one is killed at exec
codesign --force --sign - "$bin" >/dev/null 2>&1 || die "could not sign the built postgres ad hoc"

mkdir -p "$(dirname "$OUT")"
cp "$bin" "$OUT"
"$OUT" --version >/dev/null || die "the built postgres does not run"
log "built $("$OUT" --version) with $n patch(es)"
