"""Epic 62 story 62.01 test plan: tools/plugins/bundle.py carries a plugin's screens, action
inputs and the statements they name, and refuses a bundle whose screens fail."""

from __future__ import annotations

import json
import shutil
import sys
from pathlib import Path

import pytest

pytestmark = pytest.mark.unit

ROOT = Path(__file__).resolve().parents[4]
CORPUS = ROOT / "shared" / "plugins" / "testdata" / "manifests"
sys.path.insert(0, str(ROOT / "tools" / "plugins"))


class _Compiled:
    """A statement as the SDK compiles it, for a scope the SDK does not read yet (story
    62.02 adds libraries and inventory): the bundle's compiled statements are not what
    this test is about."""

    def __init__(self, text: str, path: str = "") -> None:
        self.name = Path(path).stem

    def to_json(self) -> dict[str, str]:
        return {"name": self.name}


def test_the_bundle_carries_the_files_a_screen_plugin_names(
    tmp_path: Path, monkeypatch: pytest.MonkeyPatch
) -> None:
    import bundle

    folder = tmp_path / "review"
    shutil.copytree(CORPUS / "package", folder)
    (folder / "manifest.toml").write_text(
        (CORPUS / "valid" / "trusted_screens.toml").read_text(), encoding="utf-8"
    )
    monkeypatch.setattr(bundle, "parse_file", _Compiled)
    monkeypatch.setattr(bundle.Registry, "of", staticmethod(lambda plugin, sts: None))
    out = bundle.plugin(folder)
    assert out["id"] == "tv.maktaba.review"
    assert "queries/review.flags_list.sql" in out["files"]
    assert "ui/screens/queue.json" in out["files"]
    assert "actions/args.json" in out["files"]
    assert "queries/review.data_eval_items_delete_group.sql" in bundle.trusted_files(
        __import__("tomllib").loads((folder / "manifest.toml").read_text())
    )


def test_a_plugin_without_screens_has_no_files_key() -> None:
    import bundle

    out = bundle.plugin(ROOT / "plugins" / "first-party" / "thumbnails")
    assert "files" not in out


def test_the_bundle_refuses_a_screen_that_fails(tmp_path: Path) -> None:
    import bundle

    folder = tmp_path / "review"
    shutil.copytree(CORPUS / "package", folder)
    text = (CORPUS / "valid" / "trusted_screens.toml").read_text()
    bundle.check(folder, text)  # the corpus's package is whole
    screen = json.loads((folder / "ui" / "screens" / "queue.json").read_text())
    screen["blocks"][-2]["buttons"][0]["key"] = "KeyJ"  # the queue's own key
    (folder / "ui" / "screens" / "queue.json").write_text(json.dumps(screen))
    with pytest.raises(SystemExit, match="manifest_bad_screen"):
        bundle.check(folder, text)
