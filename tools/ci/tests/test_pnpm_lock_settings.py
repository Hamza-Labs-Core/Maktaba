"""Each pnpm-lock.yaml keeps its package.json's `pnpm` overrides and patches.

The overrides hold patched versions of packages we do not name ourselves. A newer pnpm than ours
does not read them from package.json: an update of apps/mobile by Dependabot left them out, so
vulnerable versions came back, and our pnpm refused the lockfile in the release build.
"""

from __future__ import annotations

import json
import subprocess
from pathlib import Path
from typing import Any

import pytest
import yaml

ROOT = Path(__file__).resolve().parents[3]
LOCKS = subprocess.run(
    ["git", "ls-files", "pnpm-lock.yaml", "**/pnpm-lock.yaml"],
    cwd=ROOT,
    capture_output=True,
    text=True,
    check=True,
).stdout.split()


def problems(settings: dict[str, Any], lock: dict[str, Any]) -> list[str]:
    found = []
    if settings.get("overrides", {}) != lock.get("overrides", {}):
        found.append("the lockfile's overrides are not package.json's")
    patches = settings.get("patchedDependencies", {})
    locked = {k: v.get("path") for k, v in lock.get("patchedDependencies", {}).items()}
    if patches != locked:
        found.append("the lockfile's patches are not package.json's")
    found += [
        f"{p} is patched and not installed"
        for p in patches
        if p not in lock.get("packages", {})
    ]
    return found


def test_there_are_locks() -> None:
    assert len(LOCKS) >= 5


@pytest.mark.parametrize("lock", LOCKS)
def test_the_lock_has_its_package_s_settings(lock: str) -> None:
    path = ROOT / lock
    package = json.loads(path.with_name("package.json").read_text(encoding="utf-8"))
    found = problems(
        package.get("pnpm", {}), yaml.safe_load(path.read_text(encoding="utf-8"))
    )
    assert not found, (
        f"{lock}: {'; '.join(found)} (make it again: npx pnpm@9.15.4 install --lockfile-only)"
    )


def test_a_lock_without_them_is_found() -> None:
    settings = {
        "overrides": {"tar": "^8"},
        "patchedDependencies": {"a@1.0.0": "patches/a.patch"},
    }
    assert len(problems(settings, {"packages": {"a@1.0.1": {}}})) == 3
    assert len(problems(settings, {})) == 3
    whole = {
        "overrides": {"tar": "^8"},
        "patchedDependencies": {"a@1.0.0": {"hash": "x", "path": "patches/a.patch"}},
        "packages": {"a@1.0.0": {}},
    }
    assert problems(settings, whole) == []
