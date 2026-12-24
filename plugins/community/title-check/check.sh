#!/usr/bin/env bash
# Builds this plugin and checks its answer on each fixture. CI runs it (_plugins.yml).
#
#   ./check.sh [path to mkp]
#
# Needs mkp (plugind/crates/mkp), rustup and python3.
set -euo pipefail
mkp="${1:-mkp}"
case "$mkp" in */*) mkp="$(cd "$(dirname "$mkp")" && pwd)/$(basename "$mkp")" ;; esac
cd "$(dirname "$0")"

"$mkp" build .

# fixture, then what output_hash must be: v1-videos-flagged-empty-extension-separators-tags-spacing
while read -r fixture want; do
  "$mkp" test package --stage check_titles --fixtures "fixtures/$fixture.json" |
    python3 -c '
import json, sys
fixture, want = sys.argv[1:]
r = json.load(sys.stdin)["result"]
got = (r["outcome"], r["output_hash"])
if got != ("ok", want):
    sys.exit(f"{fixture}: got {got}, want {want}")
print(f"{fixture}: ok ({want})")' "$fixture" "$want"
done <<'FIXTURES'
library v1-14-8-1-2-2-3-1
empty-library v1-0-0-0-0-0-0-0
FIXTURES
