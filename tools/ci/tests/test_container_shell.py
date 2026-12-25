"""A workflow job in a container runs its steps with `sh -e` unless it names a shell, and the
images' `sh` (dash) has no `pipefail`: the step ends there. The Cast receiver's first deploy was
live and its run red for that."""
from pathlib import Path

import yaml

WORKFLOWS = Path(__file__).resolve().parents[3] / ".github" / "workflows"


def _shell(of: dict) -> str | None:
    return ((of.get("defaults") or {}).get("run") or {}).get("shell")


def test_a_container_step_with_pipefail_runs_in_bash() -> None:
    wrong = []
    for path in sorted(WORKFLOWS.glob("*.yml")):
        flow = yaml.safe_load(path.read_text(encoding="utf-8"))
        for name, job in (flow.get("jobs") or {}).items():
            if "container" not in job:
                continue
            for step in job.get("steps", []):
                shell = step.get("shell") or _shell(job) or _shell(flow) or "sh"
                if "pipefail" in str(step.get("run", "")) and not shell.startswith("bash"):
                    wrong.append(f"{path.name}: {name}: {step.get('name')}")
    assert not wrong, wrong
