#!/usr/bin/env bash
# Prepares a Linux machine for the isolated runner (the CI fallback, store-check-runner.yml),
# before anything of the plugin runs and while the network is still there. Everything the
# checks need goes in /opt/store-check, which the checks' own user can read:
#
#   /opt/store-check/rust     the pinned Rust release with wasm32-wasip2 (rust-version.sh), a
#                             toolchain folder used directly: no rustup, no HOME needed
#   /opt/store-check/runner   run.sh and its scripts
#   /opt/store-check/in       the package and the source archive (the caller puts them there)
#   /opt/store-check/out      the report (the checks' user writes only here and in /tmp)
#
# Needs: sudo and rustup. The `store-check` user it makes has no sudo, no docker group and no
# home. isolate.sh then runs the checks.
set -euo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
root=/opt/store-check
version="$("$here/rust-version.sh")"

id store-check >/dev/null 2>&1 || sudo useradd --system --no-create-home --shell /usr/sbin/nologin store-check
sudo install -d -m 0755 -o "$(id -u)" -g "$(id -g)" "$root" "$root/in" "$root/runner"
sudo install -d -m 0755 -o store-check "$root/out"

RUSTUP_HOME="$root/rustup" CARGO_HOME="$root/cargo" \
  rustup toolchain install "$version" --profile minimal --target wasm32-wasip2 --no-self-update
ln -sfn "$(RUSTUP_HOME="$root/rustup" CARGO_HOME="$root/cargo" rustup run "$version" rustc --print sysroot)" "$root/rust"
"$root/rust/bin/cargo" --version
"$root/rust/bin/rustc" --version

install -m 0755 "$here"/*.sh "$here"/*.py "$root/runner/"
