"""A workflow job in a container runs its steps with `sh -e` unless it names a shell, and the
images' `sh` (dash) has no `pipefail`, `[[ ]]`, `<<<` or `<(…)`: the step ends there. The Cast receiver's first deploy was
live and its run red for that."""
import re
from pathlib import Path

import yaml

WORKFLOWS = Path(__file__).resolve().parents[3] / ".github" / "workflows"

# what bash reads and dash does not, where a command or its input starts
BASH_ONLY = re.compile(r"\bpipefail\b|(?:^|[\s;(!])\[\[\s|<<<|<\(")


def _shell(of: dict) -> str | None:
    return ((of.get("defaults") or {}).get("run") or {}).get("shell")


def test_what_only_bash_reads_is_told_from_what_sh_reads() -> None:
    for run in ("set -o pipefail", "set -euo pipefail", "if [[ -n $x ]]; then", "cat <<< $x", "diff <(ls a) b"):
        assert BASH_ONLY.search(run), run
    for run in ('if [ -n "$x" ]; then', "cat <<EOF", "case $x in [[:digit:]]) ;; esac", "wc -l < file"):
        assert not BASH_ONLY.search(run), run


def test_a_container_step_with_bash_syntax_runs_in_bash() -> None:
    wrong = []
    for path in sorted(WORKFLOWS.glob("*.y*ml")):
        flow = yaml.safe_load(path.read_text(encoding="utf-8"))
        for name, job in (flow.get("jobs") or {}).items():
            if "container" not in job:
                continue
            for at, step in enumerate(job.get("steps", []), 1):
                shell = step.get("shell") or _shell(job) or _shell(flow) or "sh"
                if BASH_ONLY.search(str(step.get("run", ""))) and not shell.startswith("bash"):
                    wrong.append(f"{path.name}: {name}: {step.get('name') or f'step {at}'}")
    assert not wrong, wrong
