#!/usr/bin/env python3
"""Which commit the release session tags, and with which tag.

The release session (a scheduled agent session, not a workflow: docs/updates.md, "How a release
is made") runs this. It hands this script main's green runs of both workflows, as `gh run list
--json headSha,event,displayTitle` writes them (`--ci-runs FILE --rehearsal-runs FILE`), or the
commits both passed on (`--green FILE`, one SHA a line), with broadcast-rehearsal.yml's runs
(`--broadcast-runs FILE`; without it, it fetches them itself with gh: fetch_broadcast_runs),
and it prints (key=value lines, as for
$GITHUB_OUTPUT):

    tag=vX.Y.Z      the next patch tag ('' when nothing is tagged)
    sha=<commit>    the commit it goes on
    reason=<text>   why nothing is tagged (or what is)

A commit is green when a ci.yml push run passed on it and an update-rehearsal.yml run of main
passed on it. Since 2026-11-07 main's rehearsal is a workflow_run started by CI's green push
run, and such a run's headSha is main's head when it started, not the commit it rehearsed: it
is named "Update rehearsal of <sha>" (REHEARSAL_TITLE), and that sha is its commit. A rehearsal
push run (main's before 2026-11-07) counts for its headSha.

A green commit is tag-eligible only when:
  - the broadcast rehearsal's nightly passed on its broadcast code (story 50.29 §4,
    broadcast_verdict; the runs from `--broadcast-runs FILE`, or fetched with gh:
    fetch_broadcast_runs, no tag when that fails): among the nightly runs of
    broadcast-rehearsal.yml on a commit whose broadcast code (BROADCAST_CODE, the workflow's
    pull-request paths) is the same as this commit's, the newest one that finished passed. A
    commit with no such run is not eligible (fail closed); one whose broadcast code has not
    changed since a green nightly is.
  - the newest finished nightly CVE gate run (cve-gate-nightly.yml, story 23.7 follow-up
    #1472; `--cve-runs FILE`, or fetched with gh: fetch_cve_runs, no tag when that fails) on
    this commit — or on a main commit that differs from it only in trail files — did not fail.
    A newly merged commit with no nightly CVE gate run yet stays eligible because its CI push
    run already passed `cve-gate`; if a later nightly fails on an unchanged main, the commit is
    held back until main fixes or suppresses the advisory.
  - the plugin store serves this commit's package rules (STORE_RULES, store_verdict): each
    release submits Maktaba's plugins to the store, which refuses for good a version its older
    rules do not know (v0.3.214's tv.maktaba.tinyasr and tv.maktaba.transcription). The store
    deploys on a store-v tag, so that tag comes first. A repository with no such tag has no store.

The commit is the newest green and eligible one on main (first-parent order: main's own
commits, newest first). It is tagged only when:
  - it has no v* tag of its own (a session, or another run, tagged it already);
  - no newer commit has a v* tag (an older commit is never tagged after a newer one: a tag
    below a released one would be refused by the tag guard, and would skip nothing anyway);
  - it contains the highest vX.Y.Z tag's commit (the guard's history rule);
  - its change since that tag is not only the Claude trail (the paths ci.yml and
    update-rehearsal.yml ignore on a push: such a commit is no release).
The tag is the highest vX.Y.Z (pre-releases are not counted) plus one patch.

Run from a checkout with main and the tags fetched (`--main REF`, default origin/main).
"""

from __future__ import annotations

import argparse
import functools
import json
import re
import subprocess
import sys
from collections.abc import Callable, Iterable, Mapping, Sequence
from dataclasses import dataclass
from typing import Any

# The paths a push to main may change without a CI run or a rehearsal: ci.yml's and
# update-rehearsal.yml's push paths-ignore and .trail.toml's [trail_only] paths, which `trail
# is-trail-only` (agent-trail) reads (tools/ci/tests/test_next_tag.py keeps the four the same).
TRAIL_ONLY: tuple[str, ...] = ("docs/claude-trail.md", "docs/trail/**")

STABLE = re.compile(r"^v(\d+)\.(\d+)\.(\d+)$")

# update-rehearsal.yml's run-name for main's run: the commit it rehearsed (a workflow_run's own
# headSha is main's head when it started). test_next_tag.py keeps the workflow's the same.
REHEARSAL_TITLE = "Update rehearsal of "
_TITLED = re.compile("^" + re.escape(REHEARSAL_TITLE) + r"([0-9a-f]{40})$")


# broadcast-rehearsal.yml's pull-request paths: the broadcast code a nightly run rehearses
# (test_next_tag.py keeps the two the same). A trailing /** is the folder and everything in it.
BROADCAST_CODE: tuple[str, ...] = (
    "web/packages/broadcast-edge/**",
    "web/packages/tvsite/src/sign.ts",
    "cloud/internal/broadcast/**",
    "streaming/internal/broadcast/**",
    "api/internal/broadcast/**",
    "streaming/internal/relay/**",
    "streaming/cmd/rehearsal-broadcast-home/**",
    "streaming/go.mod",
    "streaming/go.sum",
    "tools/broadcast-viewers/**",
    "tools/rehearsal-cloud/broadcast/**",
    # broadcast-observe (50.28): the cloud's monitor, the alert rules and routes, the canary
    # probes, status-export and the status page's fold
    "cloud/cmd/rehearsal-broadcast-monitor/**",
    "deploy/cloud-ha/monitoring/alerts.yml",
    "deploy/cloud-ha/monitoring/alertmanager.yml",
    "deploy/cloud-ha/monitoring/broadcast-probe.sh",
    "deploy/cloud-ha/monitoring/probe.sh",
    "deploy/cloud-ha/bin/status-export",
    "status/lib.mjs",
    "status/update.mjs",
    "status/config.json",
    ".github/workflows/broadcast-rehearsal.yml",
)

# broadcast-rehearsal.yml's run-name for a nightly-set run (the schedule's, or a hand run with
# `set: nightly`): the commit it rehearsed. test_next_tag.py keeps the workflow's the same.
BROADCAST_NIGHTLY_TITLE = "Broadcast rehearsal nightly of "
_NIGHTLY_TITLED = re.compile("^" + re.escape(BROADCAST_NIGHTLY_TITLE) + r"([0-9a-f]{40})$")

# The package rules the plugin store's Worker is built with: the crates in its WebAssembly module
# (store/scripts/build-wasm.sh) with every file they embed (test_next_tag.py keeps the two the
# same), and the store's own checks.
STORE_RULES: tuple[str, ...] = (
    "plugind/crates/storewasm/src/**",
    "plugind/crates/pluginmanifest/src/**",
    "plugind/crates/audit/src/**",
    "shared/plugins/manifest.schema.json",
    "shared/plugins/capabilities.toml",
    "shared/plugins/events.toml",
    "shared/plugins/reserved_stages.txt",
    "shared/plugins/wit/maktaba-plugin.wit",
    "shared/plugins/screen.schema.json",
    "shared/plugins/screen-routes.json",
    "shared/plugins/hostops.json",
    "shared/plugins/core-routes.json",
    "store/checks/capabilities.json",
    "store/checks/components.json",
    "store/checks/rules.json",
    "store/checks/flow.ts",
    "store/checks/links.ts",
    "store/checks/work.ts",
)
STORE_TAG = re.compile(r"^store-v(\d+)\.(\d+)\.(\d+)$")
STORE_WORKFLOW = "store-deploy.yml"

# A run that ended so is no result either way (stopped, or never ran): it is passed over.
NO_RESULT = frozenset({"cancelled", "skipped", "neutral", "stale", ""})

CVE_WORKFLOW = "cve-gate-nightly.yml"
CVE_EVENTS = ("schedule", "workflow_dispatch")
CVE_LIMIT = 100
CVE_FIELDS = "headSha,headBranch,event,status,conclusion,createdAt"


def trail_only(path: str) -> bool:
    """path is one of TRAIL_ONLY's (a trailing /** is the folder and everything in it)."""
    for pattern in TRAIL_ONLY:
        if pattern.endswith("/**"):
            if path.startswith(pattern[:-2]):
                return True
        elif path == pattern:
            return True
    return False


def version(tag: str) -> tuple[int, int, int] | None:
    m = STABLE.match(tag)
    return (int(m[1]), int(m[2]), int(m[3])) if m else None


def next_patch(tags: Iterable[str]) -> str:
    """The highest vX.Y.Z plus one patch."""
    versions = [v for v in (version(t) for t in tags) if v]
    if not versions:
        raise ValueError("no vX.Y.Z tag to count from")
    x, y, z = max(versions)
    return f"v{x}.{y}.{z + 1}"


@dataclass(frozen=True)
class Decision:
    tag: str  # '' when nothing is tagged
    sha: str
    reason: str


def rehearsed_commit(run: Mapping[str, Any]) -> str | None:
    """The commit an update-rehearsal.yml run of main rehearsed: a workflow_run's is in its
    name; a push run's is its headSha; any other run (a pull request's, the nightly one, a hand
    run) is not main's."""
    event = run.get("event")
    if event == "workflow_run":
        m = _TITLED.match(str(run.get("displayTitle", "")))
        return m[1] if m else None
    if event == "push":
        return str(run["headSha"])
    return None


def green_commits(ci_runs: Iterable[Mapping[str, Any]], rehearsal_runs: Iterable[Mapping[str, Any]]) -> set[str]:
    """The commits a passed ci.yml push run and a passed rehearsal of main share (runs as `gh
    run list --json headSha,event,conclusion,displayTitle` gives them; a run with no conclusion
    field counts as passed: the list is of `--status success` runs)."""

    def passed(run: Mapping[str, Any]) -> bool:
        return run.get("conclusion", "success") == "success"

    ci = {str(r["headSha"]) for r in ci_runs if passed(r) and r.get("event", "push") == "push"}
    rehearsed = {c for r in rehearsal_runs if passed(r) and (c := rehearsed_commit(r))}
    return ci & rehearsed


def nightly_commit(run: Mapping[str, Any]) -> str | None:
    """The commit a broadcast-rehearsal.yml run rehearsed with the nightly set: the one in its
    name, or a scheduled run's headSha (a schedule runs on main's head; runs before the
    run-name have no name). Any other run (a pull request's or a push's short set, or a hand
    run on another branch) is none."""
    # Only a schedule's run or a hand run counts: a pull request's run (a fork's too, whose
    # branch may be called main) runs the PR's own workflow file and so can carry any name. A
    # dispatch needs write access, and its name must be its own headSha (both run on the ref's
    # head, github.sha).
    if run.get("headBranch", "main") != "main":
        return None
    event = run.get("event")
    head = str(run.get("headSha", ""))
    if event == "schedule":
        return head
    if event == "workflow_dispatch":
        m = _NIGHTLY_TITLED.match(str(run.get("displayTitle", "")))
        return m[1] if m and m[1] == head else None
    return None


def nightly_results(runs: Iterable[Mapping[str, Any]]) -> list[tuple[str, bool]]:
    """The nightly runs that finished with a result, newest first, as (commit, passed). runs is
    `gh run list --json headSha,headBranch,event,status,conclusion,displayTitle,createdAt` (every status:
    a red run counts). A run still going, or one cancelled or skipped, is passed over."""
    done: list[tuple[str, str, bool]] = []
    for r in runs:
        commit = nightly_commit(r)
        if commit is None or r.get("status", "completed") != "completed":
            continue
        conclusion = str(r.get("conclusion") or "")
        if conclusion in NO_RESULT:
            continue
        done.append((str(r.get("createdAt", "")), commit, conclusion == "success"))
    # newest first; sorted() is stable, so runs without createdAt keep gh's own (newest-first) order
    done = sorted(done, key=lambda d: d[0], reverse=True)
    return [(c, ok) for _, c, ok in done]


def broadcast_verdict(sha: str, nightlies: Sequence[tuple[str, bool]], code: Callable[[str], str | None]) -> str | None:
    """Why sha is not tag-eligible on the broadcast rehearsal, or None when it is.

    nightlies: nightly_results(), newest first. code(c): c's broadcast code (any value equal for
    two commits whose BROADCAST_CODE files are the same), None when c is not in the checkout.
    The verdict is the newest nightly on a commit with sha's broadcast code: passed, eligible;
    failed, not. No such nightly: not eligible.
    """
    mine = code(sha)
    if mine is None:
        return f"{sha}'s broadcast code is not in the checkout"
    for commit, passed in nightlies:
        if code(commit) != mine:
            continue
        if passed:
            return None
        return f"the newest broadcast rehearsal nightly on {sha}'s broadcast code (run on {commit}) failed"
    return f"no broadcast rehearsal nightly ran on {sha}'s broadcast code"


def _cve_nightly_entries(runs: Iterable[Mapping[str, Any]]) -> list[tuple[str, bool, str]]:
    """The finished nightly CVE gate runs on main (schedule or workflow_dispatch), newest first,
    as (commit, passed, created_at). Runs still going, cancelled or skipped are passed over."""
    done: list[tuple[str, str, bool]] = []
    for r in runs:
        if r.get("headBranch", "main") != "main":
            continue
        if r.get("event") not in CVE_EVENTS:
            continue
        if r.get("status", "completed") != "completed":
            continue
        conclusion = str(r.get("conclusion") or "")
        if conclusion in NO_RESULT:
            continue
        commit = str(r.get("headSha", ""))
        if not commit:
            continue
        done.append((str(r.get("createdAt", "")), commit, conclusion == "success"))
    done = sorted(done, key=lambda d: d[0], reverse=True)
    return [(c, ok, ts) for ts, c, ok in done]


def cve_nightly_results(runs: Iterable[Mapping[str, Any]]) -> list[tuple[str, bool]]:
    """The finished nightly CVE gate runs on main (schedule or workflow_dispatch), newest first,
    as (commit, passed). A run still going, or one cancelled or skipped, is passed over."""
    return [(c, ok) for c, ok, _ in _cve_nightly_entries(runs)]


def _cve_truncation_cutoffs(
    runs: Iterable[Mapping[str, Any]],
    sha: str,
    same_non_trail: Callable[[str, str], bool],
    is_ancestor: Callable[[str, str], bool],
    earliest_same_tree: Callable[[str], str | None],
    limit: int = CVE_LIMIT,
) -> dict[str, str]:
    """Events whose query hit `limit` without reaching strictly before the earliest commit on
    main sharing `sha`'s non-trail tree.

    Maps each such event name to the oldest `createdAt` seen in its window (or "" if any run
    lacked a timestamp): a failed nightly older than that cutoff (including an earlier commit
    before a revert `A -> B -> C`) may have been pushed out of the window, so only a
    conclusive pass on `sha` (or a same-tree commit) at or after every cutoff clears `sha`.
    """
    by_event: dict[str, list[Mapping[str, Any]]] = {}
    for r in runs:
        if r.get("headBranch", "main") != "main":
            continue
        ev = str(r.get("event") or "")
        if ev in CVE_EVENTS:
            by_event.setdefault(ev, []).append(r)
    truncated = {ev: ev_runs for ev, ev_runs in by_event.items() if len(ev_runs) >= limit}
    if not truncated:
        return {}
    earliest = earliest_same_tree(sha)
    cutoffs: dict[str, str] = {}
    for ev, ev_runs in truncated.items():
        times = [str(r.get("createdAt") or "") for r in ev_runs]
        if all(times):
            min_time = min(times)
            oldest_runs = [r for r, t in zip(ev_runs, times, strict=True) if t == min_time]
        else:
            min_time = ""
            oldest_runs = [ev_runs[-1]]
        # Safe only when the oldest run(s) in the window ran on a strict ancestor of the
        # earliest commit sharing sha's non-trail tree (so no earlier run could match sha, an
        # earlier pre-revert commit with sha's tree, or any descendant of sha).
        reached_before_earliest = bool(
            earliest
            and all(
                (oldest_sha := str(r.get("headSha") or ""))
                and oldest_sha != earliest
                and not same_non_trail(earliest, oldest_sha)
                and is_ancestor(oldest_sha, earliest)
                for r in oldest_runs
            )
        )
        if not reached_before_earliest:
            cutoffs[ev] = min_time
    return cutoffs


def cve_verdict(
    sha: str,
    nightlies: Sequence[tuple[str, bool] | tuple[str, bool, str]],
    same_non_trail: Callable[[str, str], bool],
    is_ancestor: Callable[[str, str], bool],
    raw_runs: Iterable[Mapping[str, Any]] = (),
    limit: int = CVE_LIMIT,
    earliest_same_tree: Callable[[str], str | None] | None = None,
) -> str | None:
    """Why sha is not tag-eligible on the nightly CVE gate, or None when it is.

    Walks finished nightly CVE gate runs on main (newest first):
    - If a run matches sha (same commit, or differing only in trail files): a pass makes sha
      eligible unless a truncated event window could hide a newer failure; a failure blocks sha.
    - If a newer descendant commit (is_ancestor(sha, commit)) failed a nightly CVE gate run and
      no newer passing nightly exists on sha itself, do not fall back to the older commit sha
      (it may carry the same newly-disclosed vulnerability); wait for a fix commit or a newer
      passing nightly/dispatch.
    - If an event query hit `limit` without reaching strictly before the earliest commit on
      main sharing sha's non-trail tree (e.g., across a revert `A -> B -> C`) and no
      conclusive pass at or after the truncation cutoff exists, fail closed.
    """
    earliest_fn = earliest_same_tree or (lambda _s: None)
    cutoffs = _cve_truncation_cutoffs(raw_runs, sha, same_non_trail, is_ancestor, earliest_fn, limit)
    for item in nightlies:
        commit, passed = item[0], item[1]
        created_at = item[2] if len(item) > 2 else ""
        if commit == sha or same_non_trail(sha, commit):
            if not passed:
                return f"the newest nightly CVE gate run on {sha} (run on {commit}) failed"
            if not cutoffs or (created_at and all(c and created_at >= c for c in cutoffs.values())):
                return None
            break
        if not passed and is_ancestor(sha, commit):
            return f"cannot fall back to {sha}: a newer nightly CVE gate run on {commit} failed"
    if cutoffs:
        events = ", ".join(sorted(cutoffs))
        return f"the nightly CVE gate history for {sha} is truncated ({events} hit the {limit}-run limit without a conclusive verdict)"
    return None


def store_verdict(
    sha: str,
    store_tags: Sequence[str],
    rules: Callable[[str], str | None],
    deployed: Callable[[str], bool],
) -> str | None:
    """Why sha is not tag-eligible on the plugin store's rules, or None when it is.

    store_tags: the store-vX.Y.Z tags, newest first. rules(ref): ref's STORE_RULES (any value
    equal for two refs whose files are the same), None when they cannot be read. deployed(tag):
    the tag's store-deploy.yml run passed; asked only when that matters: a store still on the tag
    before it, with other rules, would refuse the release's plugins.
    """
    if not store_tags:
        return None
    newest = store_tags[0]
    mine = rules(sha)
    if mine is None:
        return f"{sha}'s plugin store rules could not be read"
    if rules(newest) != mine:
        return f"the plugin store ({newest}) does not have {sha}'s package rules and would refuse its plugins: push the next store-v tag first"
    if len(store_tags) > 1 and rules(store_tags[1]) == mine:
        return None
    try:
        if deployed(newest):
            return None
    except FetchError as e:
        return f"whether the plugin store's {newest} is deployed could not be read: {e}"
    return f"the plugin store's {newest}, which has {sha}'s package rules, is not deployed (its {STORE_WORKFLOW} run has not passed)"


def newest_eligible(main_order: Sequence[str], green: Iterable[str], verdict: Callable[[str], str | None]) -> tuple[str | None, list[str]]:
    """The first commit of main_order (newest first) that is green and whose verdict is None,
    and why each newer green commit was passed over."""
    ok = set(green)
    passed_over: list[str] = []
    for c in main_order:
        if c not in ok:
            continue
        why = verdict(c)
        if why is None:
            return c, passed_over
        passed_over.append(why)
    return None, passed_over


def newest_green(main_order: Sequence[str], green: Iterable[str]) -> str | None:
    """The first commit of main_order (newest first) that is green."""
    ok = set(green)
    return next((c for c in main_order if c in ok), None)


def decide(
    sha: str,
    tags: dict[str, str],
    is_ancestor: Callable[[str, str], bool],
    changed: Callable[[str, str], list[str]],
) -> Decision:
    """Whether sha gets the next patch tag.

    tags: every v* tag's name to its commit. is_ancestor(a, b): a is in b's history (a == b
    counts). changed(a, b): the paths that differ between a and b.
    """
    own = sorted(t for t, c in tags.items() if c == sha)
    if own:
        return Decision("", sha, f"{sha} is tagged already ({', '.join(own)})")
    newer = sorted(t for t, c in tags.items() if is_ancestor(sha, c))
    if newer:
        return Decision("", sha, f"a newer commit is tagged ({', '.join(newer)}): {sha} is not tagged after it")
    stable = {t: c for t, c in tags.items() if version(t)}
    if not stable:
        raise ValueError("no vX.Y.Z tag to count from")
    highest = max(stable, key=lambda t: version(t) or (0, 0, 0))
    last = stable[highest]
    if not is_ancestor(last, sha):
        return Decision("", sha, f"{sha} does not contain {highest} ({last}), the highest tag")
    paths = changed(last, sha)
    if not paths or all(trail_only(p) for p in paths):
        return Decision("", sha, f"{sha} changes only the Claude trail since {highest}: no release")
    tag = next_patch(tags)
    if tag in tags:
        raise ValueError(f"{tag} exists already, on {tags[tag]}")
    return Decision(tag, sha, f"{tag} on {sha} ({len(paths)} path(s) changed since {highest})")


# --- git --------------------------------------------------------------------------------------


def git(*args: str) -> str:
    return subprocess.run(["git", *args], check=True, capture_output=True, text=True).stdout


def git_tags() -> dict[str, str]:
    out = git("for-each-ref", "--format=%(refname:short) %(*objectname) %(objectname)", "refs/tags/v*")
    tags: dict[str, str] = {}
    for line in out.splitlines():
        parts = line.split()
        # an annotated tag's commit is %(*objectname); a lightweight one's is %(objectname)
        name, commit = parts[0], parts[1] if len(parts) == 3 else parts[-1]
        tags[name] = commit
    return tags


def git_is_ancestor(a: str, b: str) -> bool:
    return subprocess.run(["git", "merge-base", "--is-ancestor", a, b], check=False, capture_output=True).returncode == 0


def git_changed(a: str, b: str) -> list[str]:
    return [p for p in git("diff", "--name-only", "--no-renames", a, b).splitlines() if p]


def _broadcast_pathspecs() -> list[str]:
    return [p[:-2] if p.endswith("/**") else p for p in BROADCAST_CODE]


def git_broadcast_code(sha: str) -> str | None:
    """sha's BROADCAST_CODE files and their blobs (equal for two commits with the same code)."""
    r = subprocess.run(["git", "ls-tree", "-r", sha, "--", *_broadcast_pathspecs()], check=False, capture_output=True, text=True)
    return r.stdout if r.returncode == 0 else None


def git_store_tags() -> list[str]:
    """The store-vX.Y.Z tags, newest version first."""
    found = [(tuple(map(int, m.groups())), t) for t in git("tag", "--list", "store-v*").split() if (m := STORE_TAG.match(t))]
    return [t for _, t in sorted(found, reverse=True)]


def git_store_rules(ref: str) -> str | None:
    """ref's STORE_RULES files and their blobs (equal for two refs with the same rules)."""
    paths = [p[:-2] if p.endswith("/**") else p for p in STORE_RULES]
    r = subprocess.run(["git", "ls-tree", "-r", f"{ref}^{{commit}}", "--", *paths], check=False, capture_output=True, text=True)
    return r.stdout if r.returncode == 0 else None


def git_same_non_trail(a: str, b: str) -> bool:
    """Whether commits a and b differ only in trail-only files (or not at all)."""
    if a == b:
        return True
    r = subprocess.run(["git", "diff", "--name-only", "--no-renames", a, b], check=False, capture_output=True, text=True)
    if r.returncode != 0:
        return False
    return all(trail_only(p) for p in r.stdout.splitlines() if p)


_TRAIL_ROOTS = frozenset(p.split("/", 1)[0].encode("utf-8") for p in TRAIL_ONLY)


def _strip_trail_roots_from_tree(raw: bytes) -> bytes:
    """Top-level git tree entries excluding any root directory/file containing TRAIL_ONLY paths."""
    out = bytearray()
    i, n = 0, len(raw)
    while i < n:
        sp = raw.index(b" ", i)
        nul = raw.index(b"\x00", sp + 1)
        end = nul + 21
        name = raw[sp + 1 : nul]
        if name not in _TRAIL_ROOTS:
            out.extend(raw[i:end])
        i = end
    return bytes(out)


def git_earliest_same_non_trail(sha: str) -> str | None:
    """The earliest first-parent commit in sha's history sharing sha's non-trail tree.

    Handles reverts (`A -> B -> C` where `C` reverts `B` back to `A`'s tree): returns `A`
    rather than `C`. Returns None on a shallow clone (incomplete first-parent history could
    hide an earlier same-tree commit beyond the graft) or if git cannot read the history
    (caller fails closed).
    """
    shallow = subprocess.run(
        ["git", "rev-parse", "--is-shallow-repository"],
        check=False,
        capture_output=True,
        text=True,
    )
    if shallow.returncode != 0 or shallow.stdout.strip() != "false":
        return None
    r = subprocess.run(
        ["git", "log", "--first-parent", "--format=%H %T", sha],
        check=False,
        capture_output=True,
        text=True,
    )
    if r.returncode != 0 or not r.stdout.strip():
        return None
    commits = [tuple(ln.split(" ", 1)) for ln in r.stdout.splitlines() if " " in ln]
    if not commits:
        return None
    unique_trees = list(dict.fromkeys(t for _, t in commits))
    batch = subprocess.run(
        ["git", "cat-file", "--batch"],
        input=("\n".join(unique_trees) + "\n").encode("ascii"),
        check=False,
        capture_output=True,
    )
    if batch.returncode != 0:
        return None
    buf = batch.stdout
    pos = 0
    tree_keys: dict[str, bytes] = {}
    for tree_sha in unique_trees:
        nl = buf.index(b"\n", pos)
        header = buf[pos:nl].decode("ascii").split()
        pos = nl + 1
        if len(header) != 3 or header[1] != "tree":
            return None
        size = int(header[2])
        body = buf[pos : pos + size]
        pos += size + 1  # trailing LF
        tree_keys[tree_sha] = _strip_trail_roots_from_tree(body)
    target_key = tree_keys.get(commits[0][1])
    if target_key is None:
        return None
    # Walk from oldest to newest: the first commit matching sha's non-trail tree is the earliest.
    for commit_sha, tree_sha in reversed(commits):
        if tree_keys.get(tree_sha) == target_key and git_same_non_trail(sha, commit_sha):
            return commit_sha
    return sha


# The broadcast rehearsal's runs the gate reads, when no --broadcast-runs file is given: only a
# schedule's or a hand run counts (nightly_commit), so those two events are asked for, each
# with a month and more of history (a push run on every merge would crowd a mixed list out).
BROADCAST_EVENTS = ("schedule", "workflow_dispatch")
BROADCAST_LIMIT = 60
BROADCAST_FIELDS = "headSha,headBranch,event,status,conclusion,displayTitle,createdAt"


class FetchError(Exception):
    """A workflow's runs could not be had: no tag (fail closed)."""


Runner = Callable[[list[str]], "subprocess.CompletedProcess[str]"]


def _run(cmd: list[str]) -> subprocess.CompletedProcess[str]:
    return subprocess.run(cmd, check=False, capture_output=True, text=True, timeout=120)


def _gh_runs(cmd: list[str], run: Runner) -> list[dict[str, Any]]:
    try:
        r = run(cmd)
    except (OSError, subprocess.SubprocessError) as e:
        raise FetchError(f"gh could not run ({e})") from e
    if r.returncode != 0:
        detail = (r.stderr or r.stdout or "").strip().splitlines()
        raise FetchError(f"gh run list failed (exit {r.returncode}{': ' + detail[-1] if detail else ''})")
    try:
        got = json.loads(r.stdout)
    except ValueError as e:
        raise FetchError(f"gh run list printed no JSON ({e})") from e
    if not isinstance(got, list) or not all(isinstance(x, dict) for x in got):
        raise FetchError("gh run list printed JSON that is not a list of runs")
    return got


def _fetch_workflow_runs(
    workflow: str,
    events: Sequence[str],
    limit: int,
    fields: str,
    run: Runner = _run,
) -> list[dict[str, Any]]:
    runs: list[dict[str, Any]] = []
    for event in events:
        cmd = [
            "gh", "run", "list", "--workflow", workflow, "--branch", "main",
            "--event", event, "--limit", str(limit), "--json", fields,
        ]  # fmt: skip
        runs.extend(_gh_runs(cmd, run))
    return runs


def fetch_broadcast_runs(run: Runner = _run) -> list[dict[str, Any]]:
    """broadcast-rehearsal.yml's runs on main, every status, as `gh run list --json` gives
    them. Raises FetchError when gh is missing, fails, or prints something that is not a list."""
    return _fetch_workflow_runs("broadcast-rehearsal.yml", BROADCAST_EVENTS, BROADCAST_LIMIT, BROADCAST_FIELDS, run)


def fetch_cve_runs(run: Runner = _run, workflow: str = CVE_WORKFLOW) -> list[dict[str, Any]]:
    """cve-gate-nightly.yml's runs on main, every status, as `gh run list --json` gives
    them. Raises FetchError when gh is missing, fails, or prints something that is not a list."""
    return _fetch_workflow_runs(workflow, CVE_EVENTS, CVE_LIMIT, CVE_FIELDS, run)


def store_deployed(tag: str, run: Runner = _run) -> bool:
    """Whether a store-deploy.yml run on tag passed (it ends with the store on all its traffic).
    Raises FetchError when gh is missing, fails, or prints something that is not a list."""
    cmd = ["gh", "run", "list", "--workflow", STORE_WORKFLOW, "--branch", tag, "--limit", "20", "--json", "headBranch,status,conclusion"]
    return any(r.get("headBranch") == tag and r.get("status") == "completed" and r.get("conclusion") == "success" for r in _gh_runs(cmd, run))


def load_broadcast_runs(path: str) -> list[dict[str, Any]]:
    try:
        with open(path, encoding="utf-8") as f:
            got = json.load(f)
    except (OSError, ValueError) as e:
        raise FetchError(f"{path}: {e}") from e
    if not isinstance(got, list) or not all(isinstance(x, dict) for x in got):
        raise FetchError(f"{path}: not a list of runs")
    return got


def main(argv: Sequence[str] | None = None, run: Runner = _run) -> int:
    ap = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    ap.add_argument("--green", help="a file: the commits CI and the rehearsal both passed on")
    ap.add_argument("--ci-runs", help="a file: ci.yml's passed push runs on main (gh run list --json)")
    ap.add_argument("--rehearsal-runs", help="a file: update-rehearsal.yml's passed runs of main (gh run list --json)")
    ap.add_argument(
        "--broadcast-runs",
        help="a file: broadcast-rehearsal.yml's runs, every status (gh run list --json); "
        "without it they are fetched with gh. A commit is eligible only on a green nightly",
    )
    ap.add_argument(
        "--cve-runs",
        help="a file: cve-gate-nightly.yml's runs, every status (gh run list --json); "
        "without it they are fetched with gh. A failed newest nightly on the commit blocks the tag",
    )
    ap.add_argument(
        "--check-cve",
        metavar="SHA",
        help="check only the nightly CVE gate verdict for SHA (used by tag-guard.sh); "
        "exit 0 when eligible, exit 1 with reason on stderr when blocked or unreadable",
    )
    ap.add_argument(
        "--cve-workflow",
        default=CVE_WORKFLOW,
        help=f"workflow file name for nightly CVE gate runs (default {CVE_WORKFLOW})",
    )
    ap.add_argument("--main", default="origin/main", help="main's ref (default origin/main)")
    ap.add_argument("--depth", type=int, default=200, help="how many of main's commits to look through")
    args = ap.parse_args(argv)

    if args.check_cve:
        try:
            cve_runs = load_broadcast_runs(args.cve_runs) if args.cve_runs else fetch_cve_runs(run, args.cve_workflow)
        except FetchError as e:
            print(f"the nightly CVE gate's runs could not be read: {e}", file=sys.stderr)
            return 1
        why = cve_verdict(
            args.check_cve,
            _cve_nightly_entries(cve_runs),
            git_same_non_trail,
            git_is_ancestor,
            raw_runs=cve_runs,
            earliest_same_tree=git_earliest_same_non_trail,
        )
        if why is not None:
            print(why, file=sys.stderr)
            return 1
        return 0

    if args.green and not (args.ci_runs or args.rehearsal_runs):
        with open(args.green, encoding="utf-8") as f:
            green: Iterable[str] = [line.strip() for line in f if line.strip()]
    elif args.ci_runs and args.rehearsal_runs and not args.green:
        with open(args.ci_runs, encoding="utf-8") as f:
            ci_runs = json.load(f)
        with open(args.rehearsal_runs, encoding="utf-8") as f:
            rehearsal_runs = json.load(f)
        green = green_commits(ci_runs, rehearsal_runs)
    else:
        ap.error("give --green, or both --ci-runs and --rehearsal-runs")
    order = git("rev-list", "--first-parent", f"--max-count={args.depth}", args.main).split()
    try:
        runs = load_broadcast_runs(args.broadcast_runs) if args.broadcast_runs else fetch_broadcast_runs(run)
    except FetchError as e:
        print("tag=")
        print("sha=")
        print(f"reason=no tag: the broadcast rehearsal's runs could not be read: {e}")
        return 0
    try:
        cve_runs = load_broadcast_runs(args.cve_runs) if args.cve_runs else fetch_cve_runs(run, args.cve_workflow)
    except FetchError as e:
        print("tag=")
        print("sha=")
        print(f"reason=no tag: the nightly CVE gate's runs could not be read: {e}")
        return 0
    nightlies = nightly_results(runs)
    cve_nightlies = _cve_nightly_entries(cve_runs)
    store_tags = git_store_tags()
    store_rules = functools.cache(git_store_rules)
    deployed = functools.cache(functools.partial(store_deployed, run=run))
    codes: dict[str, str | None] = {}

    def code(c: str) -> str | None:
        if c not in codes:
            codes[c] = git_broadcast_code(c)
        return codes[c]

    def verdict(c: str) -> str | None:
        return (
            broadcast_verdict(c, nightlies, code)
            or cve_verdict(
                c,
                cve_nightlies,
                git_same_non_trail,
                git_is_ancestor,
                raw_runs=cve_runs,
                earliest_same_tree=git_earliest_same_non_trail,
            )
            or store_verdict(c, store_tags, store_rules, deployed)
        )

    sha, passed_over = newest_eligible(order, green, verdict)
    if sha is None:
        gates = "CI, the update rehearsal, the broadcast rehearsal, the nightly CVE gate and the plugin store's rules"
        why = f"no commit of {args.main}'s newest {args.depth} passed {gates}"
        d = Decision("", "", "; ".join([why, *passed_over]))
    else:
        d = decide(sha, git_tags(), git_is_ancestor, git_changed)
        if passed_over:
            d = Decision(d.tag, d.sha, f"{d.reason} (newer green commits passed over: {'; '.join(passed_over)})")
    print(f"tag={d.tag}")
    print(f"sha={d.sha}")
    print(f"reason={d.reason}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
