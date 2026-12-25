#!/usr/bin/env bash
# Makes the Google Play images of the three Android apps (docs/google-play.md, "Store listing"):
#
#   <app>/images/icon.png              graphics.html (drawn on art.png) in headless Chrome, 512x512
#   <app>/images/<lang>/feature.png    graphics.html, 1024x500
#   tv/images/<lang>/banner.png        graphics.html, 1280x720
#   player/images/<lang>/phone-N.jpg   the Player's demo shots (DemoScreenshotTest), the top
#                                      207 rows cut so the shot is 2:1 (Play's limit), as JPEG
#                                      (Play wants no alpha)
#   remote/images/<lang>/phone-N.jpg   the Remote's demo shots (its DemoScreenshotTest), already
#                                      2:1 (1233x2466), as JPEG, uncut
#   tv/images/<lang>/tv-N.jpg          the TV app's demo shots, as JPEG
#
# and sources.json: each image's source and its sha256, which tools/ci/tests checks, so a
# changed demo shot or graphics.html fails CI until this is run again.
#
# macOS only (Google Chrome, sips, and ffmpeg for the crop). Run from anywhere: bash apps/play-store/render.sh
set -euo pipefail

HERE="$(cd "$(dirname "$0")" && pwd)"
ROOT="$(cd "$HERE/../.." && pwd)"
CHROME="${CHROME:-/Applications/Google Chrome.app/Contents/MacOS/Google Chrome}"
[ -x "$CHROME" ] || { echo "render.sh: Google Chrome not found at $CHROME (set CHROME)" >&2; exit 1; }
command -v sips >/dev/null || { echo "render.sh: sips not found (macOS only)" >&2; exit 1; }
command -v ffmpeg >/dev/null || { echo "render.sh: ffmpeg not found (brew install ffmpeg)" >&2; exit 1; }

SOURCES="$(mktemp)"
trap 'rm -f "$SOURCES"' EXIT

# note OUT FROM...: records that OUT (relative to apps/play-store) is made from the FROM files
# (relative to the repository), with the sha256 of their bytes in that order.
note() {
  local out="$1" sha
  shift
  sha="$(cd "$ROOT" && cat "$@" | shasum -a 256 | cut -d' ' -f1)"
  printf '%s\t%s\t%s\n' "$out" "$*" "$sha" >>"$SOURCES"
}

# render OUT WIDTH HEIGHT QUERY
render() {
  mkdir -p "$(dirname "$HERE/$1")"
  "$CHROME" --headless=new --disable-gpu --hide-scrollbars --force-device-scale-factor=1 \
    --allow-file-access-from-files --virtual-time-budget=3000 --window-size="$2,$3" \
    --screenshot="$HERE/$1" "file://$HERE/graphics.html?$4" >/dev/null 2>&1
  note "$1" apps/play-store/graphics.html apps/play-store/art.png
}

# shot OUT FROM [CROP_TOP HEIGHT]
shot() {
  local tmp
  mkdir -p "$(dirname "$HERE/$1")"
  tmp="$(mktemp).png"
  cp "$ROOT/$2" "$tmp"
  if [ $# -ge 4 ]; then
    # sips ignores --cropOffset, so ffmpeg cuts the rows
    ffmpeg -loglevel error -y -i "$ROOT/$2" -vf "crop=iw:$4:0:$3" "$tmp"
  fi
  sips -s format jpeg -s formatOptions 92 "$tmp" --out "$HERE/$1" >/dev/null
  rm -f "$tmp"
  note "$1" "$2"
}

for app in player remote tv; do
  render "$app/images/icon.png" 512 512 "g=icon&app=$app"
done
for lang in en ar; do
  dir="$lang"; [ "$lang" = en ] && dir=en-US
  for app in player remote tv; do
    render "$app/images/$dir/feature.png" 1024 500 "g=feature&app=$app&lang=$lang"
  done
  render "tv/images/$dir/banner.png" 1280 720 "g=banner&app=tv&lang=$lang"

  n=1
  for screen in home film; do
    shot "player/images/$dir/phone-$n.jpg" \
      "apps/android/player/src/test/screenshots/demo/android-phone-$screen-$lang.png" 207 2466
    n=$((n + 1))
  done
  n=1
  for screen in queue attention machines; do
    shot "remote/images/$dir/phone-$n.jpg" "apps/android/remote/src/test/screenshots/demo/android-remote-$screen-$lang.png"
    n=$((n + 1))
  done
  n=1
  for screen in home library player guide; do
    shot "tv/images/$dir/tv-$n.jpg" "apps/tv/android/app/src/test/screenshots/demo/androidtv-$screen-$lang.png"
    n=$((n + 1))
  done
done

python3 - "$SOURCES" "$HERE/sources.json" <<'PY'
import json, sys
rows = [line.rstrip("\n").split("\t") for line in open(sys.argv[1], encoding="utf-8") if line.strip()]
out = {made: {"from": src.split(" "), "sha256": sha} for made, src, sha in sorted(rows)}
with open(sys.argv[2], "w", encoding="utf-8") as f:
    json.dump(out, f, indent=2)
    f.write("\n")
PY
echo "render.sh: $(wc -l <"$SOURCES" | tr -d ' ') images in apps/play-store"
