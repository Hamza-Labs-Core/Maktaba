"""The Google Play listings (tools/ci/play_listing.py, apps/play-store): the repository's
listings pass Play's limits, the checks catch what Play would refuse, the plan writes only what
differs, and play-listing.yml runs it for every app."""

from __future__ import annotations

import hashlib
import json
import re
import shutil
import sys
from pathlib import Path

import pytest
import yaml

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))

import play_listing as pl  # noqa: E402

ROOT = pl.ROOT
STORE = ROOT / pl.STORE


def test_the_repository_listings_pass() -> None:
    assert pl.check() == []


def test_every_app_has_english_and_arabic() -> None:
    for app in pl.APPS:
        assert pl.languages(app) == ["ar", "en-US"]


def test_titles_match_the_apps_names() -> None:
    names = {
        ("player", "en-US"): ("apps/android/player", "values"),
        ("player", "ar"): ("apps/android/player", "values-ar"),
        ("remote", "en-US"): ("apps/android/remote", "values"),
        ("remote", "ar"): ("apps/android/remote", "values-ar"),
    }
    for (app, lang), (module, values) in names.items():
        strings = (ROOT / module / "src/main/res" / values / "strings.xml").read_text(encoding="utf-8")
        name = re.search(r'<string name="app_name">([^<]+)</string>', strings).group(1)
        assert (STORE / app / lang / "title.txt").read_text(encoding="utf-8").strip() == name


@pytest.mark.parametrize(
    ("path", "fmt", "size"),
    [
        ("player/images/icon.png", "png", (512, 512)),
        ("player/images/en-US/feature.png", "png", (1024, 500)),
        ("player/images/en-US/phone-1.jpg", "jpeg", (1233, 2466)),
        ("tv/images/ar/banner.png", "png", (1280, 720)),
        ("tv/images/ar/tv-1.jpg", "jpeg", (1920, 1080)),
    ],
)
def test_image_info_reads_png_and_jpeg(path: str, fmt: str, size: tuple[int, int]) -> None:
    got = pl.image_info((STORE / path).read_bytes())
    assert got[:3] == (fmt, *size)
    assert got[3] is False


def test_image_info_refuses_other_files() -> None:
    with pytest.raises(pl.ListingError):
        pl.image_info(b"GIF89a....")


def _png(width: int, height: int, color: int) -> bytes:
    return b"\x89PNG\r\n\x1a\n" + b"\x00\x00\x00\x0dIHDR" + width.to_bytes(4, "big") + height.to_bytes(4, "big") + bytes([8, color, 0, 0, 0]) + b"\x00" * 8


@pytest.mark.parametrize(
    ("stem", "size", "color", "wanted"),
    [
        ("icon", (512, 512), 6, None),
        ("icon", (500, 500), 6, "Play wants 512x512"),
        ("feature", (1024, 500), 6, "no alpha"),
        ("feature", (1024, 500), 2, None),
        ("phone", (1233, 2673), 2, "over twice"),
        ("phone", (1233, 2466), 2, None),
        ("phone", (200, 300), 2, "320 to 3840"),
        ("tv", (1080, 1920), 2, "landscape"),
    ],
)
def test_check_image(tmp_path: Path, stem: str, size: tuple[int, int], color: int, wanted: str | None) -> None:
    path = tmp_path / "x.png"
    path.write_bytes(_png(*size, color))
    problems = pl.check_image(pl.BY_STEM[stem], path, tmp_path)
    if wanted is None:
        assert problems == []
    else:
        assert any(wanted in p for p in problems), problems


@pytest.fixture
def repo(tmp_path: Path) -> Path:
    """A copy of apps/play-store, to break."""
    shutil.copytree(STORE, tmp_path / pl.STORE)
    return tmp_path


def test_a_long_title_is_refused(repo: Path) -> None:
    (repo / pl.STORE / "player/ar/title.txt").write_text("م" * 31, encoding="utf-8")
    assert any("31 characters, Play's limit is 30" in p for p in pl.load("player", repo)[1])


def test_a_gap_in_the_screenshots_is_refused(repo: Path) -> None:
    folder = repo / pl.STORE / "tv/images/en-US"
    (folder / "tv-2.jpg").rename(folder / "tv-5.jpg")
    assert any("no gap" in p for p in pl.load("tv", repo)[1])


def test_an_unknown_image_name_is_refused(repo: Path) -> None:
    (repo / pl.STORE / "tv/images/en-US/poster.png").write_bytes(b"")
    assert any("not a name this tool knows" in p for p in pl.load("tv", repo)[1])


def test_languages_must_have_the_same_images(repo: Path) -> None:
    (repo / pl.STORE / "tv/images/ar/tv-4.jpg").unlink()
    assert any("the languages' images differ" in p for p in pl.load("tv", repo)[1])


def test_every_graphic_names_the_art() -> None:
    sources = json.loads((STORE / "sources.json").read_text(encoding="utf-8"))
    assert sources["player/images/icon.png"]["from"] == ["apps/play-store/graphics.html", "apps/play-store/art.png"]


def test_a_changed_source_asks_for_render(repo: Path) -> None:
    sources = json.loads((repo / pl.STORE / "sources.json").read_text(encoding="utf-8"))
    sources["tv/images/en-US/tv-1.jpg"]["sha256"] = "0" * 64
    (repo / pl.STORE / "sources.json").write_text(json.dumps(sources), encoding="utf-8")
    # the sources are read from the repository root they name
    for entry in sources.values():
        for name in entry["from"]:
            src = repo / name
            src.parent.mkdir(parents=True, exist_ok=True)
            if not src.exists():
                shutil.copy(ROOT / name, src)
    problems = pl.check_sources(repo)
    assert problems == [f"{pl.STORE}/tv/images/en-US/tv-1.jpg: apps/tv/android/app/src/test/screenshots/demo/androidtv-home-en.png changed since it was made; run bash {pl.STORE}/render.sh on a Mac"]


class FakePlay(pl.Play):
    """Play's answers from a dict, and every call kept."""

    def __init__(self, live: dict[str, dict]) -> None:
        super().__init__("com.hamzalabs.maktaba.tv", "token")
        self.live = live
        self.calls: list[tuple[str, str]] = []
        self.edit = "e1"

    def call(self, method, path, body=None, *, data=None, content_type="application/json", base=pl.API, ok404=False):  # noqa: ANN001
        self.calls.append((method, path))
        if method == "GET":
            got = self.live.get(path.removeprefix("/e1"))
            if got is None and not ok404:
                raise pl.ListingError(f"404 {path}")
            return got or {}
        return {}


def _live_copy(listing: pl.Listing, details: dict) -> dict[str, dict]:
    live: dict[str, dict] = {"/details": dict(details)}
    for lang, texts in listing.texts.items():
        live[f"/listings/{lang}"] = {
            "title": texts["title"],
            "shortDescription": texts["short-description"],
            "fullDescription": texts["full-description"],
        }
        for kind, paths in listing.images[lang].items():
            live[f"/listings/{lang}/{kind}"] = {"images": [{"sha256": hashlib.sha256(p.read_bytes()).hexdigest()} for p in paths]}
    return live


def test_plan_is_empty_when_play_has_the_listing() -> None:
    listing, _ = pl.load("tv")
    details, _ = pl.load_details()
    assert pl.plan(listing, details, FakePlay(_live_copy(listing, details))) == []


def test_plan_writes_only_what_differs() -> None:
    listing, _ = pl.load("tv")
    details, _ = pl.load_details()
    live = _live_copy(listing, details)
    live["/listings/ar"]["title"] = "old"
    live["/listings/ar"]["video"] = "https://youtu.be/x"
    del live["/listings/en-US/tvBanner"]
    live["/details"]["contactEmail"] = "old@example.com"
    steps = pl.plan(listing, details, FakePlay(live))
    assert [what for what, _ in steps] == [
        "details: ['contactEmail']",
        "ar text: title",
        "en-US tvBanner: 0 on Play -> 1 from the repository",
    ]
    # a video Play has is kept, since the repository does not hold one
    assert steps[1][1][2]["video"] == "https://youtu.be/x"


def test_apply_replaces_an_image_type_whole() -> None:
    listing, _ = pl.load("tv")
    play = FakePlay({})
    pl.apply(play, [("x", ("IMAGES", "ar", "tvScreenshots", listing.images["ar"]["tvScreenshots"]))])
    assert play.calls[0] == ("DELETE", "/e1/listings/ar/tvScreenshots")
    assert play.calls[1:] == [("POST", "/e1/listings/ar/tvScreenshots?uploadType=media")] * 4


def test_workflow_pushes_every_app_keylessly() -> None:
    wf = yaml.safe_load((ROOT / ".github/workflows/play-listing.yml").read_text(encoding="utf-8"))
    on = wf.get("on", wf.get(True))
    assert "apps/play-store/**" in on["push"]["paths"]
    assert on["push"]["branches"] == ["main"]
    assert wf.get("permissions") == {"contents": "read"}
    job = wf["jobs"]["listing"]
    assert job["permissions"] == {"contents": "read", "id-token": "write"}
    assert job["strategy"]["matrix"]["app"] == list(pl.APPS)
    text = json.dumps(job)
    assert "vars.PLAY_WIF_PROVIDER" in text and "vars.PLAY_SERVICE_ACCOUNT" in text
    assert "tools/ci/play_listing.py" in text
    assert "secrets." not in text
