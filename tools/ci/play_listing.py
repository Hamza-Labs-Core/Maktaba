"""The Google Play store listings of the three Android apps, kept in apps/play-store
(docs/google-play.md, "Store listing").

    play_listing.py check
        checks every app's listing in the repository: the texts within Play's limits, every
        image of the size, format and count Play takes, the same set in every language, and
        each made image still matching its source (apps/play-store/sources.json). No network.

    play_listing.py plan APP
    play_listing.py push APP
        compares APP's listing on Google Play with the repository and prints each difference;
        push then writes them in one edit and commits it. Nothing in the repository means
        nothing on Play is touched: a language or an image type the repository does not have
        stays as Play has it. Needs PLAY_ACCESS_TOKEN, an OAuth token with the androidpublisher
        scope (play-listing.yml gets one keylessly, Workload Identity Federation).

The repository's layout, per app (player, remote, tv):

    apps/play-store/details.json                    contact email, website, default language
    apps/play-store/<app>/<lang>/title.txt          30 characters at most
    apps/play-store/<app>/<lang>/short-description.txt   80 at most
    apps/play-store/<app>/<lang>/full-description.txt    4000 at most
    apps/play-store/<app>/images/icon.png           every language's icon
    apps/play-store/<app>/images/<lang>/feature.png (or .jpg)   the feature graphic
    apps/play-store/<app>/images/<lang>/banner.png  the TV banner
    apps/play-store/<app>/images/<lang>/phone-N.jpg, tablet7-N, tablet10-N, tv-N   screenshots

<lang> is Play's language code (en-US, ar). Standard library only: it runs on the runner's
own python3.
"""

from __future__ import annotations

import hashlib
import json
import os
import re
import struct
import sys
import urllib.error
import urllib.request
from dataclasses import dataclass, field
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))

import play_release  # noqa: E402

ROOT = Path(__file__).resolve().parents[2]
STORE = "apps/play-store"
APPS = tuple(play_release.GRADLE)

TEXTS = {"title": 30, "short-description": 80, "full-description": 4000}

API = "https://androidpublisher.googleapis.com/androidpublisher/v3/applications"
UPLOAD = "https://androidpublisher.googleapis.com/upload/androidpublisher/v3/applications"


@dataclass(frozen=True)
class Kind:
    """One of Play's image types and what Play takes for it."""

    play: str  # the API's imageType
    stem: str  # the file name before -N or the extension
    many: bool  # screenshots: phone-1, phone-2...
    least: int
    most: int
    size: tuple[int, int] | None  # exact pixels, or None for a screenshot's range
    alpha: bool  # a PNG may carry alpha
    max_bytes: int


KINDS = (
    Kind("icon", "icon", False, 0, 1, (512, 512), True, 1 << 20),
    Kind("featureGraphic", "feature", False, 0, 1, (1024, 500), False, 15 << 20),
    Kind("tvBanner", "banner", False, 0, 1, (1280, 720), False, 15 << 20),
    Kind("phoneScreenshots", "phone", True, 2, 8, None, False, 8 << 20),
    Kind("sevenInchScreenshots", "tablet7", True, 0, 8, None, False, 8 << 20),
    Kind("tenInchScreenshots", "tablet10", True, 0, 8, None, False, 8 << 20),
    Kind("tvScreenshots", "tv", True, 0, 8, None, False, 8 << 20),
)
BY_STEM = {k.stem: k for k in KINDS}
_FILE = re.compile(r"^(?P<stem>[a-z0-9]+?)(?:-(?P<n>[1-9][0-9]?))?\.(?P<ext>png|jpg)$")


class ListingError(Exception):
    """A listing the repository must not hand Play, or an answer from Play."""


# ---------------------------------------------------------------------------------------------
# Images


def image_info(data: bytes) -> tuple[str, int, int, bool]:
    """(format, width, height, has alpha) of a PNG or JPEG."""
    if data[:8] == b"\x89PNG\r\n\x1a\n" and data[12:16] == b"IHDR":
        width, height, _depth, color = struct.unpack(">IIBB", data[16:26])
        # color type 4 and 6 carry alpha; a tRNS chunk gives alpha to the others
        return "png", width, height, color in (4, 6) or b"tRNS" in data[:4096]
    if data[:2] == b"\xff\xd8":
        i = 2
        while i + 9 < len(data):
            if data[i] != 0xFF:
                i += 1
                continue
            marker = data[i + 1]
            if marker in (0xD8, 0x01) or 0xD0 <= marker <= 0xD7:
                i += 2
                continue
            (length,) = struct.unpack(">H", data[i + 2 : i + 4])
            if 0xC0 <= marker <= 0xCF and marker not in (0xC4, 0xC8, 0xCC):
                height, width = struct.unpack(">HH", data[i + 5 : i + 9])
                return "jpeg", width, height, False
            i += 2 + length
        raise ListingError("a JPEG with no frame header")
    raise ListingError("neither PNG nor JPEG")


def check_image(kind: Kind, path: Path, root: Path = ROOT) -> list[str]:
    """What Play would refuse in one image."""
    rel = path.relative_to(root)
    data = path.read_bytes()
    try:
        fmt, width, height, alpha = image_info(data)
    except ListingError as e:
        return [f"{rel}: {e}"]
    problems = []
    if kind.play == "icon" and fmt != "png":
        problems.append(f"{rel}: the icon must be a PNG")
    if alpha and not kind.alpha:
        problems.append(f"{rel}: Play takes no alpha here (a JPEG, or a PNG without alpha)")
    if len(data) > kind.max_bytes:
        problems.append(f"{rel}: {len(data)} bytes, over Play's {kind.max_bytes}")
    if kind.size and (width, height) != kind.size:
        problems.append(f"{rel}: {width}x{height}, Play wants {kind.size[0]}x{kind.size[1]}")
    if kind.size is None:
        short, long = sorted((width, height))
        if short < 320 or long > 3840:
            problems.append(f"{rel}: {width}x{height}, each side must be 320 to 3840")
        elif long > 2 * short:
            problems.append(f"{rel}: {width}x{height}, the long side over twice the short side")
        if kind.play == "tvScreenshots" and width < height:
            problems.append(f"{rel}: a TV screenshot must be landscape")
    return problems


@dataclass
class Listing:
    """One app's listing in the repository."""

    app: str
    texts: dict[str, dict[str, str]] = field(default_factory=dict)  # lang -> field -> text
    images: dict[str, dict[str, list[Path]]] = field(default_factory=dict)  # lang -> type -> files


def languages(app: str, root: Path = ROOT) -> list[str]:
    base = root / STORE / app
    return sorted(p.name for p in base.iterdir() if p.is_dir() and p.name != "images")


def load(app: str, root: Path = ROOT) -> tuple[Listing, list[str]]:
    """APP's listing and what is wrong with it."""
    problems: list[str] = []
    listing = Listing(app)
    base = root / STORE / app
    if not base.is_dir():
        return listing, [f"{STORE}/{app}: missing"]
    langs = languages(app, root)
    if "en-US" not in langs:
        problems.append(f"{STORE}/{app}: no en-US listing")
    icon = base / "images" / "icon.png"
    for lang in langs:
        texts = {}
        for name, most in TEXTS.items():
            path = base / lang / f"{name}.txt"
            if not path.is_file():
                problems.append(f"{STORE}/{app}/{lang}/{name}.txt: missing")
                continue
            text = path.read_text(encoding="utf-8").strip()
            if not text:
                problems.append(f"{STORE}/{app}/{lang}/{name}.txt: empty")
            if len(text) > most:
                problems.append(f"{STORE}/{app}/{lang}/{name}.txt: {len(text)} characters, Play's limit is {most}")
            if name != "full-description" and "\n" in text:
                problems.append(f"{STORE}/{app}/{lang}/{name}.txt: one line only")
            texts[name] = text
        listing.texts[lang] = texts

        found: dict[str, dict[int, Path]] = {}
        if icon.is_file():
            found["icon"] = {1: icon}
        folder = base / "images" / lang
        for path in sorted(folder.iterdir()) if folder.is_dir() else []:
            m = _FILE.match(path.name)
            kind = BY_STEM.get(m["stem"]) if m else None
            if not m or kind is None or kind.play == "icon" or bool(m["n"]) != kind.many:
                problems.append(f"{path.relative_to(root)}: not a name this tool knows")
                continue
            slot = found.setdefault(kind.play, {})
            n = int(m["n"] or 1)
            if n in slot:
                problems.append(f"{path.relative_to(root)}: a second {kind.stem} {n}")
            slot[n] = path
        images: dict[str, list[Path]] = {}
        for kind in KINDS:
            slot = found.get(kind.play, {})
            if sorted(slot) != list(range(1, len(slot) + 1)):
                problems.append(f"{STORE}/{app}/images/{lang}: {kind.stem}-N must count 1, 2, 3... with no gap")
            if slot and not kind.least <= len(slot) <= kind.most:
                problems.append(f"{STORE}/{app}/images/{lang}: {len(slot)} {kind.stem}, Play takes {kind.least} to {kind.most}")
            if slot:
                images[kind.play] = [slot[n] for n in sorted(slot)]
                for path in images[kind.play]:
                    problems += check_image(kind, path, root)
        listing.images[lang] = images
    shapes = {lang: {k: len(v) for k, v in imgs.items()} for lang, imgs in listing.images.items()}
    if len({json.dumps(s, sort_keys=True) for s in shapes.values()}) > 1:
        problems.append(f"{STORE}/{app}: the languages' images differ: {shapes}")
    return listing, problems


def load_details(root: Path = ROOT) -> tuple[dict[str, str], list[str]]:
    path = root / STORE / "details.json"
    details = json.loads(path.read_text(encoding="utf-8"))
    problems = []
    allowed = {"defaultLanguage", "contactEmail", "contactWebsite", "contactPhone"}
    for key in details:
        if key not in allowed:
            problems.append(f"{STORE}/details.json: {key} is not one of {sorted(allowed)}")
    if "@" not in details.get("contactEmail", ""):
        problems.append(f"{STORE}/details.json: Play needs a contact email")
    return details, problems


def check_sources(root: Path = ROOT) -> list[str]:
    """Each made image's source unchanged since render.sh made it."""
    sources = json.loads((root / STORE / "sources.json").read_text(encoding="utf-8"))
    problems = []
    for made, entry in sources.items():
        if not (root / STORE / made).is_file():
            problems.append(f"{STORE}/sources.json: {made} is not there; run bash {STORE}/render.sh")
            continue
        srcs = [root / f for f in entry["from"]]
        digest = hashlib.sha256(b"".join(f.read_bytes() for f in srcs if f.is_file())).hexdigest()
        if not all(f.is_file() for f in srcs) or digest != entry["sha256"]:
            problems.append(f"{STORE}/{made}: {' or '.join(entry['from'])} changed since it was made; run bash {STORE}/render.sh on a Mac")
    for path in (root / STORE).glob("*/images/**/*"):
        rel = str(path.relative_to(root / STORE))
        if path.is_file() and rel not in sources:
            problems.append(f"{STORE}/{rel}: not made by render.sh (not in sources.json)")
    return problems


def check(root: Path = ROOT) -> list[str]:
    problems = []
    for app in APPS:
        problems += load(app, root)[1]
    problems += load_details(root)[1]
    problems += check_sources(root)
    return problems


# ---------------------------------------------------------------------------------------------
# Google Play


HINTS = {
    401: "the token was refused: play-listing.yml's Google sign-in did not give a usable token",
    403: (
        "the service account may not change this app's store listing: in Play Console, Users and "
        "permissions, give it 'Manage store presence' for the app (docs/google-play.md)"
    ),
    404: "Play has no app with this package: create it in Play Console first (docs/google-play.md)",
}


class Play:
    """The Play Developer API's edits, with an OAuth token."""

    def __init__(self, package: str, token: str) -> None:
        self.package = package
        self.token = token
        self.edit = ""

    def call(self, method: str, path: str, body: object | None = None, *, data: bytes | None = None,
             content_type: str = "application/json", base: str = API, ok404: bool = False) -> dict:
        url = f"{base}/{self.package}/edits{path}"
        if body is not None:
            data = json.dumps(body).encode()
        req = urllib.request.Request(url, data=data, method=method)
        req.add_header("Authorization", f"Bearer {self.token}")
        if data is not None:
            req.add_header("Content-Type", content_type)
        try:
            with urllib.request.urlopen(req, timeout=120) as resp:
                raw = resp.read()
        except urllib.error.HTTPError as e:
            if ok404 and e.code == 404:
                return {}
            detail = e.read().decode(errors="replace")[:600]
            hint = HINTS.get(e.code, "")
            raise ListingError(f"{method} {path or '/'}: HTTP {e.code}: {detail}" + (f"\n  {hint}" if hint else "")) from None
        return json.loads(raw) if raw.strip() else {}

    def open(self) -> None:
        self.edit = self.call("POST", "", {})["id"]

    def at(self, path: str) -> str:
        return f"/{self.edit}{path}"

    def discard(self) -> None:
        if self.edit:
            self.call("DELETE", self.at(""), ok404=True)
            self.edit = ""


def plan(listing: Listing, details: dict[str, str], play: Play) -> list[tuple[str, object]]:
    """The writes that make Play's listing the repository's: (what, how) pairs."""
    steps: list[tuple[str, object]] = []
    live = play.call("GET", play.at("/details"))
    want = {k: v for k, v in details.items() if live.get(k) != v}
    if want:
        steps.append((f"details: {sorted(want)}", ("PATCH", play.at("/details"), want)))
    for lang, texts in listing.texts.items():
        have = play.call("GET", play.at(f"/listings/{lang}"), ok404=True)
        body = {
            "language": lang,
            "title": texts["title"],
            "shortDescription": texts["short-description"],
            "fullDescription": texts["full-description"],
        }
        changed = [k for k in ("title", "shortDescription", "fullDescription") if have.get(k, "") != body[k]]
        if changed:
            if have.get("video"):
                body["video"] = have["video"]
            steps.append((f"{lang} text: {', '.join(changed)}", ("PUT", play.at(f"/listings/{lang}"), body)))
        for kind, paths in listing.images[lang].items():
            live_imgs = play.call("GET", play.at(f"/listings/{lang}/{kind}"), ok404=True).get("images", [])
            have_sha = [i.get("sha256", "") for i in live_imgs]
            want_sha = [hashlib.sha256(p.read_bytes()).hexdigest() for p in paths]
            if have_sha != want_sha:
                steps.append((f"{lang} {kind}: {len(have_sha)} on Play -> {len(paths)} from the repository",
                              ("IMAGES", lang, kind, paths)))
    return steps


def apply(play: Play, steps: list[tuple[str, object]]) -> None:
    for _what, how in steps:
        if how[0] == "IMAGES":
            _, lang, kind, paths = how
            play.call("DELETE", play.at(f"/listings/{lang}/{kind}"), ok404=True)
            for path in paths:
                ctype = "image/png" if path.suffix == ".png" else "image/jpeg"
                play.call("POST", play.at(f"/listings/{lang}/{kind}") + "?uploadType=media",
                          data=path.read_bytes(), content_type=ctype, base=UPLOAD)
        else:
            method, path, body = how
            play.call(method, path, body)


def run(app: str, write: bool) -> int:
    listing, problems = load(app)
    details, more = load_details()
    problems += more
    if problems:
        for p in problems:
            print(f"::error::{p}")
        return 1
    token = os.environ.get("PLAY_ACCESS_TOKEN", "")
    if not token:
        print("::error::PLAY_ACCESS_TOKEN is not set", file=sys.stderr)
        return 1
    play = Play(play_release.package(app), token)
    play.open()
    try:
        steps = plan(listing, details, play)
        if not steps:
            print(f"{app}: Google Play has the repository's listing; nothing to change")
            play.discard()
            return 0
        for what, _ in steps:
            print(f"{app}: {what}")
        if not write:
            print(f"{app}: {len(steps)} change(s) planned, none written (plan)")
            play.discard()
            return 0
        apply(play, steps)
        play.call("POST", play.at(":commit"))
        play.edit = ""
        print(f"{app}: {len(steps)} change(s) committed to Google Play")
        return 0
    except BaseException:
        try:
            play.discard()
        except ListingError:
            pass
        raise


def main(argv: list[str]) -> int:
    if argv[:1] == ["check"] and len(argv) == 1:
        problems = check()
        for p in problems:
            print(f"::error::{p}")
        if not problems:
            print(f"play listings: {', '.join(APPS)} ok")
        return 1 if problems else 0
    if len(argv) == 2 and argv[0] in ("plan", "push") and argv[1] in APPS:
        try:
            return run(argv[1], argv[0] == "push")
        except ListingError as e:
            print(f"::error::{argv[1]}: {e}")
            return 1
    print(__doc__, file=sys.stderr)
    return 2


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
