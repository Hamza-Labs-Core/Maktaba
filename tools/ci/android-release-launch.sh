#!/usr/bin/env bash
# Opens an Android app as it ships (its release APK, R8 on) on the running emulator and checks
# that it stays open. The unit tests run code R8 never touched, so a class R8 removes or renames
# wrongly shows only here.
#
#   tools/ci/android-release-launch.sh APK PACKAGE LAUNCHER_CATEGORY LOG
#
# CI's release APK is unsigned; it is signed here with a throwaway key.
set -euo pipefail

apk="$1" package="$2" category="$3" log="$4"
# seconds: how long the app must stay open, the pause before a second try, and between looks
# for its process (tests set them to 0)
wait="${RELEASE_LAUNCH_WAIT:-20}" pause="${RELEASE_LAUNCH_PAUSE:-30}" poll="${RELEASE_LAUNCH_POLL:-2}"
sdk="${ANDROID_HOME:?ANDROID_HOME is not set}"
apksigner="$(find "$sdk/build-tools" -name apksigner | sort -V | tail -1)"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

keytool -genkeypair -keystore "$work/key.jks" -storepass throwaway -alias k -keyalg RSA -keysize 2048 \
  -validity 2 -dname CN=ci >/dev/null 2>&1
"$apksigner" sign --ks "$work/key.jks" --ks-pass pass:throwaway --out "$work/app.apk" "$apk"

# another build of the app has another key
adb uninstall "$package" >/dev/null 2>&1 || true
adb install "$work/app.apk"
mkdir -p "$(dirname "$log")"

fail() {
  echo "::error::$package: $1"
  grep -m 1 -A 79 'FATAL EXCEPTION' "$log" || true
  exit 1
}

app_pid() { adb shell pidof "$package" | tr -d '\r' || true; }

# Opens the app and sets `first`, its process soon after.
open_app() {
  adb logcat -c || true
  adb shell monkey -p "$package" -c "$category" 1 >/dev/null
  first=""
  for _ in 1 2 3 4 5; do
    sleep "$poll"
    first="$(app_pid)"
    if [ -n "$first" ]; then break; fi
  done
  adb logcat -d -v threadtime >"$log"
}

# the log's lines name the package whole: another app's name can begin with it
not_started() { grep -Eq "Failure starting process ${package//./\\.}([^A-Za-z0-9_.]|\$)" "$log"; }

open_app
# An emulator that has only just booted can be out of memory for any new process. The app never
# ran then, so that says nothing about it: open it once more. A second refusal fails.
if [ -z "$first" ] && not_started; then
  echo "$package: the emulator could not start a process; opening it again in $pause s"
  sleep "$pause"
  open_app
fi
sleep "$wait"
adb logcat -d -v threadtime >"$log"
last="$(app_pid)"
if [ -z "$first" ] && [ -z "$last" ] && not_started; then
  fail "the emulator could not start a process for the release app, twice"
fi
if [ -z "$last" ] || grep -q "Process: $package" "$log"; then
  fail "the release app closed after it was opened"
fi
if [ -n "$first" ] && [ "$first" != "$last" ]; then
  fail "the release app's process ended and another was started ($first, then $last)"
fi
if grep -q "ANR in $package" "$log"; then
  fail "the release app stopped answering"
fi
# its screen is still there (not always in front: a permission question may be over it)
activities="$(adb shell dumpsys activity activities)"
if ! grep -Eq "Hist +#[0-9]+: ActivityRecord\{[^}]* $package/" <<<"$activities"; then
  fail "the release app's screen closed (its process is still running)"
fi
echo "$package: the release app is open after $wait s"
adb uninstall "$package" >/dev/null
