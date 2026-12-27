"""tools/apple/asc-submit.py: what it changes in App Store Connect, by the app's state."""

import importlib.util
import pathlib

import pytest

ROOT = pathlib.Path(__file__).resolve().parents[3]
spec = importlib.util.spec_from_file_location(
    "asc_submit", ROOT / "tools/apple/asc-submit.py"
)
asc_submit = importlib.util.module_from_spec(spec)
spec.loader.exec_module(asc_submit)
BUNDLE = "com.hamzalabs.maktaba.tv"


class Fake(asc_submit.Apps):
    """App Store Connect with one app: a version and a submission in the given states."""

    def __init__(
        self,
        version: str,
        submission: str | None,
        build: str = "VALID",
        go: bool = True,
    ):
        self.go, self.sent = go, []
        self.submission = submission
        self.version, self.build = version, build

    def read(self, path, **params):
        if path == "/v1/apps":
            return [{"id": "app", "attributes": {"bundleId": BUNDLE}}]
        if path == "/v1/builds":
            assert params["filter[preReleaseVersion.version]"] == "0.3.202"
            return [
                {
                    "id": "b",
                    "attributes": {
                        "processingState": self.build,
                        "expired": False,
                        "version": "1",
                    },
                }
            ]
        if path.endswith("/appStoreVersions"):
            return [
                {
                    "id": "v",
                    "attributes": {
                        "appVersionState": self.version,
                        "platform": "TV_OS",
                        "versionString": "0.3.196",
                    },
                }
            ]
        if path == "/v1/reviewSubmissions":
            return (
                [{"id": "s", "attributes": {"state": self.submission}}]
                if self.submission
                else []
            )
        if path.endswith("/items"):
            return [{"id": "i", "attributes": {"state": "REJECTED"}}]
        return {"id": "s", "attributes": {"state": self.submission}}

    def write(self, what, method, path, data):
        self.sent.append((method, path, data.get("attributes")))
        if data.get("attributes") == {"canceled": True}:
            self.submission = "COMPLETE"
        return {"id": "new"}


def test_a_rejected_app_goes_back_in_the_same_submission():
    asc = Fake("REJECTED", "UNRESOLVED_ISSUES")
    asc_submit.submit(asc, BUNDLE, "0.3.202")
    assert asc.sent == [
        ("PATCH", "/v1/appStoreVersions/v", {"versionString": "0.3.202"}),
        ("PATCH", "/v1/reviewSubmissionItems/i", {"resolved": True}),
        ("PATCH", "/v1/reviewSubmissions/s", {"submitted": True}),
    ]


def test_a_waiting_app_is_taken_back_first():
    asc = Fake("WAITING_FOR_REVIEW", "WAITING_FOR_REVIEW")
    asc_submit.submit(asc, BUNDLE, "0.3.202")
    assert [(m, p) for m, p, _ in asc.sent] == [
        ("PATCH", "/v1/reviewSubmissions/s"),
        ("PATCH", "/v1/appStoreVersions/v"),
        ("POST", "/v1/reviewSubmissions"),
        ("POST", "/v1/reviewSubmissionItems"),
        ("PATCH", "/v1/reviewSubmissions/new"),
    ]


@pytest.mark.parametrize(
    ("version", "submission", "build"),
    [
        ("IN_REVIEW", "IN_REVIEW", "VALID"),
        ("READY_FOR_DISTRIBUTION", None, "VALID"),
        ("WAITING_FOR_REVIEW", "WAITING_FOR_REVIEW", "PROCESSING"),
    ],
)
def test_nothing_changes_when_it_cannot_be_sent(version, submission, build):
    asc = Fake(version, submission, build)
    with pytest.raises(asc_submit.Stop):
        asc_submit.submit(asc, BUNDLE, "0.3.202")
    assert asc.sent == []


def test_a_dry_run_sends_nothing(monkeypatch):
    asc = Fake("REJECTED", "UNRESOLVED_ISSUES", go=False)
    monkeypatch.setattr(
        asc_submit.urllib.request, "urlopen", lambda *a, **k: pytest.fail("sent")
    )
    monkeypatch.setattr(Fake, "write", asc_submit.Apps.write)
    asc_submit.submit(asc, BUNDLE, "0.3.202")
