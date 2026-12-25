#!/usr/bin/env bash
# Builds the Windows app with the server payload inside (Epic 38, story 38.11): Maktaba.exe
# and <install>\server as one NSIS installer (current user, %LOCALAPPDATA%\Maktaba, no
# administrator): payload.sh, then `tauri build` with the overlay it writes, then the hooks'
# test (test-hooks.sh) and check.sh on the installer (a silent install over a client-only
# app, a reinstall, an update (/UPDATE) and an uninstall, in a temporary folder). `make
# win-app` runs it; so does CI's win-app gate. desktop-release.yml runs the same three steps around
# tauri-action (which also publishes the updater feed).
#
# Unsigned: SmartScreen warns on the first run of a downloaded installer. A release is
# Authenticode-signed in desktop-release.yml (README.md, Signing). With MAKTABA_WIN_SIGN_THUMB
# set (a pull request's Windows app job: tools/release/win-sign/test-cert.ps1's throwaway
# certificate) it signs as the release's Windows leg does, through the same scripts: the
# payload's own programs (sign-files.ps1), then Maktaba.exe and the installer through tauri's
# signCommand (tauri_sign.py), then the portable Maktaba.exe, and checks them after the
# installer's check (check-desktop.ps1).
#
# Usage: build-app.sh [--version VERSION]   (extra options go to payload.sh)
# Output: <cargo target dir>/release/bundle/nsis/Maktaba_<version>_x64-setup.exe
#         (apps/desktop/src-tauri/target unless CARGO_TARGET_DIR is set)
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/../../.." && pwd)"
BUILD="$REPO_ROOT/build/win-app"

case "$(uname -s)" in
    MINGW*|MSYS*) ;;
    *) echo "build-app: the Windows app is built on Windows, in Git Bash" >&2; exit 1 ;;
esac

"$SCRIPT_DIR/payload.sh" --build "$BUILD" "$@"

SIGN_DIR="$REPO_ROOT/tools/release/win-sign"
signed=""
if [ -n "${MAKTABA_WIN_SIGN_THUMB:-}" ]; then
    signed=1
    # as desktop-release.yml's certum-sign step (files: build/win-app/server/bin/maktaba-*.exe)
    # and its "tauri signs the Windows app" step
    FILES="$(cygpath -w "$BUILD/server/bin")\\maktaba-*.exe" \
        pwsh -NoProfile -NonInteractive -File "$(cygpath -w "$SIGN_DIR/sign-files.ps1")"
    python "$SIGN_DIR/tauri_sign.py" "$BUILD/tauri.win-app.conf.json" "$(cygpath -w "$SIGN_DIR/sign.ps1")"
    MAKTABA_WIN_SIGN_SKIP_UNDER="$(cygpath -w "$BUILD/server")"
    export MAKTABA_WIN_SIGN_SKIP_UNDER
fi

cd "$REPO_ROOT/apps/desktop"
[ -d node_modules ] || pnpm install --frozen-lockfile
pnpm exec tauri build --bundles nsis --config "$(cygpath -m "$BUILD/tauri.win-app.conf.json")"

target="$(cygpath -u "${CARGO_TARGET_DIR:-$REPO_ROOT/apps/desktop/src-tauri/target}")"
if [ -n "$signed" ]; then
    # as desktop-release.yml's "Sign the portable Maktaba.exe": tauri put the unsigned build back
    pwsh -NoProfile -NonInteractive -File "$(cygpath -w "$SIGN_DIR/sign.ps1")" "$(cygpath -w "$target/release/Maktaba.exe")"
fi
# the newest installer: an earlier build of another version may still be there
setup=""
for f in "$target"/release/bundle/nsis/*-setup.exe; do
    if [ -f "$f" ] && { [ -z "$setup" ] || [ "$f" -nt "$setup" ]; }; then setup="$f"; fi
done
[ -n "$setup" ] || { echo "build-app: no installer in $target/release/bundle/nsis" >&2; exit 1; }
# story 13.14: the script tauri compiled is Maktaba's template (its two pages, both languages,
# the art), as tauri rendered it beside the build
script="$target/release/nsis/x64/installer.nsi"
for want in 'Page custom MaktabaWelcome MaktabaWelcomeLeave' '!define MUI_PAGE_CUSTOMFUNCTION_SHOW MaktabaInstallingShow' \
    '!insertmacro MUI_LANGUAGE "English"' '!insertmacro MUI_LANGUAGE "Arabic"' 'installer-hooks.nsh'; do
    grep -qF "$want" "$script" || { echo "build-app: $script has no '$want': tauri did not use windows/installer.nsi" >&2; exit 1; }
done
echo "build-app: ${script##*/}: Maktaba's two pages, English and Arabic, the server's hooks"
# the hooks on both kinds of Maktaba.exe (this build has one of them), with tauri's makensis
"$SCRIPT_DIR/test-hooks.sh"
"$SCRIPT_DIR/check.sh" --installer "$setup"
if [ -n "$signed" ]; then
    # as desktop-release.yml's "Check the Windows signatures"
    pwsh -NoProfile -NonInteractive -File "$(cygpath -w "$SIGN_DIR/check-desktop.ps1")" \
        -Setup "$(cygpath -w "$setup")" -Server "$(cygpath -w "$BUILD/server")" \
        -Portable "$(cygpath -w "$target/release/Maktaba.exe")"
fi
du -sh "$BUILD/server" "$setup"
