"""tools/ci/android-release-launch.sh against a fake adb: what passes, what fails, and the
one case it opens the app a second time for."""

from __future__ import annotations

import os
import subprocess
from pathlib import Path

import pytest

SCRIPT = Path(__file__).resolve().parents[1] / "android-release-launch.sh"
APP = "com.example.app"
NO_MEMORY = f"E ActivityManager: Failure starting process {APP}"
SCREEN = f"    * Hist  #0: ActivityRecord{{1a2b u0 {APP}/.MainActivity t7}}"

# Each answer comes from a file named after the question and how many times the app was opened,
# then one named after the question alone.
ADB = """#!/usr/bin/env bash
cd "$FAKE"
opened=$(cat opened 2>/dev/null || echo 0)
answer() { cat "$1.$opened" 2>/dev/null || cat "$1" 2>/dev/null || true; }
case "$*" in
  *monkey*) echo $((opened + 1)) >opened ;;
  *pidof*)
    n=$(($(cat asked 2>/dev/null || echo 0) + 1))
    echo "$n" >asked
    if [ "$n" -gt 1 ] && [ -e later ]; then cat later; else answer pid; fi ;;
  "logcat -d"*) answer log ;;
  *dumpsys*) answer screen ;;
esac
"""


def _run(
    tmp_path: Path, **answers: str
) -> tuple[subprocess.CompletedProcess[str], int]:
    fake, tools, sdk = (
        tmp_path / "fake",
        tmp_path / "bin",
        tmp_path / "sdk/build-tools/34.0.0",
    )
    for d in (fake, tools, sdk):
        d.mkdir(parents=True)
    for name, text in {"pid": "41\n", "screen": SCREEN, "log": "", **answers}.items():
        (fake / name.replace("_", ".")).write_text(text, encoding="utf-8")
    for path, text in (
        (tools / "adb", ADB),
        (tools / "keytool", "#!/bin/sh\n"),
        (sdk / "apksigner", "#!/bin/sh\n"),
    ):
        path.write_text(text, encoding="utf-8")
        path.chmod(0o755)
    env = {
        **os.environ,
        "PATH": f"{tools}:{os.environ['PATH']}",
        "FAKE": str(fake),
        "ANDROID_HOME": str(tmp_path / "sdk"),
        **{f"RELEASE_LAUNCH_{k}": "0" for k in ("WAIT", "PAUSE", "POLL")},
    }
    done = subprocess.run(
        [
            "bash",
            str(SCRIPT),
            "app.apk",
            APP,
            "LAUNCHER",
            str(tmp_path / "out/log.txt"),
        ],
        env=env,
        capture_output=True,
        text=True,
        check=False,
    )
    return done, int((fake / "opened").read_text())


def test_an_app_that_stays_open_passes(tmp_path: Path) -> None:
    done, opened = _run(tmp_path)
    assert (done.returncode, opened) == (0, 1), done.stdout + done.stderr


def test_an_emulator_out_of_memory_gets_a_second_try(tmp_path: Path) -> None:
    done, opened = _run(tmp_path, pid_1="", log_1=NO_MEMORY)
    assert (done.returncode, opened) == (0, 2), done.stdout + done.stderr


def test_only_one_second_try(tmp_path: Path) -> None:
    done, opened = _run(tmp_path, pid="", log=NO_MEMORY)
    assert (done.returncode, opened) == (1, 2)
    assert "could not start a process" in done.stdout


@pytest.mark.parametrize(
    ("answers", "said"),
    [
        (
            {"pid": "", "log": f"FATAL EXCEPTION: main\nProcess: {APP}, PID: 41"},
            "closed after",
        ),
        ({"pid": ""}, "closed after"),
        ({"pid": "", "log": f"{NO_MEMORY}2"}, "closed after"),  # another app's process
        ({"log": f"FATAL EXCEPTION: main\nProcess: {APP}, PID: 41"}, "closed after"),
        ({"later": "77\n"}, "another was started (41, then 77)"),
        ({"later": ""}, "closed after"),
        ({"log": f"E ActivityManager: ANR in {APP}"}, "stopped answering"),
        ({"screen": SCREEN.replace(APP, "com.android.launcher3")}, "screen closed"),
    ],
)
def test_an_app_that_does_not_fails_at_once(
    tmp_path: Path, answers: dict[str, str], said: str
) -> None:
    done, opened = _run(tmp_path, **answers)
    assert (done.returncode, opened) == (1, 1), done.stdout + done.stderr
    assert said in done.stdout
