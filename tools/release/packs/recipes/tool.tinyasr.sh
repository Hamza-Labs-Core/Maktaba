#!/usr/bin/env bash
# tool.tinyasr: TinyASR's program (native/tinyasr) and its three models, in tinyasr/, with
# their licences (Epic 54, story 54.55). Every platform is built from one Linux (or macOS)
# runner: zig links for the others, so no platform needs a runner of its own. It needs rustup
# (native/tinyasr/rust-toolchain.toml names the compiler, which rustup installs) and uv.
set -euo pipefail
here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
stage="$1" platform="$2"
# shellcheck source-path=SCRIPTDIR source=../pins.env
. "$here/../pins.env"
# shellcheck source-path=SCRIPTDIR source=../fetch.sh
. "$here/../fetch.sh"

exe=""
case "$platform" in
    # glibc 2.28: what the pipeline's own wheels ask of a Linux machine
    linux-amd64) triple=x86_64-unknown-linux-gnu glibc=.2.28 ;;
    linux-arm64) triple=aarch64-unknown-linux-gnu glibc=.2.28 ;;
    windows-amd64) triple=x86_64-pc-windows-gnu glibc="" exe=.exe ;;
    darwin-arm64) triple=aarch64-apple-darwin glibc="" ;;
    *) echo "tool.tinyasr: no build for $platform" >&2; exit 1 ;;
esac
mkdir -p "$stage/tinyasr" "$stage/licenses"

# ---- the program -----------------------------------------------------------------------
crate="$REPO_ROOT/native/tinyasr"
uv venv -q "$WORK/cross"
VIRTUAL_ENV="$WORK/cross" uv pip install -q --require-hashes -r "$crate/cross-requirements.txt"
(
    cd "$crate"
    # the pinned toolchain's own cargo and rustc, whatever else is on PATH
    rustup show active-toolchain >/dev/null 2>&1 || rustup toolchain install
    rustup target add "$triple"
    bin="$(dirname "$(rustup which cargo)")"
    export PATH="$bin:$WORK/cross/bin:$PATH" CARGO_TARGET_DIR="$WORK/target"
    # no path of the building machine in the program: the same bytes from any checkout
    export RUSTFLAGS="--remap-path-prefix=$crate=/src --remap-path-prefix=$WORK=/work --remap-path-prefix=${CARGO_HOME:-$HOME/.cargo}=/cargo"
    # macOS: the linker makes the program's UUID from its debug entries too, which name $WORK
    [ "$platform" != darwin-arm64 ] || RUSTFLAGS="$RUSTFLAGS -Clink-arg=-Wl,-S"
    cargo zigbuild --locked --release --target "$triple$glibc"
)
install -m 0755 "$WORK/target/$triple/release/maktaba-tinyasr$exe" "$stage/tinyasr/maktaba-tinyasr$exe"

# ---- the models ------------------------------------------------------------------------
# model NAME GZ_SHA256 SHA256: tinyasr/NAME, checked packed and unpacked
model() {
    local gz
    gz="$(fetch "$TINYASR_MODELS_URL/$1.gz" "$2" "$1.gz")"
    gunzip -c "$gz" >"$stage/tinyasr/$1"
    check_sha256 "$stage/tinyasr/$1" "$3"
    chmod 0644 "$stage/tinyasr/$1"
}
model ar.tzf "$TINYASR_AR_GZ_SHA256" "$TINYASR_AR_SHA256"
model silero_vad.onnx "$TINYASR_VAD_GZ_SHA256" "$TINYASR_VAD_SHA256"
model tinylid.bin "$TINYASR_LID_GZ_SHA256" "$TINYASR_LID_SHA256"

# ---- the licences ----------------------------------------------------------------------
# licence NAME URL SHA256
licence() {
    local f
    f="$(fetch "$2" "$3" "LICENSE-$1")"
    install -m 0644 "$f" "$stage/licenses/$1.txt"
}
licence tinyasr "$TINYASR_LICENSE_URL" "$TINYASR_LICENSE_SHA256"
licence silero-vad "$SILERO_LICENSE_URL" "$SILERO_LICENSE_SHA256"
licence whisper "$WHISPER_LICENSE_URL" "$WHISPER_LICENSE_SHA256"
licence rust "$RUST_LICENSE_URL" "$RUST_LICENSE_SHA256"
install -m 0644 "$crate/NOTICE.txt" "$stage/licenses/NOTICE.txt"
