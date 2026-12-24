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
adb logcat -c || true
adb shell monkey -p "$package" -c "$category" 1 >/dev/null
sleep 20
mkdir -p "$(dirname "$log")"
adb logcat -d -v threadtime >"$log"
pid="$(adb shell pidof "$package" | tr -d '\r' || true)"
if [ -z "$pid" ] || grep -q "Process: $package" "$log"; then
  echo "::error::$package: the release app closed after it was opened"
  grep -A 40 'FATAL EXCEPTION' "$log" | head -80 || true
  exit 1
fi
echo "$package: the release app is open after 20 s"
adb uninstall "$package" >/dev/null
