#!/usr/bin/env bash
# lang.ar: the Hunspell dictionary of the ar language pack (Epic 52, story 52.16),
# pinned in ../lang-sources.toml, and Juthoor's words (story 52.4) in juthoor/.
set -euo pipefail
here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
bash "$here/../lang.sh" "$1" lang.ar
mkdir -p "$1/juthoor"
tar -xJf "$here/../data/juthoor-ar.tar.xz" -C "$1/juthoor"
