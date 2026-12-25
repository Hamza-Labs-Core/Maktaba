"""Every workflow that checks the repository out drops a download that has gone silent.

A checkout that never got a byte held its job until the job's own limit (15 minutes, twice on
2026-12-25). With git's low-speed limits it fails after a minute and actions/checkout tries again.
The limit is 20 bytes a second, not 1: a server that is stuck can still send five bytes every five
seconds to keep the line open, and that is 1 byte a second. Git's progress lines are above 20.
A called workflow does not get its caller's env, so each file says it.

The limits do not cover the connection being made: a server that accepts it and then says nothing
of TLS is waited for until curl's own 300 seconds, and git has no setting for that. So a job that
checks out has 10 minutes at least: one with 5 was cancelled as its checkout was to try again. (Seen here:
a job's own steps and a limit written as a number, as every job that checks out has it today.)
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


@pytest.mark.parametrize("path", FILES, ids=lambda p: p.name)
def test_a_job_outlives_a_connection_that_was_never_made(path: Path) -> None:
    jobs = yaml.safe_load(path.read_text("utf-8"))["jobs"]
    short = {
        name: job["timeout-minutes"]
        for name, job in jobs.items()
        if any(
            "actions/checkout@" in step.get("uses", "") for step in job.get("steps", [])
        )
        and isinstance(job.get("timeout-minutes"), int)
        and job["timeout-minutes"] < 10
    }
    assert not short, (
        f"{short}: at least 10: checkout may need 5 to give a connection up, then tries again"
    )
