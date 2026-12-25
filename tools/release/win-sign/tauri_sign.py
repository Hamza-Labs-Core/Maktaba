#!/usr/bin/env python3
"""Has tauri sign the Windows app with sign.ps1: bundle.windows.signCommand in a config overlay.

    tauri_sign.py <tauri config overlay .json> <sign.ps1>

tauri 2 runs the sign command on every file it signs on Windows (Maktaba.exe, the NSIS
installer, its uninstaller), with %1 standing for the file, before it writes the updater's
.sig: the updater signature is of the Authenticode-signed installer. The overlay is the one
tools/release/win-app/payload.sh writes (build/win-app/tauri.win-app.conf.json); the release
job adds the command only when the runner is signed in (connect.ps1).
"""

from __future__ import annotations

import json
import sys
from pathlib import Path


def sign_command(script: str) -> dict[str, object]:
    return {
        "cmd": "powershell.exe",
        "args": ["-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-File", script, "%1"],
    }


def add(config: Path, script: str) -> dict[str, object]:
    doc = json.loads(config.read_text(encoding="utf-8"))
    windows = doc.setdefault("bundle", {}).setdefault("windows", {})
    for k in ("certificateThumbprint", "signCommand"):
        if k in windows:
            raise SystemExit(f"tauri_sign: {config.name} already has bundle.windows.{k}")
    windows["signCommand"] = sign_command(script)
    config.write_text(json.dumps(doc, indent=2) + "\n", encoding="utf-8")
    return doc


def main(argv: list[str]) -> int:
    if len(argv) != 3:
        print(__doc__.split("\n\n")[1], file=sys.stderr)
        return 2
    add(Path(argv[1]), argv[2])
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv))
