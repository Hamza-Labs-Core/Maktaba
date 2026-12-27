"""No shipping Apple app uses a Screen Time framework without the Family Controls entitlement.

App Review's automated check rejected Maktaba Player 0.3.196 for it: importing ManagedSettings
links the framework, even to read the limits any app can read.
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


def test_the_pattern_finds_an_import():
    assert FRAMEWORK.search("#if canImport(ManagedSettings)\nimport ManagedSettings\n#endif")
    assert FRAMEWORK.search("@preconcurrency import FamilyControls")
    assert not FRAMEWORK.search("/// ManagedSettings is not imported\nimport Foundation")


@pytest.mark.parametrize("folder", SOURCES, ids=lambda p: p.name)
def test_no_screen_time_framework(folder):
    if "com.apple.developer.family-controls" in (APPLE / "project.yml").read_text(encoding="utf-8"):
        pytest.skip("the project carries the Family Controls entitlement")
    found = [
        f"{path.relative_to(ROOT)}: {m.group(1)}"
        for path in folder.rglob("*.swift")
        for m in FRAMEWORK.finditer(path.read_text(encoding="utf-8"))
    ]
    assert not found, f"App Review rejects these without the entitlement: {found}"
