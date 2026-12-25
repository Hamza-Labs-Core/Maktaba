"""release.yml's plugin-store job submits the release's first-party packages to the plugin store
(Epic 54 story 54.45 §2, api/tools/fp-submit). It can never hold a release back, it does nothing
without the key, and only the two jobs that sign ever read the key.

Run: uv run --no-project --with pyyaml==6.0.3 --with pytest==8.4.2 pytest tools/ci/tests
"""

from __future__ import annotations

import re
import subprocess
from pathlib import Path

import yaml

ROOT = Path(__file__).resolve().parents[3]
WORKFLOWS = ROOT / ".github/workflows"
SECRET = "MAKTABA_PLUGIN_SIGNING_KEY"
JOBS = yaml.safe_load((WORKFLOWS / "release.yml").read_text())["jobs"]
JOB = JOBS["plugin-store"]


def needs_of(job: dict) -> list[str]:
    n = job.get("needs", [])
    return [n] if isinstance(n, str) else list(n)


def step(job: dict, name: str) -> dict:
    return next(s for s in job["steps"] if s.get("name") == name)


def test_it_follows_the_signed_release_and_blocks_nothing() -> None:
    assert needs_of(JOB) == ["package-plugins", "sign-and-release"]
    for need in needs_of(JOB):
        assert f"needs.{need}.result == 'success'" in JOB["if"]
    for name, job in JOBS.items():
        assert "plugin-store" not in needs_of(job), f"{name} waits on the plugin store"
    assert JOB["permissions"] == {"contents": "read"}


def test_without_the_key_it_only_says_so() -> None:
    first, *rest = JOB["steps"]
    assert first["id"] == "key"
    assert first["env"] == {"HAS_KEY": "${{ secrets." + SECRET + " != '' }}"}
    guard = "steps.key.outputs.set == 'true'"
    for s in rest:
        # a retry of the download runs only after an earlier attempt, which the key guards
        cond = s.get("if", "")
        assert guard in cond or re.search(r"steps\.artifact-release-plugins\S*\.outcome == 'failure'", cond), s


def test_the_key_is_read_by_the_two_signing_steps_only() -> None:
    use = "${{ secrets." + SECRET + " }}"
    readers = [
        (name, s["name"])
        for name, job in JOBS.items()
        for s in job.get("steps", [])
        if use in str(s)
    ]
    assert readers == [
        ("package-plugins", "Build the first-party packages"),
        ("plugin-store", "Submit the packages"),
    ]
    for path in WORKFLOWS.glob("*.yml"):
        if path.name != "release.yml":
            assert SECRET not in path.read_text(), path.name


def test_the_key_file_is_private_and_removed(tmp_path: Path) -> None:
    """The step's own script, with a fake go and fake tool: the key file is mode 600, and gone
    afterwards even when the submission fails."""
    script = step(JOB, "Submit the packages")["run"]
    bin_dir = tmp_path / "bin"
    bin_dir.mkdir()
    (tmp_path / "api").mkdir()
    tool = (
        "#!/bin/bash\n"
        'while [ "$1" != -key ]; do shift; done\n'
        '{ stat -c %a "$2" 2>/dev/null || stat -f %Lp "$2"; cat "$2"; echo; echo "[${DEVELOPER_KEY-unset}]"; } >"$RUNNER_TEMP/seen"\n'
        "exit 1\n"
    )
    go = bin_dir / "go"
    go.write_text(f"#!/bin/bash\ncat >\"$3\" <<'TOOL'\n{tool}TOOL\nchmod +x \"$3\"\n")
    go.chmod(0o755)
    env = {
        "PATH": f"{bin_dir}:/usr/bin:/bin",
        "RUNNER_TEMP": str(tmp_path),
        "TAG": "v0.9.0",
        "GITHUB_SHA": "0" * 40,
        "DEVELOPER_KEY": "not-a-real-key",
    }
    r = subprocess.run(["bash", "-c", script], cwd=tmp_path, env=env, capture_output=True, text=True)
    assert r.returncode == 1, r.stderr
    assert (tmp_path / "seen").read_text().split() == ["600", "not-a-real-key", "[unset]"]
    assert not (tmp_path / "maktaba-developer.key").exists()
    assert "not-a-real-key" not in r.stdout + r.stderr


def test_a_refused_plugin_does_not_stop_the_postgres_archives() -> None:
    """postgres-cdn.yml counts a release run as failed by its jobs' names, but for the leaf jobs
    that hold back nothing: the names it skips must be these jobs' own."""
    text = (WORKFLOWS / "postgres-cdn.yml").read_text()
    skipped = set(re.findall(r'\$2 != "([^"]+)"', text))
    assert skipped == {JOB["name"], JOBS["image-public"]["name"]}
