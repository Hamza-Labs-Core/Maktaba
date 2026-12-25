"""The first-party bundle imports first in a fresh process (Epic 54, story 54.23 §2).

The plugin runner's ``main`` imports ``maktaba_pipeline.plugins.firstparty`` before
anything has loaded the stage graph. The graph builds its first-party stages from that
module as it loads (``engine.graph._fp``), so a top-level import of the graph there made
a cycle: every runner exited 1 about 0.2 s after its start (``cannot import name
'stage_def' from partially initialized module``), was marked failed after five exits, and
the worker ran each built-in plugin's stages in-process. The update rehearsal's scenario
16.1 found it on an installed release. A test process that imported the graph first (any
conftest) never saw it, so each case here runs in a new interpreter.
"""

from __future__ import annotations

import json
import subprocess
import sys
from pathlib import Path

import pytest

CORPUS = Path(__file__).resolve().parents[4] / "shared" / "plugins" / "testdata" / "manifests"

FIRST = [
    # the runner's own order: its main's imports, then the stages its group serves
    """
from maktaba_pipeline.plugins import firstparty
from maktaba_plugin_runner import sandbox, trust
from maktaba_plugin_runner.server import Runner, load_impl
from maktaba_plugin_runner.__main__ import members
assert firstparty.stage_names(), "the bundle has no stage"
for group in ("light", "fp", "ml", "index", "service"):
    members(group)
""",
    # the bundle alone, then the graph after it: every first-party stage is in the graph the
    # worker builds, the core's (get_stage) or, for a stage an extension's component hands to
    # its plugin (ext.plex: tv.maktaba.plex, story 54.35), the extension's
    """
from maktaba_pipeline.plugins import firstparty
from maktaba_pipeline.engine.graph import get_stage
from maktaba_pipeline.engine.loader import build_full_graph
from maktaba_pipeline.extensions import discover
full = {s.name: s for s in build_full_graph(discover())}
for name in firstparty.stage_names():
    p = firstparty.by_stage(name)
    if str(p.trusted.get("component") or "").startswith("ext."):
        assert get_stage(name) is None and full[name].name == name, name
    else:
        assert get_stage(name).name == name, name
""",
    # the graph first (the worker's order) still works
    """
from maktaba_pipeline.engine.graph import get_stage
from maktaba_pipeline.plugins import firstparty
assert firstparty.stage_def(sorted(firstparty.stage_names())[0])
""",
]


@pytest.mark.parametrize("code", FIRST, ids=["runner", "bundle-then-graph", "graph-then-bundle"])
def test_imports_in_a_fresh_process(code: str) -> None:
    r = subprocess.run(
        [sys.executable, "-c", code], capture_output=True, text=True, timeout=120, check=False
    )
    assert r.returncode == 0, r.stderr[-2000:]


def test_the_pipeline_reads_a_bundle_plugin_with_screens(
    tmp_path: Path, monkeypatch: pytest.MonkeyPatch
) -> None:
    """The bundle's ``files`` reach the trusted check: its screens, actions and data load,
    and without a screen's file the bundle is refused."""
    import bundle  # tools/plugins, on the path from conftest

    from maktaba_pipeline.plugins import firstparty
    from tests.plugins.firstparty.conftest import install

    text = (CORPUS / "valid" / "trusted_screens.toml").read_text()
    files = {
        p: (CORPUS / "package" / p).read_text(encoding="utf-8")
        for p in bundle.trusted_files(__import__("tomllib").loads(text))
    }
    strings = {
        lang: json.loads((CORPUS / "package" / "i18n" / f"{lang}.json").read_text())
        for lang in ("en", "ar")
    }
    entry = {"id": "tv.maktaba.review", "folder": "review", "manifest": text, "strings": strings}

    def raw(**extra: object) -> bytes:
        return json.dumps({"schema": 1, "digest": "d", "plugins": [entry | extra]}).encode()

    install(monkeypatch, raw(files=files))
    (fp,) = firstparty.plugins()
    t = fp.trusted
    assert [s["id"] for s in t["screen"]] == ["queue", "similar", "studio"]
    assert [a["name"] for a in t["action"]][3] == "flags.resolve"
    assert [d["batch"] for d in t["data"]] == [5000, 2000]
    files.pop("ui/screens/queue.json")
    for broken in (raw(files=files), raw()):
        install(monkeypatch, broken)
        with pytest.raises(Exception, match="manifest_missing_file"):
            firstparty.plugins()
    firstparty._load.cache_clear()
