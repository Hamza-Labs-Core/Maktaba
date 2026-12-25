#!/usr/bin/env python3
"""Opens each Apple app as it ships (Release, no test hooks) and checks that it stays open.

    tools/apple/release-launch.py PRODUCTS [--seconds 20]
    tools/apple/release-launch.py --self-test

The UI tests drive an optimised build with the tests' hooks compiled in
(apps/apple/Config/ReleaseTests.xcconfig), so nothing else runs the code a person gets. PRODUCTS
is a derived data folder's Build/Products. The Player and the Remote open on a new iPhone
simulator, Maktaba TV on a new Apple TV's, the Mac Player on this Mac. An app whose process is
gone before the time is up fails the check, with its crash report's first lines. A simulator that
has not booted in 5 minutes is made once more. The simulators are deleted at the end.
"""

from __future__ import annotations

import argparse
import contextlib
import importlib.util
import io
import os
import pathlib
import re
import subprocess
import sys
import tempfile
import time
from collections.abc import Callable

BOOT = 300  # seconds; a boot takes well under one minute
REPORT_LINES = 60
XCODE = pathlib.Path(__file__).with_name("xcode.py")
REPORTS = pathlib.Path.home() / "Library/Logs/DiagnosticReports"

_spec = importlib.util.spec_from_file_location("sim_log", pathlib.Path(__file__).with_name("sim-log.py"))
assert _spec and _spec.loader
sim_log = importlib.util.module_from_spec(_spec)
_spec.loader.exec_module(sim_log)

SIMULATED = {
    "iphone": [
        ("Release-iphonesimulator/Maktaba Player.app", "com.hamzalabs.maktaba.player"),
        ("Release-iphonesimulator/Maktaba Remote.app", "com.hamzalabs.maktaba.remote"),
    ],
    "appletv": [("Release-appletvsimulator/Maktaba TV.app", "com.hamzalabs.maktaba.tv")],
}
MAC = "Release/Maktaba Player Mac.app"


def pid_of(output: str) -> int:
    """`simctl launch` prints "<bundle id>: <pid>"."""
    m = re.search(r": (\d+)\s*$", output)
    if not m:
        raise ValueError(f"no process id in {output!r}")
    return int(m[1])


def running(pid: int) -> bool:
    """A simulator's app is a process of the host's; a zombie has ended."""
    out = subprocess.run(["ps", "-o", "stat=", "-p", str(pid)], capture_output=True, text=True, check=False).stdout
    return bool(out.strip()) and not out.strip().startswith("Z")


def stays_open(
    pid: int,
    seconds: float,
    alive: Callable[[int], bool] = running,
    sleep: Callable[[float], None] = time.sleep,
) -> float | None:
    """None when it is still there after `seconds`, else about when it had gone."""
    waited = 0.0
    while waited < seconds:
        if not alive(pid):
            return waited
        sleep(1)
        waited += 1
    return None if alive(pid) else waited


def crash_report(pid: int, since: float, folder: pathlib.Path, wait: float = 20) -> str:
    """The first lines of the crash report of `pid` made since `since`, "" when there is none.
    A simulator's app has its report on the host too, written some seconds after the end."""
    until = time.monotonic() + wait
    while True:
        for report in sim_log.crash_reports(folder, since):
            if sim_log.crash_pid(report) == pid:
                lines = report.read_text(errors="replace").splitlines()
                return "\n".join([str(report), *lines[:REPORT_LINES]])
        if time.monotonic() >= until:
            return ""
        time.sleep(1)


def verdict(name: str, pid: int, gone: float | None, seconds: float, since: float) -> bool:
    if gone is None:
        print(f"{name}: open after {seconds:.0f} s")
        return True
    print(f"::error::{name}: the Release app closed within {gone:.0f} s of opening")
    print(crash_report(pid, since, REPORTS) or f"{name}: no crash report: it ended without crashing, or was killed")
    return False


def simctl(*args: str, timeout: float = 300) -> str:
    """simctl's answer; what it said on stderr is printed when it fails."""
    done = subprocess.run(["xcrun", "simctl", *args], capture_output=True, text=True, check=False, timeout=timeout)
    if done.returncode:
        print(f"::error::simctl {args[0]} failed ({done.returncode}): {done.stderr.strip() or 'it did not say why'}")
        done.check_returncode()
    return done.stdout


def deleted(udid: str) -> None:
    subprocess.run(["xcrun", "simctl", "delete", udid], check=False)


def booted(make: Callable[[str], str], boot: Callable[[str], object], drop: Callable[[str], None]) -> str:
    """A new simulator (`make`, given its name's ending), booted; made once more when it does not."""
    for ending in ("", "-again"):
        udid = make(ending)
        try:
            boot(udid)
            return udid
        except BaseException as why:
            drop(udid)
            if ending or not isinstance(why, subprocess.SubprocessError):
                raise
            print(f"::warning::the simulator did not boot ({why}): made again")
    raise AssertionError("not reached")


def simulated(kind: str, apps: list[tuple[pathlib.Path, str]], seconds: float) -> bool:
    name = f"maktaba-release-{os.environ.get('GITHUB_RUN_ID', os.getpid())}-{kind}"

    def make(ending: str) -> str:
        return subprocess.run(
            [sys.executable, str(XCODE), "simulator", kind, name + ending], stdout=subprocess.PIPE, text=True, check=True
        ).stdout.strip()

    udid = booted(make, lambda u: simctl("bootstatus", u, "-b", timeout=BOOT), deleted)
    ok = True
    try:
        for app, bundle in apps:
            simctl("install", udid, str(app))
            since = time.time()
            pid = pid_of(simctl("launch", udid, bundle))
            ok = verdict(app.stem, pid, stays_open(pid, seconds), seconds, since) and ok
    finally:
        deleted(udid)
    return ok


def on_this_mac(app: pathlib.Path, seconds: float) -> bool:
    since = time.time()
    process = subprocess.Popen([str(app / "Contents/MacOS" / app.stem)])
    try:
        gone = stays_open(process.pid, seconds, alive=lambda _: process.poll() is None)
        return verdict(app.stem, process.pid, gone, seconds, since)
    finally:
        process.kill()
        process.wait()


def self_test() -> int:
    assert pid_of("com.hamzalabs.maktaba.player: 4242\n") == 4242
    try:
        pid_of("An error was encountered")
        raise AssertionError("an answer with no pid was read as one")
    except ValueError:
        pass
    naps: list[float] = []
    assert stays_open(1, 3, lambda _: True, naps.append) is None and len(naps) == 3
    answers = iter([True, True, False])
    assert stays_open(1, 20, lambda _: next(answers), naps.append) == 2
    assert running(os.getpid())
    ended = subprocess.Popen(["true"])
    time.sleep(0.5)  # ended and not waited for: a zombie
    assert not running(ended.pid)
    ended.wait()

    made: list[str] = []
    dropped: list[str] = []

    def make(ending: str) -> str:
        made.append(f"sim{ending}")
        return made[-1]

    def slow_once(udid: str) -> None:
        if udid == "sim":
            raise subprocess.TimeoutExpired("bootstatus", BOOT)

    def never(udid: str) -> None:
        raise subprocess.TimeoutExpired("bootstatus", BOOT)

    said = io.StringIO()  # its warnings are not this run's
    with contextlib.redirect_stdout(said):
        assert booted(make, slow_once, dropped.append) == "sim-again" and dropped == ["sim"]
        made.clear()
        dropped.clear()
        try:
            booted(make, never, dropped.append)
            raise AssertionError("a simulator that never boots was taken as booted")
        except subprocess.TimeoutExpired:
            assert dropped == made == ["sim", "sim-again"]
    assert said.getvalue().count("made again") == 2

    with tempfile.TemporaryDirectory() as d:
        folder = pathlib.Path(d)
        assert crash_report(7, 0, folder, wait=0) == ""
        (folder / "Maktaba Player-1.ips").write_text('{"app_name":"Maktaba Player"}\n{"pid": 7, "why": "x"}\n')
        assert '"why": "x"' in crash_report(7, 0, folder, wait=0)
        assert crash_report(8, 0, folder, wait=0) == "", "another process's report"
        assert crash_report(7, time.time() + 60, folder, wait=0) == "", "an old report"
    print("ok")
    return 0


def main() -> int:
    ap = argparse.ArgumentParser(description=__doc__.split("\n\n")[0])
    ap.add_argument("products", nargs="?", type=pathlib.Path)
    ap.add_argument("--seconds", type=float, default=20)
    ap.add_argument("--self-test", action="store_true")
    a = ap.parse_args()
    if a.self_test:
        return self_test()
    if a.products is None:
        ap.error("PRODUCTS is missing")
    paths = [p for apps in SIMULATED.values() for p, _ in apps] + [MAC]
    missing = [p for p in paths if not (a.products / p).is_dir()]
    if missing:
        print(f"::error::not built: {', '.join(missing)}")
        return 1
    ok = on_this_mac(a.products / MAC, a.seconds)
    for kind, apps in SIMULATED.items():
        ok = simulated(kind, [(a.products / p, b) for p, b in apps], a.seconds) and ok
    return 0 if ok else 1


if __name__ == "__main__":
    sys.exit(main())
