#!/usr/bin/env bash
# fetch URL SHA256 NAME: the file at URL, in $WORK/downloads/NAME, checked against SHA256
# (a mismatch fails the recipe and keeps nothing); prints its path. Sourced by the recipes
# that download (pins.env holds their URLs and digests).
#
# raw.githubusercontent.com turns busy runners away (503, 429), and one refused file failed the
# v0.3.207 release: a file it does not give comes from jsDelivr, which serves the same commit.
# The digest is checked whichever gave it.
fetch() {
    local url="$1" sum="$2" name="$3" dir="${WORK:?}/downloads"
    mkdir -p "$dir"
    if [ ! -f "$dir/$name" ]; then
        curl -fsSL --retry 3 --retry-delay 5 -o "$dir/$name.part" "$url" ||
            second_source "$url" "$dir/$name.part" ||
            { echo "fetch: $url did not download" >&2; return 1; }
        mv "$dir/$name.part" "$dir/$name"
    fi
    check_sha256 "$dir/$name" "$sum" || { rm -f "$dir/$name"; return 1; }
    echo "$dir/$name"
}

# second_source URL FILE: a raw.githubusercontent.com URL's file from jsDelivr; fails for any other.
second_source() {
    local owner repo ref path
    case "$1" in
    https://raw.githubusercontent.com/*/*/*/*) ;;
    *) return 1 ;;
    esac
    IFS=/ read -r owner repo ref path <<<"${1#https://raw.githubusercontent.com/}"
    echo "fetch: $1 did not download; trying jsDelivr" >&2
    curl -fsSL --retry 3 --retry-delay 5 -o "$2" "https://cdn.jsdelivr.net/gh/$owner/$repo@$ref/$path"
}

# check_sha256 FILE SHA256: FILE's digest is SHA256.
check_sha256() {
    local got
    if command -v sha256sum >/dev/null 2>&1; then
        got="$(sha256sum "$1" | awk '{print $1}')"
    else
        got="$(shasum -a 256 "$1" | awk '{print $1}')"
    fi
    [ "$got" = "$2" ] || { echo "fetch: $1 has sha256 $got, not the pinned $2" >&2; return 1; }
}
