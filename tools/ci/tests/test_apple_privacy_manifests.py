"""Check the privacy declarations and resources of the shipping Apple targets."""

import plistlib
import re

import pytest
from test_apple_app_names import APPLE, APPS, PBXPROJ, ROOT, _objects, _resources

KIT = APPLE / "MaktabaKit/Sources"
TV = ROOT / "apps/tv/tvos/MaktabaTV"
MANIFEST = "PrivacyInfo.xcprivacy"

# https://developer.apple.com/documentation/bundleresources/describing-use-of-required-reason-api
# Review the purpose of any newly used category before accepting a reason for it.
APIS = {
    "UserDefaults": r"\b(NS)?UserDefaults\b|@AppStorage",
    "FileTimestamp": (
        r"\.(creationDate|modificationDate|contentModificationDate|contentAccessDate|"
        r"attributeModificationDate|addedToDirectoryDate)|attributesOfItem|fileModificationDate|"
        r"\b(getattrlist\w*|fgetattrlist|[fl]?stat|fstatat)\s*\("
    ),
    "SystemBootTime": r"\bsystemUptime\b|\bmach_absolute_time\b",
    "DiskSpace": (
        r"volumeAvailableCapacity|volumeTotalCapacity|systemFreeSize|systemSize\b|"
        r"attributesOfFileSystem|\b(f?statfs|f?statvfs|getfsstat)\s*\("
    ),
    "ActiveKeyboards": r"\bactiveInputModes\b",
}
# App-private preferences and the Player's image cache eviction timestamps.
REASONS = {"UserDefaults": "CA92.1", "FileTimestamp": "C617.1"}


@pytest.mark.parametrize("target", sorted(APPS))
def test_privacy_manifest(target: str) -> None:
    app = APPS[target]
    folder = (APPLE / app["info"]["path"]).resolve().parent
    refs = [ref for ref in _resources(target) if ref.endswith(":" + MANIFEST)]
    assert len(refs) == 1, refs
    # Both Players share a file. Remote and TV each have a distinct file of the same name.
    file_id = refs[0].split(":")[0]
    assert f"{file_id} /* {MANIFEST} */," in _objects("PBXGroup")[folder.name]
    manifest = plistlib.loads((folder / MANIFEST).read_bytes())
    assert manifest["NSPrivacyTracking"] is False
    assert not manifest.get("NSPrivacyTrackingDomains")

    files = [path for root in (folder, KIT) for path in root.rglob("*.swift")]
    code = re.sub(r"//[^\n]*", "", "\n".join(path.read_text() for path in files))
    used = {name for name, pattern in APIS.items() if re.search(pattern, code)}
    assert used <= REASONS.keys(), f"Review new API purposes: {used - REASONS.keys()}"
    entries = manifest["NSPrivacyAccessedAPITypes"]
    assert len(entries) == len(used)
    assert {e["NSPrivacyAccessedAPIType"]: e["NSPrivacyAccessedAPITypeReasons"] for e in entries} == {
        "NSPrivacyAccessedAPICategory" + name: [REASONS[name]] for name in used
    }

    linked = {"CustomerSupport": False, "CrashData": False, "OtherDiagnosticData": False}
    if folder != TV:
        linked.update(EmailAddress=True, UserID=True)
    data = manifest["NSPrivacyCollectedDataTypes"]
    assert len(data) == len(linked)
    expected = {"NSPrivacyCollectedDataType" + name: value for name, value in linked.items()}
    assert {item["NSPrivacyCollectedDataType"] for item in data} == expected.keys()
    for item in data:
        assert item["NSPrivacyCollectedDataTypeLinked"] is expected[item["NSPrivacyCollectedDataType"]]
        assert item["NSPrivacyCollectedDataTypeTracking"] is False
        assert item["NSPrivacyCollectedDataTypePurposes"] == [
            "NSPrivacyCollectedDataTypePurposeAppFunctionality"
        ]


@pytest.mark.parametrize("target", sorted(APPS))
def test_transport_and_export_settings(target: str) -> None:
    app = APPS[target]
    info = plistlib.loads((APPLE / app["info"]["path"]).read_bytes())
    key = "ITSAppUsesNonExemptEncryption"
    assert app["settings"]["base"]["INFOPLIST_KEY_" + key] is False
    assert info.get(key, False) is False
    assert "NSAppTransportSecurity" not in info
    for exception in ("NSAllowsArbitraryLoads", "NSAllowsLocalNetworking"):
        assert exception not in str(app)
        assert exception not in PBXPROJ
    configs = [
        body
        for body in re.findall(r"isa = XCBuildConfiguration;(.*?)\n\t\t};", PBXPROJ, re.DOTALL)
        if app["info"]["path"] in body
    ]
    assert configs
    for config in configs:
        assert f"INFOPLIST_KEY_{key} = NO;" in config


def test_opaque_app_icons() -> None:
    catalog = APPLE / "Shared/Assets.xcassets"
    # tvOS composites transparent foreground art over an opaque back layer.
    brand = TV / "Resources/Assets.xcassets/AppIcon.brandassets"
    groups = [catalog / "AppIcon.appiconset", catalog / "RemoteIcon.appiconset"]
    for stack in ("App Icon", "App Icon - App Store"):
        groups.append(brand / f"{stack}.imagestack/Back.imagestacklayer")
    for group in groups:
        icons = list(group.rglob("*.png"))
        assert icons, group
        for icon in icons:
            png = icon.read_bytes()
            assert png.startswith(b"\x89PNG\r\n\x1a\n")
            assert png[25] not in (4, 6) and b"tRNS" not in png.split(b"IDAT", 1)[0], icon
