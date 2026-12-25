#!/usr/bin/env python3
"""Opens each Apple app as it ships (Release, no test hooks) and checks that it stays open.

    tools/apple/release-launch.py PRODUCTS [--seconds 20]
    tools/apple/release-launch.py --self-test

The UI tests drive an optimised build with the tests' hooks compiled in
(apps/apple/Config/ReleaseTests.xcconfig), so nothing else runs the code a person gets. PRODUCTS
is a derived data folder's Build/Products. The Player and the Remote open on a new iPhone
simulator, Maktaba TV on a new Apple TV's, the Mac Player on this Mac. An app whose process is
gone before the time is up fails the check. The simulators are deleted at the end.
"""

from __future__ import annotations

import argparse
import os
import pathlib
import re
import subprocess
import sys
import time
from collections.abc import Callable

XCODE = pathlib.Path(__file__).with_name("xcode.py")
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


def verdict(name: str, gone: float | None, seconds: float) -> bool:
    if gone is None:
        print(f"{name}: open after {seconds:.0f} s")
        return True
    print(f"::error::{name}: the Release app closed within {gone:.0f} s of opening")
    return False


def simctl(*args: str, timeout: float = 300) -> str:
    return subprocess.run(
        ["xcrun", "simctl", *args], capture_output=True, text=True, check=True, timeout=timeout
    ).stdout


def simulated(kind: str, apps: list[tuple[pathlib.Path, str]], seconds: float) -> bool:
    name = f"maktaba-release-{os.environ.get('GITHUB_RUN_ID', os.getpid())}-{kind}"
    udid = subprocess.run(
        [sys.executable, str(XCODE), "simulator", kind, name], stdout=subprocess.PIPE, text=True, check=True
    ).stdout.strip()
    ok = True
    try:
        simctl("bootstatus", udid, "-b", timeout=900)
        for app, bundle in apps:
            simctl("install", udid, str(app))
            pid = pid_of(simctl("launch", udid, bundle))
            ok = verdict(app.stem, stays_open(pid, seconds), seconds) and ok
    finally:
        subprocess.run(["xcrun", "simctl", "delete", udid], check=False)
    return ok


def on_this_mac(app: pathlib.Path, seconds: float) -> bool:
    process = subprocess.Popen([str(app / "Contents/MacOS" / app.stem)])
    try:
        gone = stays_open(process.pid, seconds, alive=lambda _: process.poll() is None)
        return verdict(app.stem, gone, seconds)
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
