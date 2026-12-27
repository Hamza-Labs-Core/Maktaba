"""No shipping Apple app uses a Screen Time framework without the Family Controls entitlement.

App Review's automated check rejected Maktaba Player 0.3.196 for it: importing ManagedSettings
links the framework, even to read the limits any app can read. Should Apple grant the
entitlement, take only the app that carries it out of these checks.
"""

import re

import pytest
from test_apple_app_names import APPLE, ROOT

SOURCES = [
    APPLE / "Player",
    APPLE / "Remote",
    APPLE / "Shared",
    APPLE / "MaktabaKit/Sources",
    ROOT / "apps/tv/tvos/MaktabaTV",
]
FRAMEWORK = re.compile(
    r"^\s*(?:@\w+\s+)*import\s+(?:\w+\s+)?(FamilyControls|ManagedSettings(?:UI)?|DeviceActivity)\b",
    re.MULTILINE,
)


# a framework named in the project (`- sdk: ManagedSettings.framework`), outside its comments
LINKED = re.compile(
    r"^[^#\n]*\b(FamilyControls|ManagedSettings(?:UI)?|DeviceActivity)\b", re.MULTILINE
)


def test_the_project_links_none():
    assert LINKED.search("    dependencies:\n      - sdk: ManagedSettings.framework\n")
    assert not LINKED.search("    # ManagedSettings needs the entitlement\n")
    found = LINKED.findall((APPLE / "project.yml").read_text(encoding="utf-8"))
    assert not found, f"App Review rejects these without the entitlement: {found}"


def test_the_pattern_finds_an_import():
    assert FRAMEWORK.search("#if canImport(ManagedSettings)\nimport ManagedSettings\n#endif")
    assert FRAMEWORK.search("@preconcurrency import FamilyControls")
    assert not FRAMEWORK.search("/// ManagedSettings is not imported\nimport Foundation")


@pytest.mark.parametrize("folder", SOURCES, ids=lambda p: p.name)
def test_no_screen_time_framework(folder):
    found = [
        f"{path.relative_to(ROOT)}: {m.group(1)}"
        for path in folder.rglob("*.swift")
        for m in FRAMEWORK.finditer(path.read_text(encoding="utf-8"))
    ]
    assert not found, f"App Review rejects these without the entitlement: {found}"
