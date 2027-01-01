"""The release session's choice (tools/release/next_tag.py): the next patch tag, never on a
trail-only change, never twice on one commit, never on a commit older than a tagged one; and the
tag workflows its tag push starts: release.yml only on a push, each other one dispatchable on
its tag by hand."""

from __future__ import annotations

import os
import subprocess
import sys
from pathlib import Path
from typing import Any

import pytest
import yaml

ROOT = Path(__file__).resolve().parents[3]
sys.path.insert(0, str(ROOT / "tools" / "release"))

import next_tag as nt  # noqa: E402

WORKFLOWS = ROOT / ".github" / "workflows"


def load(name: str) -> dict[Any, Any]:
    return yaml.safe_load((WORKFLOWS / name).read_text(encoding="utf-8"))


def on(doc: dict[Any, Any]) -> dict[str, Any]:
    # PyYAML reads the bare key `on` as True
    return doc.get("on", doc.get(True)) or {}


# --- the version ------------------------------------------------------------------------------


def test_next_patch_is_the_highest_plus_one() -> None:
    assert nt.next_patch(["v0.3.9", "v0.3.82", "v0.3.10", "v0.2.99"]) == "v0.3.83"


def test_next_patch_counts_no_pre_release() -> None:
    assert nt.next_patch(["v0.3.0-rc.7", "v0.2.4", "v0.3.0-rc.9", "vnext"]) == "v0.2.5"


def test_next_patch_needs_a_tag() -> None:
    with pytest.raises(ValueError):
        nt.next_patch(["v1.0.0-rc.1"])


# --- the trail --------------------------------------------------------------------------------


@pytest.mark.parametrize(
    ("path", "only"),
    [
        ("docs/claude-trail.md", True),
        ("docs/trail/events/0001-x.md", True),
        ("docs/trail/current.md", True),
        ("docs/trailer.md", False),
        ("docs/updates.md", False),
        ("docs/claude-trail.md.bak", False),
        ("api/main.go", False),
    ],
)
def test_trail_only(path: str, only: bool) -> None:
    assert nt.trail_only(path) is only


@pytest.mark.parametrize("workflow", ["ci.yml", "update-rehearsal.yml"])
def test_trail_paths_are_the_workflows_paths_ignore(workflow: str) -> None:
    assert tuple(on(load(workflow))["push"]["paths-ignore"]) == nt.TRAIL_ONLY


def test_trail_paths_are_the_trails_own_trail_only_list() -> None:
    # .trail.toml's [trail_only]: what `trail is-trail-only` (agent-trail) calls trail-only
    import tomllib

    conf = tomllib.loads((ROOT / ".trail.toml").read_text(encoding="utf-8"))
    assert tuple(conf["trail_only"]["paths"]) == nt.TRAIL_ONLY


# --- the decision (a linear main: a <- b <- c <- d) --------------------------------------------

ORDER = ["a", "b", "c", "d"]


def ancestor(x: str, y: str) -> bool:
    return ORDER.index(x) <= ORDER.index(y)


def changes(paths: dict[tuple[str, str], list[str]]):
    return lambda x, y: paths.get((x, y), ["api/main.go"])


def test_the_next_patch_on_a_code_change() -> None:
    d = nt.decide("c", {"v0.3.82": "a", "v0.3.0-rc.1": "a"}, ancestor, changes({}))
    assert (d.tag, d.sha) == ("v0.3.83", "c")


def test_a_trail_only_change_is_not_tagged() -> None:
    trail = {("a", "c"): ["docs/trail/events/0700-x.md", "docs/claude-trail.md"]}
    d = nt.decide("c", {"v0.3.82": "a"}, ancestor, changes(trail))
    assert d.tag == "" and "trail" in d.reason


def test_trail_and_code_is_tagged() -> None:
    mixed = {("a", "c"): ["docs/trail/events/0700-x.md", "web/src/app.ts"]}
    assert nt.decide("c", {"v0.3.82": "a"}, ancestor, changes(mixed)).tag == "v0.3.83"


def test_no_change_is_not_tagged() -> None:
    assert nt.decide("c", {"v0.3.82": "a"}, ancestor, changes({("a", "c"): []})).tag == ""


def test_a_tagged_commit_is_not_tagged_again() -> None:
    d = nt.decide("c", {"v0.3.82": "a", "v0.3.83": "c"}, ancestor, changes({}))
    assert d.tag == "" and "tagged already" in d.reason


def test_an_older_commit_is_not_tagged_after_a_newer_one() -> None:
    d = nt.decide("b", {"v0.3.82": "a", "v0.3.83": "c"}, ancestor, changes({}))
    assert d.tag == "" and "newer" in d.reason


def test_a_newer_pre_release_also_stops_an_older_commit() -> None:
    assert nt.decide("b", {"v0.3.82": "a", "v0.3.83-rc.1": "c"}, ancestor, changes({})).tag == ""


def test_a_commit_without_the_highest_tag_is_not_tagged() -> None:
    def beside(x: str, y: str) -> bool:  # "z" is on a side line: neither has the other
        return x == y or ("z" not in (x, y) and ancestor(x, y))

    d = nt.decide("z", {"v0.3.82": "c"}, beside, changes({}))
    assert d.tag == "" and "does not contain" in d.reason


def test_newest_green_is_main_order() -> None:
    newest_first = list(reversed(ORDER))
    assert nt.newest_green(newest_first, {"b", "c"}) == "c"
    assert nt.newest_green(newest_first, {"x"}) is None


# --- the green commits: main's runs of both workflows -------------------------------------------

SHA_A, SHA_B, SHA_C, SHA_D = ("a" * 40, "b" * 40, "c" * 40, "d" * 40)


def ci_run(sha: str, conclusion: str = "success") -> dict[str, str]:
    return {"headSha": sha, "event": "push", "conclusion": conclusion, "displayTitle": "Merge pull request"}


def main_rehearsal(rehearsed: str, head: str, conclusion: str = "success") -> dict[str, str]:
    # a workflow_run's headSha is main's head when it started: not the commit it rehearsed
    return {"headSha": head, "event": "workflow_run", "conclusion": conclusion, "displayTitle": nt.REHEARSAL_TITLE + rehearsed}


def test_main_rehearsal_counts_for_the_commit_in_its_name_not_its_head_sha() -> None:
    green = nt.green_commits([ci_run(SHA_A), ci_run(SHA_B)], [main_rehearsal(SHA_A, head=SHA_B)])
    assert green == {SHA_A}


def test_a_failed_or_not_run_rehearsal_is_not_green() -> None:
    skipped = {"headSha": SHA_B, "event": "workflow_run", "conclusion": "skipped", "displayTitle": "Update rehearsal not run (CI cancelled)"}
    runs = [main_rehearsal(SHA_A, head=SHA_B, conclusion="failure"), skipped]
    assert nt.green_commits([ci_run(SHA_A), ci_run(SHA_B)], runs) == set()


def test_a_push_rehearsal_counts_for_its_head_sha_and_other_events_never() -> None:
    rehearsals = [
        {"headSha": SHA_A, "event": "push", "displayTitle": "x"},  # main's, before 2026-11-07
        {"headSha": SHA_B, "event": "pull_request", "displayTitle": "x"},
        {"headSha": SHA_C, "event": "schedule", "displayTitle": "x"},
    ]
    ci = [ci_run(SHA_A), ci_run(SHA_B), ci_run(SHA_C), ci_run(SHA_D, "cancelled")]
    assert nt.green_commits(ci, rehearsals + [main_rehearsal(SHA_D, head=SHA_D)]) == {SHA_A}


def test_a_name_that_is_not_a_full_sha_is_no_commit() -> None:
    assert nt.rehearsed_commit({"event": "workflow_run", "headSha": SHA_A, "displayTitle": nt.REHEARSAL_TITLE + SHA_B[:12]}) is None
    assert nt.rehearsed_commit({"event": "workflow_run", "headSha": SHA_A, "displayTitle": nt.REHEARSAL_TITLE + SHA_B + "x"}) is None


def test_the_rehearsal_names_its_main_run_after_the_commit_it_rehearsed() -> None:
    doc = load("update-rehearsal.yml")
    name = doc["run-name"]
    assert f"format('{nt.REHEARSAL_TITLE}{{0}}', github.event.workflow_run.head_sha)" in name
    # and main's run is the one CI's passed push run starts
    trigger = on(doc)["workflow_run"]
    assert trigger == {"workflows": ["CI"], "types": ["completed"], "branches": ["main"]}
    assert load("ci.yml")["name"] == "CI"


# --- the broadcast rehearsal's nightly (story 50.29 §4) -----------------------------------------


def nightly(sha: str, conclusion: str = "success", event: str = "workflow_dispatch", created: str = "", **extra: str) -> dict[str, str]:
    run = {"headSha": sha, "headBranch": "main", "event": event, "status": "completed", "conclusion": conclusion, "createdAt": created}
    run["displayTitle"] = nt.BROADCAST_NIGHTLY_TITLE + sha if event != "schedule" else "Broadcast rehearsal"
    return {**run, **extra}


def test_the_broadcast_code_is_the_rehearsals_pull_request_paths() -> None:
    assert tuple(on(load("broadcast-rehearsal.yml"))["pull_request"]["paths"]) == nt.BROADCAST_CODE


def test_the_broadcast_rehearsal_names_a_nightly_run_after_its_commit() -> None:
    doc = load("broadcast-rehearsal.yml")
    name = doc["run-name"]
    assert f"format('{nt.BROADCAST_NIGHTLY_TITLE}{{0}}', github.sha)" in name
    assert "github.event_name == 'schedule'" in name and "inputs.set == 'nightly'" in name
    # the run-name's nightly is the set the jobs run
    assert "github.event_name == 'schedule' && 'nightly'" in doc["env"]["SET"]
    assert "schedule" in on(doc)


def test_nightly_runs_are_the_nightly_set_on_main_only() -> None:
    runs = [
        nightly(SHA_A, event="schedule"),  # a scheduled run before the run-name: its headSha
        nightly(SHA_B),  # a hand run with set: nightly
        {"headSha": SHA_C, "headBranch": "main", "event": "push", "status": "completed", "conclusion": "success", "displayTitle": "Broadcast rehearsal"},
        {"headSha": SHA_C, "headBranch": "feat/x", "event": "pull_request", "status": "completed", "conclusion": "success", "displayTitle": "Broadcast rehearsal"},
        nightly(SHA_D, headBranch="feat/x"),  # a nightly-set hand run on another branch
        # a pull request's run (a fork's branch called main) can name itself anything
        nightly(SHA_C, event="pull_request"),
        nightly(SHA_C, event="push"),
        # a hand run whose name is not its own commit
        {**nightly(SHA_D), "displayTitle": nt.BROADCAST_NIGHTLY_TITLE + SHA_C},
    ]
    assert [c for c, _ in nt.nightly_results(runs)] == [SHA_A, SHA_B]


def test_nightly_results_skip_runs_with_no_result_and_sort_newest_first() -> None:
    runs = [
        nightly(SHA_A, "failure", created="2026-11-12T03:17:00Z"),
        nightly(SHA_B, "success", created="2026-11-14T03:17:00Z"),
        nightly(SHA_C, "cancelled", created="2026-11-15T03:17:00Z"),
        {**nightly(SHA_D, created="2026-11-16T03:17:00Z"), "status": "in_progress", "conclusion": ""},
        nightly(SHA_D, "timed_out", created="2026-11-13T03:17:00Z"),
    ]
    assert nt.nightly_results(runs) == [(SHA_B, True), (SHA_D, False), (SHA_A, False)]


# a linear main a <- b <- c <- d; the broadcast code changed in c (b and a share theirs)
CODE = {"a": "edge-1", "b": "edge-1", "c": "edge-2", "d": "edge-2"}


def verdict(sha: str, nightlies: list[tuple[str, bool]]) -> str | None:
    return nt.broadcast_verdict(sha, nightlies, CODE.get)


def test_eligible_on_a_green_nightly_of_its_own_commit() -> None:
    assert verdict("d", [("d", True)]) is None


def test_eligible_when_its_broadcast_code_has_not_changed_since_a_green_nightly() -> None:
    assert verdict("d", [("c", True)]) is None  # d changed no broadcast file since c
    assert verdict("b", [("d", True), ("a", True)]) is None  # a newer nightly on other code is not b's


def test_not_eligible_when_the_newest_nightly_on_its_code_failed() -> None:
    why = verdict("d", [("d", False), ("c", True)])
    assert why is not None and "failed" in why


def test_not_eligible_without_a_nightly_on_its_code() -> None:
    why = verdict("c", [("b", True), ("a", True)])  # c changed the broadcast code: no nightly since
    assert why is not None and "no broadcast rehearsal nightly" in why
    assert verdict("c", []) is not None


def test_not_eligible_when_its_code_is_not_in_the_checkout() -> None:
    assert verdict("z", [("z", True)]) is not None


def test_the_newest_eligible_commit_when_the_newest_green_one_is_not() -> None:
    newest_first = list(reversed(ORDER))
    nightlies = [("d", False), ("b", True)]  # d's code (c's too) failed its nightly; a and b's passed
    sha, passed_over = nt.newest_eligible(newest_first, {"a", "b", "c", "d"}, lambda c: verdict(c, nightlies))
    assert sha == "b"
    assert len(passed_over) == 2 and all("failed" in w for w in passed_over)


def test_everything_green_chooses_the_newest() -> None:
    newest_first = list(reversed(ORDER))
    sha, passed_over = nt.newest_eligible(newest_first, {"a", "b", "c", "d"}, lambda c: verdict(c, [("d", True)]))
    assert (sha, passed_over) == ("d", [])


def test_no_eligible_commit() -> None:
    newest_first = list(reversed(ORDER))
    sha, passed_over = nt.newest_eligible(newest_first, {"c", "d"}, lambda c: verdict(c, []))
    assert sha is None and len(passed_over) == 2


# --- against a real repository ----------------------------------------------------------------


def run(cwd: Path, *args: str) -> str:
    env = {
        **os.environ,
        "GIT_AUTHOR_NAME": "t",
        "GIT_AUTHOR_EMAIL": "t@example.com",
        "GIT_COMMITTER_NAME": "t",
        "GIT_COMMITTER_EMAIL": "t@example.com",
        "GIT_CONFIG_GLOBAL": os.devnull,
        "GIT_CONFIG_NOSYSTEM": "1",
    }
    return subprocess.run(["git", *args], cwd=cwd, env=env, check=True, capture_output=True, text=True).stdout.strip()


def commit(repo: Path, path: str) -> str:
    f = repo / path
    f.parent.mkdir(parents=True, exist_ok=True)
    f.write_text(f.read_text() + "x\n" if f.exists() else "x\n")
    run(repo, "add", "-A")
    run(repo, "commit", "-q", "-m", path)
    return run(repo, "rev-parse", "HEAD")


def choose(
    repo: Path,
    green: list[str],
    monkeypatch: pytest.MonkeyPatch,
    capsys: pytest.CaptureFixture[str],
    nightlies: list[dict[str, str]] | None = None,
    cve_runs: list[dict[str, str]] | None = None,
) -> dict[str, str]:
    import json

    (repo / ".green").write_text("\n".join(green) + "\n")
    # by default a green nightly on every green commit: these cases are about the other rules
    runs = [nightly(c) for c in green] if nightlies is None else nightlies
    (repo / ".bc.json").write_text(json.dumps(runs))
    (repo / ".cve.json").write_text(json.dumps([] if cve_runs is None else cve_runs))
    monkeypatch.chdir(repo)
    assert (
        nt.main(
            [
                "--green",
                str(repo / ".green"),
                "--broadcast-runs",
                str(repo / ".bc.json"),
                "--cve-runs",
                str(repo / ".cve.json"),
                "--main",
                "HEAD",
            ]
        )
        == 0
    )
    return dict(line.split("=", 1) for line in capsys.readouterr().out.splitlines())


def test_in_a_repository(tmp_path: Path, monkeypatch: pytest.MonkeyPatch, capsys: pytest.CaptureFixture[str]) -> None:
    repo = tmp_path / "r"
    repo.mkdir()
    run(repo, "init", "-q", "-b", "main")
    a = commit(repo, "api/main.go")
    run(repo, "tag", "-a", "v0.3.82", "-m", "v0.3.82", a)
    run(repo, "tag", "v0.3.0", a)  # a lightweight tag counts too
    t = commit(repo, "docs/trail/events/0001-x.md")
    assert choose(repo, [t], monkeypatch, capsys)["tag"] == ""

    c = commit(repo, "web/app.ts")
    out = choose(repo, [a, t, c], monkeypatch, capsys)
    assert (out["tag"], out["sha"]) == ("v0.3.83", c)

    run(repo, "tag", "-a", "v0.3.83", "-m", "v0.3.83", c)
    assert choose(repo, [c], monkeypatch, capsys)["tag"] == ""
    assert choose(repo, [], monkeypatch, capsys)["tag"] == ""


def test_in_a_repository_the_broadcast_rehearsal_gates_the_tag(
    tmp_path: Path, monkeypatch: pytest.MonkeyPatch, capsys: pytest.CaptureFixture[str]
) -> None:
    repo = tmp_path / "r"
    repo.mkdir()
    run(repo, "init", "-q", "-b", "main")
    a = commit(repo, "api/main.go")
    run(repo, "tag", "-a", "v0.3.82", "-m", "v0.3.82", a)
    b = commit(repo, "web/packages/broadcast-edge/src/index.ts")  # the nightly ran here
    c = commit(repo, "web/app.ts")  # no broadcast file changed since b
    d = commit(repo, "streaming/internal/broadcast/up.go")  # a broadcast change, no nightly since

    # everything green: d has no nightly on its code, so c (b's code, green nightly) is tagged
    out = choose(repo, [b, c, d], monkeypatch, capsys, nightlies=[nightly(b)])
    assert (out["tag"], out["sha"]) == ("v0.3.83", c)
    assert "passed over" in out["reason"] and d in out["reason"]

    # a green nightly on d: d is tagged
    out = choose(repo, [b, c, d], monkeypatch, capsys, nightlies=[nightly(d, created="2"), nightly(b, created="1")])
    assert (out["tag"], out["sha"]) == ("v0.3.83", d)

    # the newest nightly on b's code failed: neither b nor c is eligible
    red = [nightly(b, "failure", created="2"), nightly(b, created="1")]
    out = choose(repo, [b, c], monkeypatch, capsys, nightlies=red)
    assert (out["tag"], out["sha"]) == ("", "")
    assert "failed" in out["reason"]

    # no nightly at all: nothing is tagged (fail closed)
    assert choose(repo, [b, c, d], monkeypatch, capsys, nightlies=[])["tag"] == ""


# --- the plugin store's package rules -----------------------------------------------------------


def test_the_store_rules_are_all_the_files_its_module_embeds() -> None:
    import re

    crates = ROOT / "plugind" / "crates"
    # the crates in the module: storewasm's own, and those it takes by path, and theirs
    seen: set[str] = set()
    todo = ["storewasm"]
    while todo:
        c = todo.pop()
        if c not in seen:
            seen.add(c)
            todo += re.findall(r'path = "\.\./([\w-]+)"', (crates / c / "Cargo.toml").read_text(encoding="utf-8"))
    embedded: set[str] = set()
    for c in seen:
        assert f"plugind/crates/{c}/src/**" in nt.STORE_RULES
        for f in (crates / c / "src").rglob("*.rs"):
            for m in re.findall(r'include_(?:str|bytes)!\(\s*"([^"]+)"', f.read_text(encoding="utf-8")):
                embedded.add(str((f.parent / m).resolve().relative_to(ROOT.resolve())))
    assert embedded and embedded == {p for p in nt.STORE_RULES if p.startswith("shared/")}
    for p in nt.STORE_RULES:
        assert (ROOT / p.removesuffix("/**")).exists(), p


@pytest.mark.parametrize(
    ("newest", "before", "live", "blocked"),
    [
        ("same", "same", False, None),  # whichever of the two serves, it has the rules
        ("same", "old", True, None),
        ("same", "old", False, "is not deployed"),  # deploying, or failed and rolled back
        ("old", "same", True, "would refuse its plugins"),
        ("same", None, False, "is not deployed"),  # the first tag
    ],
)
def test_store_verdict(newest: str, before: str | None, live: bool, blocked: str | None) -> None:
    rules = {"sha": "same", "store-v0.1.2": newest, "store-v0.1.1": before}
    tags = ["store-v0.1.2"] + (["store-v0.1.1"] if before else [])
    why = nt.store_verdict("sha", tags, rules.get, lambda _t: live)
    assert (why is None) if blocked is None else (why is not None and blocked in why)


def test_store_verdict_fails_closed_and_needs_a_store() -> None:
    def unreadable(_tag: str) -> bool:
        raise nt.FetchError("gh is out")

    assert nt.store_verdict("sha", [], lambda _r: "x", unreadable) is None
    rules = {"sha": "x", "store-v0.1.1": "x"}.get
    assert "gh is out" in (nt.store_verdict("sha", ["store-v0.1.1"], rules, unreadable) or "")
    assert "could not be read" in (nt.store_verdict("other", ["store-v0.1.1"], rules, unreadable) or "")


def test_in_a_repository_the_store_gets_new_package_rules_first(
    tmp_path: Path, monkeypatch: pytest.MonkeyPatch, capsys: pytest.CaptureFixture[str]
) -> None:
    repo = tmp_path / "r"
    repo.mkdir()
    run(repo, "init", "-q", "-b", "main")
    a = commit(repo, "shared/plugins/manifest.schema.json")
    run(repo, "tag", "v0.3.82", a)
    run(repo, "tag", "store-v0.1.9", a)
    b = commit(repo, "web/app.ts")
    c = commit(repo, "shared/plugins/manifest.schema.json")
    live: list[str] = []
    monkeypatch.setattr(nt, "store_deployed", lambda tag, run: tag in live)

    out = choose(repo, [b, c], monkeypatch, capsys)  # the store has b's rules (its first tag, live or not)
    assert out["tag"] == "" and "store-v tag first" in out["reason"]
    live.append("store-v0.1.9")
    assert choose(repo, [b, c], monkeypatch, capsys)["sha"] == b

    run(repo, "tag", "-a", "store-v0.1.10", "-m", "x", c)  # an annotated tag, newer than .9
    assert "is not deployed" in choose(repo, [c], monkeypatch, capsys)["reason"]
    live.append("store-v0.1.10")
    assert choose(repo, [b, c], monkeypatch, capsys)["sha"] == c


def test_store_deployed_reads_the_tags_own_passed_run() -> None:
    import json

    def answer(*runs: tuple[str, str, str], code: int = 0) -> nt.Runner:
        got = [dict(zip(("headBranch", "status", "conclusion"), r, strict=True)) for r in runs]
        return lambda cmd: subprocess.CompletedProcess(cmd, code, json.dumps(got), "")

    t = "store-v0.1.9"
    assert nt.store_deployed(t, answer((t, "completed", "failure"), (t, "completed", "success")))
    assert not nt.store_deployed(t, answer((t, "in_progress", ""), ("store-v0.1.8", "completed", "success")))
    with pytest.raises(nt.FetchError):
        nt.store_deployed(t, answer(code=1))


# --- without --broadcast-runs: the runs fetched with gh ------------------------------------------


def broadcast_repo(tmp_path: Path) -> tuple[Path, str, str]:
    repo = tmp_path / "r"
    repo.mkdir()
    run(repo, "init", "-q", "-b", "main")
    a = commit(repo, "api/main.go")
    run(repo, "tag", "-a", "v0.3.82", "-m", "v0.3.82", a)
    b = commit(repo, "web/packages/broadcast-edge/src/index.ts")
    (repo / ".green").write_text(b + "\n")
    return repo, a, b


def outcome(capsys: pytest.CaptureFixture[str]) -> dict[str, str]:
    return dict(line.split("=", 1) for line in capsys.readouterr().out.splitlines())


def fake_gh(tmp_path: Path, monkeypatch: pytest.MonkeyPatch, script: str) -> Path:
    bin_dir = tmp_path / "bin"
    bin_dir.mkdir()
    gh = bin_dir / "gh"
    gh.write_text("#!/bin/sh\n" + script)
    gh.chmod(0o755)
    monkeypatch.setenv("PATH", f"{bin_dir}{os.pathsep}{os.environ['PATH']}")
    return bin_dir


def cve_nightly(sha: str, conclusion: str = "success", event: str = "schedule", created: str = "", **extra: str) -> dict[str, str]:
    return {"headSha": sha, "headBranch": "main", "event": event, "status": "completed", "conclusion": conclusion, "createdAt": created, **extra}


def test_in_a_repository_the_nightly_cve_gate_blocks_unchanged_main(
    tmp_path: Path, monkeypatch: pytest.MonkeyPatch, capsys: pytest.CaptureFixture[str]
) -> None:
    import json

    repo = tmp_path / "r"
    repo.mkdir()
    run(repo, "init", "-q", "-b", "main")
    a = commit(repo, "api/main.go")
    run(repo, "tag", "-a", "v0.3.82", "-m", "v0.3.82", a)
    b = commit(repo, "web/app.ts")
    t = commit(repo, "docs/trail/events/0001-x.md")

    # no nightly CVE run yet: b is eligible (its CI push run already passed cve-gate)
    assert choose(repo, [b], monkeypatch, capsys, cve_runs=[])["tag"] == "v0.3.83"

    # a failed nightly CVE run on b blocks b
    out = choose(repo, [b], monkeypatch, capsys, cve_runs=[cve_nightly(b, "failure", created="2026-11-26T04:23:00Z")])
    assert (out["tag"], out["sha"]) == ("", "")
    assert "nightly CVE gate" in out["reason"] and "failed" in out["reason"]

    # a failed nightly CVE run on trail-only commit t above b also blocks b
    out = choose(repo, [b], monkeypatch, capsys, cve_runs=[cve_nightly(t, "failure", created="2026-11-26T04:23:00Z")])
    assert (out["tag"], out["sha"]) == ("", "")
    assert t in out["reason"]

    # a newer green workflow_dispatch overrides an older failure
    out = choose(
        repo,
        [b],
        monkeypatch,
        capsys,
        cve_runs=[
            cve_nightly(b, "success", event="workflow_dispatch", created="2026-11-26T06:00:00Z"),
            cve_nightly(b, "failure", event="schedule", created="2026-11-26T04:23:00Z"),
        ],
    )
    assert (out["tag"], out["sha"]) == ("v0.3.83", b)

    # a failed nightly on an older code commit (a) does not block newer code commit (b)
    out = choose(repo, [b], monkeypatch, capsys, cve_runs=[cve_nightly(a, "failure", created="2026-11-25T04:23:00Z")])
    assert (out["tag"], out["sha"]) == ("v0.3.83", b)

    # >20 intervening cancelled runs do not hide a failed nightly
    intervening = [cve_nightly(b, "cancelled", created=f"2026-11-26T05:{i:02d}:00Z") for i in range(1, 26)]
    out = choose(repo, [b], monkeypatch, capsys, cve_runs=[*intervening, cve_nightly(b, "failure", created="2026-11-26T04:23:00Z")])
    assert (out["tag"], out["sha"]) == ("", "") and "nightly CVE gate" in out["reason"]

    # two untagged green commits (b <- c): when the newer commit c fails the nightly CVE gate,
    # next_tag.py must NOT fall back and tag the older commit b (which ships the same deps)
    c = commit(repo, "web/other.ts")
    out = choose(repo, [b, c], monkeypatch, capsys, cve_runs=[cve_nightly(c, "failure", created="2026-11-26T04:23:00Z")])
    assert (out["tag"], out["sha"]) == ("", "")
    assert "cannot fall back" in out["reason"] and c in out["reason"]

    # --check-cve mode (shared with tag-guard.sh) gives the exact same verdict
    (repo / ".cve-fail.json").write_text(json.dumps([cve_nightly(c, "failure", created="2026-11-26T04:23:00Z")]))
    monkeypatch.chdir(repo)
    assert nt.main(["--check-cve", c, "--cve-runs", str(repo / ".cve-fail.json")]) == 1
    assert nt.main(["--check-cve", b, "--cve-runs", str(repo / ".cve-fail.json")]) == 1
    assert "cannot fall back" in capsys.readouterr().err
    (repo / ".cve-ok.json").write_text(json.dumps([cve_nightly(c, "success", created="2026-11-26T06:00:00Z")]))
    assert nt.main(["--check-cve", c, "--cve-runs", str(repo / ".cve-ok.json")]) == 0

    # A full CVE_LIMIT window of cancelled runs on c (never reaching an earlier commit) must
    # fail closed rather than silently permitting a tag
    full_cancelled = [
        cve_nightly(c, "cancelled", event="schedule", created=f"2026-11-26T05:{i // 60:02d}:{i % 60:02d}Z")
        for i in range(nt.CVE_LIMIT)
    ]
    out = choose(repo, [c], monkeypatch, capsys, cve_runs=full_cancelled)
    assert (out["tag"], out["sha"]) == ("", "")
    assert "truncated" in out["reason"] and "schedule" in out["reason"]
    (repo / ".cve-trunc.json").write_text(json.dumps(full_cancelled))
    monkeypatch.chdir(repo)
    assert nt.main(["--check-cve", c, "--cve-runs", str(repo / ".cve-trunc.json")]) == 1
    assert "truncated" in capsys.readouterr().err

    # An older passing workflow_dispatch before the truncated schedule window cannot clear c,
    # whereas a passing dispatch AFTER the oldest run in the truncated window clears c
    older_pass = [*full_cancelled, cve_nightly(c, "success", event="workflow_dispatch", created="2026-11-26T04:00:00Z")]
    assert choose(repo, [c], monkeypatch, capsys, cve_runs=older_pass)["tag"] == ""
    newer_pass = [cve_nightly(c, "success", event="workflow_dispatch", created="2026-11-26T06:00:00Z"), *full_cancelled]
    assert choose(repo, [c], monkeypatch, capsys, cve_runs=newer_pass)["tag"] == "v0.3.83"

    # A full CVE_LIMIT window of historical runs that reaches a strict ancestor (a, before c)
    # does NOT block fresh commit c (normal steady state after 100+ nightly runs)
    historical_full = [
        cve_nightly(a, "success", event="schedule", created=f"2026-11-20T04:{i // 60:02d}:{i % 60:02d}Z")
        for i in range(nt.CVE_LIMIT)
    ]
    assert choose(repo, [c], monkeypatch, capsys, cve_runs=historical_full)["tag"] == "v0.3.83"

    # Revert regression: A (failed nightly, pushed out of window) -> B (different tree, 100
    # cancelled runs filling the window) -> C (reverts B, restoring A's non-trail tree).
    # Seeing strict ancestor B in the truncated window must NOT clear C!
    rev_repo = tmp_path / "revert"
    rev_repo.mkdir()
    run(rev_repo, "init", "-q", "-b", "main")
    r_base = commit(rev_repo, "api/main.go")
    run(rev_repo, "tag", "-a", "v0.3.82", "-m", "v0.3.82", r_base)
    r_a = commit(rev_repo, "web/app.ts")  # A: vulnerable tree (its failure fell off the 100-run window)
    r_b = commit(rev_repo, "web/other.ts")  # B: different tree with 100 cancelled runs
    (rev_repo / "web/other.ts").unlink()
    run(rev_repo, "add", "-A")
    run(rev_repo, "commit", "-q", "-m", "revert B")
    r_c = run(rev_repo, "rev-parse", "HEAD")  # C: reverts B, identical non-trail tree to A
    b_cancelled = [
        cve_nightly(r_b, "cancelled", event="schedule", created=f"2026-11-26T05:{i // 60:02d}:{i % 60:02d}Z")
        for i in range(nt.CVE_LIMIT)
    ]
    out = choose(rev_repo, [r_c], monkeypatch, capsys, cve_runs=b_cancelled)
    assert (out["tag"], out["sha"]) == ("", "")
    assert "truncated" in out["reason"] and "schedule" in out["reason"]
    (rev_repo / ".cve-revert.json").write_text(json.dumps(b_cancelled))
    monkeypatch.chdir(rev_repo)
    assert nt.git_earliest_same_non_trail(r_c) == r_a
    assert nt.main(["--check-cve", r_c, "--cve-runs", str(rev_repo / ".cve-revert.json")]) == 1
    assert "truncated" in capsys.readouterr().err

    # Shallow-clone regression: `git clone --depth=2` hides A beyond the shallow graft while
    # keeping B -> C. `git_earliest_same_non_trail` must return None (fail closed) so C is
    # still refused as truncated rather than cleared on seeing strict ancestor B.
    shallow_repo = tmp_path / "revert-shallow"
    subprocess.run(
        ["git", "clone", "-q", "--depth=2", f"file://{rev_repo}", str(shallow_repo)],
        check=True,
    )
    (shallow_repo / ".cve-revert.json").write_text(json.dumps(b_cancelled))
    monkeypatch.chdir(shallow_repo)
    assert nt.git_earliest_same_non_trail(r_c) is None
    assert nt.main(["--check-cve", r_c, "--cve-runs", str(shallow_repo / ".cve-revert.json")]) == 1
    assert "truncated" in capsys.readouterr().err


def test_the_runs_are_fetched_with_gh_when_no_file_is_given(
    tmp_path: Path, monkeypatch: pytest.MonkeyPatch, capsys: pytest.CaptureFixture[str]
) -> None:
    import json

    repo, _, b = broadcast_repo(tmp_path)
    (tmp_path / "schedule.json").write_text(json.dumps([nightly(b, event="schedule")]))
    calls = tmp_path / "calls"
    # the fake gh answers broadcast schedule with b's green nightly, everything else with []
    fake_gh(
        tmp_path,
        monkeypatch,
        f'echo "$@" >> "{calls}"\n'
        f'case "$*" in *"broadcast-rehearsal.yml"*"--event schedule"*) cat "{tmp_path / "schedule.json"}";; *) echo "[]";; esac\n',
    )
    monkeypatch.chdir(repo)
    assert nt.main(["--green", ".green", "--main", "HEAD"]) == 0
    out = outcome(capsys)
    assert (out["tag"], out["sha"]) == ("v0.3.83", b)
    asked = calls.read_text().splitlines()
    assert len(asked) == 4
    for line, event in zip(asked[:2], nt.BROADCAST_EVENTS, strict=True):
        assert "run list --workflow broadcast-rehearsal.yml --branch main" in line
        assert f"--event {event}" in line and f"--json {nt.BROADCAST_FIELDS}" in line
    for line, event in zip(asked[2:], nt.CVE_EVENTS, strict=True):
        assert f"run list --workflow {nt.CVE_WORKFLOW} --branch main" in line
        assert f"--event {event}" in line and f"--json {nt.CVE_FIELDS}" in line


def test_the_fetch_counts_a_red_nightly(tmp_path: Path, monkeypatch: pytest.MonkeyPatch, capsys: pytest.CaptureFixture[str]) -> None:
    import json

    repo, _, b = broadcast_repo(tmp_path)
    red = json.dumps([nightly(b, "failure", event="schedule")])

    def runner(cmd: list[str]) -> subprocess.CompletedProcess[str]:
        assert cmd[:3] == ["gh", "run", "list"]
        return subprocess.CompletedProcess(cmd, 0, red if "broadcast-rehearsal.yml" in cmd and "schedule" in cmd else "[]", "")

    monkeypatch.chdir(repo)
    assert nt.main(["--green", ".green", "--main", "HEAD"], run=runner) == 0
    out = outcome(capsys)
    assert out["tag"] == "" and "failed" in out["reason"]


def test_a_failed_cve_fetch_gives_no_tag(tmp_path: Path, monkeypatch: pytest.MonkeyPatch, capsys: pytest.CaptureFixture[str]) -> None:
    import json

    repo, _, b = broadcast_repo(tmp_path)
    bc_ok = json.dumps([nightly(b, event="schedule")])

    def runner(cmd: list[str]) -> subprocess.CompletedProcess[str]:
        if nt.CVE_WORKFLOW in cmd:
            return subprocess.CompletedProcess(cmd, 1, "", "HTTP 500\n")
        return subprocess.CompletedProcess(cmd, 0, bc_ok if "schedule" in cmd else "[]", "")

    monkeypatch.chdir(repo)
    assert nt.main(["--green", ".green", "--main", "HEAD"], run=runner) == 0
    out = outcome(capsys)
    assert (out["tag"], out["sha"]) == ("", "")
    assert "nightly CVE gate's runs could not be read" in out["reason"]


@pytest.mark.parametrize(
    ("result", "why"),
    [
        (subprocess.CompletedProcess([], 1, "", "HTTP 401: Bad credentials\n"), "exit 1: HTTP 401"),
        (subprocess.CompletedProcess([], 0, "not json", ""), "no JSON"),
        (subprocess.CompletedProcess([], 0, '{"runs": []}', ""), "not a list"),
        (FileNotFoundError(2, "No such file or directory: 'gh'"), "could not run"),
        (subprocess.TimeoutExpired(["gh"], 120), "could not run"),
    ],
)
def test_a_failed_fetch_gives_no_tag(
    result: object, why: str, tmp_path: Path, monkeypatch: pytest.MonkeyPatch, capsys: pytest.CaptureFixture[str]
) -> None:
    repo, _, _ = broadcast_repo(tmp_path)

    def runner(cmd: list[str]) -> subprocess.CompletedProcess[str]:
        if isinstance(result, BaseException):
            raise result
        assert isinstance(result, subprocess.CompletedProcess)
        return result

    monkeypatch.chdir(repo)
    assert nt.main(["--green", ".green", "--main", "HEAD"], run=runner) == 0
    out = outcome(capsys)
    assert (out["tag"], out["sha"]) == ("", "")
    assert "broadcast rehearsal's runs could not be read" in out["reason"] and why in out["reason"]


def test_no_gh_on_path_gives_no_tag(tmp_path: Path, monkeypatch: pytest.MonkeyPatch, capsys: pytest.CaptureFixture[str]) -> None:
    repo, _, _ = broadcast_repo(tmp_path)
    git_dir = Path(subprocess.run(["sh", "-c", "command -v git"], capture_output=True, text=True, check=True).stdout.strip()).parent
    empty = tmp_path / "nogh"
    empty.mkdir()
    (empty / "git").symlink_to(git_dir / "git")  # git only: no gh
    monkeypatch.setenv("PATH", str(empty))
    monkeypatch.chdir(repo)
    assert nt.main(["--green", ".green", "--main", "HEAD"]) == 0
    out = outcome(capsys)
    assert out["tag"] == "" and "could not run" in out["reason"]


def test_a_failing_gh_on_path_gives_no_tag(tmp_path: Path, monkeypatch: pytest.MonkeyPatch, capsys: pytest.CaptureFixture[str]) -> None:
    repo, _, _ = broadcast_repo(tmp_path)
    fake_gh(tmp_path, monkeypatch, 'echo "gh: not logged in" >&2\nexit 4\n')
    monkeypatch.chdir(repo)
    assert nt.main(["--green", ".green", "--main", "HEAD"]) == 0
    out = outcome(capsys)
    assert out["tag"] == "" and "exit 4: gh: not logged in" in out["reason"]


def test_an_unreadable_runs_file_gives_no_tag(tmp_path: Path, monkeypatch: pytest.MonkeyPatch, capsys: pytest.CaptureFixture[str]) -> None:
    repo, _, _ = broadcast_repo(tmp_path)
    (repo / ".bc.json").write_text("{")
    monkeypatch.chdir(repo)
    assert nt.main(["--green", ".green", "--broadcast-runs", ".bc.json", "--main", "HEAD"]) == 0
    assert outcome(capsys)["tag"] == ""


def test_in_a_repository_from_both_run_lists(tmp_path: Path, monkeypatch: pytest.MonkeyPatch, capsys: pytest.CaptureFixture[str]) -> None:
    import json

    repo = tmp_path / "r"
    repo.mkdir()
    run(repo, "init", "-q", "-b", "main")
    a = commit(repo, "api/main.go")
    run(repo, "tag", "-a", "v0.3.82", "-m", "v0.3.82", a)
    b = commit(repo, "web/app.ts")
    c = commit(repo, "web/app.ts")
    # CI passed on b and c; the rehearsal CI's run on b started (its headSha: c, main's head) passed
    (repo / ".ci.json").write_text(json.dumps([ci_run(c), ci_run(b)]))
    (repo / ".rh.json").write_text(json.dumps([main_rehearsal(b, head=c)]))
    (repo / ".bc.json").write_text(json.dumps([nightly(c, event="schedule")]))
    (repo / ".cve.json").write_text("[]")
    monkeypatch.chdir(repo)
    assert nt.main(["--ci-runs", ".ci.json", "--rehearsal-runs", ".rh.json", "--broadcast-runs", ".bc.json", "--cve-runs", ".cve.json", "--main", "HEAD"]) == 0
    out = dict(line.split("=", 1) for line in capsys.readouterr().out.splitlines())
    assert (out["tag"], out["sha"]) == ("v0.3.83", b)
    with pytest.raises(SystemExit):
        nt.main(["--ci-runs", ".ci.json", "--broadcast-runs", ".bc.json", "--cve-runs", ".cve.json", "--main", "HEAD"])


# --- the workflows its tag push starts -----------------------------------------------------------


def tag_workflows() -> set[str]:
    out = set()
    for f in sorted(WORKFLOWS.glob("*.yml")):
        push = on(load(f.name)).get("push")
        if isinstance(push, dict) and push.get("tags"):
            out.add(f.name)
    return out


def test_release_is_never_dispatched() -> None:
    # shared/go/releaseverify pins BuildTrigger "push" (identity.go): homes refuse anything else,
    # so release.yml runs only from the release session's tag push
    assert "release.yml" in tag_workflows()
    assert "workflow_dispatch" not in on(load("release.yml"))
    identity = (ROOT / "shared/go/releaseverify/identity.go").read_text()
    assert 'BuildTrigger = "push"' in identity


@pytest.mark.parametrize("workflow", sorted(tag_workflows() - {"release.yml"}))
def test_each_other_tag_workflow_takes_a_tag_by_hand(workflow: str) -> None:
    inputs = (on(load(workflow)).get("workflow_dispatch") or {}).get("inputs") or {}
    assert "tag" in inputs, f"{workflow}: workflow_dispatch needs a `tag` input (a tag's run by hand)"


def test_the_guard_checks_a_dispatched_runs_tag() -> None:
    steps = load("_tag-guard.yml")["jobs"]["guard"]["steps"]
    assert "workflow_dispatch" in steps[0].get("if", ""), "the guard's first step checks a dispatched run's ref"
