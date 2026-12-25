"""Every workflow that checks the repository out drops a download that has gone silent.

A checkout that never got a byte held its job until the job's own limit (15 minutes, twice on
2026-12-25). With git's low-speed limits it fails after a minute and actions/checkout tries again.
The limit is 20 bytes a second, not 1: a server that is stuck can still send five bytes every five
seconds to keep the line open, and that is 1 byte a second. Git's progress lines are above 20.
A called workflow does not get its caller's env, so each file says it.
"""

from __future__ import annotations

from pathlib import Path

import pytest
import yaml

WORKFLOWS = Path(__file__).resolve().parents[3] / ".github" / "workflows"
FILES = [
    p
    for p in sorted(WORKFLOWS.glob("*.y*ml"))
    if "actions/checkout@" in p.read_text("utf-8")
]


@pytest.mark.parametrize("path", FILES, ids=lambda p: p.name)
def test_a_silent_download_is_dropped(path: Path) -> None:
    env = yaml.safe_load(path.read_text("utf-8")).get("env") or {}
    assert (
        env.get("GIT_HTTP_LOW_SPEED_LIMIT"),
        env.get("GIT_HTTP_LOW_SPEED_TIME"),
    ) == ("20", "60")


def test_there_are_workflows_to_check() -> None:
    assert len(FILES) > 50
