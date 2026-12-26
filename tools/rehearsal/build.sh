#!/usr/bin/env bash
# The update rehearsal's kit (docs/update-rehearsal.md): the real binaries of two
# releases, built the way the end-to-end update test builds them (-tags e2etrust: the
# trust root and the GitHub API come from the test's fake Sigstore and fake GitHub; every
# other line of code is the release's own), plus each tree's migrations. The streaming
# binary also takes the release's -tags tvstaging (release.yml's STREAMING_TAGS): TV
# staging compiled in, as on every release (scenario 11 stages a TV change on it).
#
#   prev/   the previous release, built from its tag (version PREV, the tag's own schema)
#   guard/  the last release whose launcher and server put a backup back by themselves
#           (v0.3.162: the next one, v0.3.163, has #1605), as it shipped them, whatever the
#           previous release is: scenarios 17b, 21 and 21b (with --guard-src)
#   cur/    this commit as the next release (version PREV+2; its API takes the rehearsal's
#           test-only migration, slot REV+1, for its own)
#   next/   this commit as the release after it (version PREV+3; the same API: a payload
#           that ships one more migration, REV+2, is a release whose API refuses the
#           database it migrated, the rehearsal's injected health failure)
#   after/  this commit as the release after that (version PREV+4, the same API: a release
#           that passes after a rollback, scenario 13)
#   prev/pipeline/, cur/pipeline/   each release's real pipeline wheel (its version stamped,
#           as the release's packaging stamps it) and its tree's runtime pins: scenarios
#           16.x run them (tools/rehearsal/venvs.sh); next and after run cur's
#   packs/<version>/   this commit's tool.yt-dlp pack of each of cur, next and after for
#           this machine's platform, and its components-<version>.json (story 51.18)
#   plugins/   this commit's maktaba-plugind and its well-behaved test guest (hello.wasm),
#           for scenario 15 (Epic 54, story 54.07 §8): one host serves cur, next and after,
#           built from the same tree; none when cargo or the plugin host is missing
#   versions.env   PREV, GUARD (guard/'s, "" with none), FAILED (PREV+1: the newer release the scenario of the live Mac's
#           state has rolled back from), CUR, NEXT, AFTER, PLATFORM (the packs'), REV (this
#           commit's newest migration)
#
# usage: build.sh --prev-src DIR --prev-version X.Y.Z [--guard-src DIR --guard-version X.Y.Z] --cur-src DIR --out DIR
#   --guard-src  a checkout of --guard-version's tag
#   --prev-src   a checkout of the previous release's tag (git worktree add DIR vX.Y.Z)
#   --cur-src    the tree to rehearse (default: this repository; the proof runs point it at
#                a tree from before a fix)
# Builds with CGO_ENABLED=0 for this machine's OS and architecture.
set -euo pipefail

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
repo="$(cd "$here/../.." && pwd)"
prev_src="" prev_version="" guard_src="" guard_version="" cur_src="$repo" out=""
while [ $# -gt 0 ]; do
    case "$1" in
        --prev-src) prev_src="$2"; shift 2 ;;
        --prev-version) prev_version="${2#v}"; shift 2 ;;
        --guard-src) guard_src="$2"; shift 2 ;;
        --guard-version) guard_version="${2#v}"; shift 2 ;;
        --cur-src) cur_src="$2"; shift 2 ;;
        --out) out="$2"; shift 2 ;;
        *) echo "build.sh: unknown option $1" >&2; exit 2 ;;
    esac
done
[ -n "$prev_src" ] && [ -n "$prev_version" ] && [ -n "$out" ] || {
    echo "usage: build.sh --prev-src DIR --prev-version X.Y.Z [--guard-src DIR --guard-version X.Y.Z] [--cur-src DIR] --out DIR" >&2
    exit 2
}
[ -n "$guard_src" ] || guard_version=""
[[ "$prev_version" =~ ^([0-9]+)\.([0-9]+)\.([0-9]+)$ ]] || {
    echo "build.sh: --prev-version must be X.Y.Z (a stable release), not $prev_version" >&2
    exit 2
}
major="${BASH_REMATCH[1]}" minor="${BASH_REMATCH[2]}" patch="${BASH_REMATCH[3]}"
failed="$major.$minor.$((patch + 1))"
cur="$major.$minor.$((patch + 2))"
next="$major.$minor.$((patch + 3))"
after="$major.$minor.$((patch + 4))"

# the newest migration slot of a tree (the four digits of its newest NNNN_*.sql)
newest_slot() {
    find "$1/shared/db/migrations" -maxdepth 1 -name '[0-9][0-9][0-9][0-9]_*.sql' -exec basename {} \; |
        cut -c1-4 | sort -n | tail -1 | sed 's/^0*//'
}
rev="$(newest_slot "$cur_src")"
[ -n "$rev" ] || { echo "build.sh: no migrations in $cur_src" >&2; exit 1; }

mkdir -p "$out"
out="$(cd "$out" && pwd)"

# build SRC DST VERSION SCHEMA_REV(0: the tree's own)
build() {
    local src="$1" dst="$2" version="$3" schema="$4" name dir ldflag ld tags
    rm -rf "$dst"
    mkdir -p "$dst"
    for spec in \
        "maktaba-api:api:github.com/Hamza-Labs-Core/Maktaba/api/internal/version.Version" \
        "maktaba-streaming:streaming:github.com/Hamza-Labs-Core/Maktaba/streaming/internal/version.Version" \
        "maktaba-server:cmd/maktaba-server:github.com/Hamza-Labs-Core/Maktaba/cmd/maktaba-server/internal/version.Version" \
        "maktaba-launcher:cmd/maktaba-launcher:main.Version"; do
        IFS=: read -r name dir ldflag <<<"$spec"
        ld="-X $ldflag=$version"
        tags=e2etrust
        if [ "$name" = maktaba-streaming ]; then
            tags="e2etrust tvstaging" # as the release builds it (Makefile STREAMING_TAGS)
        fi
        if [ "$name" = maktaba-api ] && [ "$schema" -gt 0 ]; then
            ld="$ld -X main.e2eSchemaRev=$schema"
        fi
        echo "build.sh: $name $version (from $src)"
        (cd "$src/$dir" && CGO_ENABLED=0 GOTOOLCHAIN=local go build -trimpath -tags "$tags" -ldflags "$ld" \
            -o "$dst/$name" .)
    done
    cp -R "$src/shared/db/migrations" "$dst/migrations"
}

build "$prev_src" "$out/prev" "$prev_version" 0
if [ -n "$guard_src" ]; then
    build "$guard_src" "$out/guard" "$guard_version" 0
fi
build "$cur_src" "$out/cur" "$cur" $((rev + 1))
build "$cur_src" "$out/next" "$next" $((rev + 1))
# story 51.18 (scenario 13): a release after the failing one that passes. It carries the
# failing release's migration too (rev+2, kept by the rollback: afterSpec), so it knows it
build "$cur_src" "$out/after" "$after" $((rev + 2))

# wheel SRC DST VERSION: the release's real pipeline wheel, stamped with its version as the
# release's packaging stamps it (deploy/packaging/node/build-release.sh: the copy of
# pipeline/ with plugins/ beside it, which hatch_build.py bundles), in DST/pipeline/, with
# its tree's runtime pins (uv.lock, no extra: no ML). The per-wave scenarios (16.x) run it:
# tools/rehearsal/venvs.sh makes one environment of each.
wheel() {
    local src="$1" dst="$2" version="$3" tmp
    tmp="$(mktemp -d)"
    tar -C "$src" --exclude=.venv --exclude=__pycache__ --exclude=.mypy_cache --exclude=.pytest_cache \
        --exclude=.ruff_cache --exclude=target --exclude=node_modules -cf - pipeline plugins | tar -C "$tmp" -xf -
    sed -i.bak -e "s/^version = \".*\"/version = \"$version\"/" "$tmp/pipeline/pyproject.toml"
    sed -i.bak -e "s/^__version__ = \".*\"/__version__ = \"$version\"/" "$tmp/pipeline/src/maktaba_pipeline/__init__.py"
    if ! grep -q "^version = \"$version\"" "$tmp/pipeline/pyproject.toml" ||
        ! grep -q "^__version__ = \"$version\"" "$tmp/pipeline/src/maktaba_pipeline/__init__.py"; then
        echo "build.sh: could not stamp $version into $src's pipeline" >&2
        exit 1
    fi
    echo "build.sh: the pipeline wheel $version (from $src)"
    mkdir -p "$dst/pipeline"
    uv build --wheel --project "$tmp/pipeline" --out-dir "$dst/pipeline" --quiet
    (cd "$tmp/pipeline" && uv export --frozen --no-dev --no-emit-project --no-hashes --format requirements-txt \
        --quiet) >"$dst/pipeline/constraints.txt"
    rm -rf "$tmp"
}
# next and after are this commit too: their pipeline is cur's, as their binaries are
wheel "$prev_src" "$out/prev" "$prev_version"
wheel "$cur_src" "$out/cur" "$cur"

# story 51.18 (scenarios 13, 14): this commit's tool.yt-dlp pack for this machine's
# platform, built by the release's own pack build for each of this commit's versions,
# with the index gen-components-index makes of it (the harness signs it with the release:
# it sets the commit and the times the fake release has). A tree without the pack build
# (a proof run of a tree from before it) has none: scenarios 13 and 14 then cannot run.
platform="$(go env GOOS)-$(go env GOARCH)"
if [ -f "$cur_src/tools/release/packs/build.sh" ]; then
    export SOURCE_DATE_EPOCH="${SOURCE_DATE_EPOCH:-$(git -C "$cur_src" log -1 --pretty=%ct 2>/dev/null || date +%s)}"
    for v in "$cur" "$next" "$after"; do
        echo "build.sh: the tool.yt-dlp pack of $v ($platform)"
        bash "$cur_src/tools/release/packs/build.sh" --version "$v" --platform "$platform" --only tool.yt-dlp \
            --out "$out/packs/$v"
        # --platform and --only: the index of the one pack built here (a missing pack of
        # the release is an error; this kit builds one); a tree from before the two flags
        # left the others out with a warning
        only=(--platform "$platform" --only tool.yt-dlp)
        grep -q '"only"' "$cur_src/tools/release/cmd/gen-components-index/main.go" || only=()
        (cd "$cur_src/tools/release" && GOTOOLCHAIN=local go run ./cmd/gen-components-index --version "$v" \
            --commit 0000000000000000000000000000000000000000 --published "$(date -u +%Y-%m-%dT%H:%M:%SZ)" \
            --dist "$out/packs/$v" ${only[@]+"${only[@]}"})
    done
else
    echo "build.sh: $cur_src has no pack build: no packs in the kit"
fi

# Epic 54 (story 54.07 §8, scenario 15): the plugin host and the test guest. A tree from
# before the plugin host, or a machine without cargo, has none: scenario 15 then cannot run.
if [ -f "$cur_src/plugind/Cargo.toml" ] && command -v cargo >/dev/null 2>&1; then
    echo "build.sh: maktaba-plugind and the hello guest (from $cur_src)"
    mkdir -p "$out/plugins"
    (cd "$cur_src/plugind" && cargo build --locked --release -p maktaba-plugind)
    cp "$cur_src/plugind/target/release/maktaba-plugind" "$out/plugins/maktaba-plugind"
    (cd "$cur_src/plugind/guests" && cargo build --locked --release --target wasm32-wasip2 -p hello)
    cp "$cur_src/plugind/guests/target/wasm32-wasip2/release/hello.wasm" "$out/plugins/hello.wasm"
else
    echo "build.sh: no plugin host (no cargo, or $cur_src has no plugind): no plugins in the kit"
fi

cat >"$out/versions.env" <<EOF
PREV=$prev_version
GUARD=$guard_version
FAILED=$failed
CUR=$cur
NEXT=$next
AFTER=$after
PLATFORM=$platform
REV=$rev
PREV_COMMIT=$(git -C "$prev_src" rev-parse HEAD 2>/dev/null || echo unknown)
CUR_COMMIT=$(git -C "$cur_src" rev-parse HEAD 2>/dev/null || echo unknown)
EOF
echo "build.sh: the kit is in $out"
cat "$out/versions.env"
