#!/usr/bin/env bash
# Prints the Rust release the store rebuilds plugins with (C10). It is written in one place,
# the rust-toolchain.toml `mkp new rust` puts in a project, so a developer's build and the
# store's use the same one: the runner's workflow (setup.sh) and its image (Dockerfile) read it.
set -euo pipefail
file="${1:-$(cd "$(dirname "$0")/../.." && pwd)/plugind/crates/mkp/template/rust/rust-toolchain.toml}"
v="$(sed -n 's/^channel *= *"\([0-9][0-9.]*\)"$/\1/p' "$file")"
if ! [[ "$v" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
  echo "$file: the channel must be an exact release (1.2.3), not \"$v\"" >&2
  exit 1
fi
echo "$v"
