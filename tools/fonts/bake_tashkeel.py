#!/usr/bin/env python3
# /// script
# requires-python = ">=3.11"
# dependencies = ["fonttools==4.60.1", "brotli==1.1.0", "uharfbuzz==0.51.6"]
# ///
"""Makes the subtitle font "Maktaba Tashkeel" from Tashkeel Kitab.

Tashkeel Kitab (https://github.com/ieasybooks/tashkeel-kitab, outlines under the SIL Open Font
License 1.1) adds vowel marks to plain Arabic while it draws it. A subtitle's style can choose a
font but none of its features (`::cue` takes no font-feature-settings or font-palette, and the
native players have no such setting), so what Maktaba wants of it is made its default here:

- ss01: no mark for the word's ending, which the font gets wrong most often;
- the marks in the text's own colour (no COLR / CPAL tables).

The license keeps only the names "Scheherazade" and "SIL"; a changed font still gets a name of
its own.

    uv run tools/fonts/bake_tashkeel.py TashkeelKitab.ttf --out DIR

writes MaktabaTashkeel.ttf, MaktabaTashkeel.ttfgz (the same gzipped: Android reads no WOFF2, and
its build tools unpack an asset named .gz) and MaktabaTashkeel.woff2, after checking on sample text that the new
font draws what the source draws with ss01 on.
"""

from __future__ import annotations

import argparse
import gzip
import hashlib
import sys
from pathlib import Path

import uharfbuzz as hb
from fontTools.ttLib import TTFont

#: v2.200, https://tashkeel-kitab.ieasybooks.com/TashkeelKitab.ttf
SOURCE_SHA256 = "fcaffa6131604704b3828f4beb553121625a54864387d8df40cc942cdb040c5c"
FAMILY = "Maktaba Tashkeel"
POSTSCRIPT = "MaktabaTashkeel-Regular"
ENDINGS = "ss01"
#: the web app serves it beside the font, and the font carries it
LICENSE = Path(__file__).parents[2] / "web/public/licenses/OFL-MaktabaTashkeel.txt"


def bake(src: Path) -> TTFont:
    font = TTFont(src)
    gsub = font["GSUB"].table
    records = gsub.FeatureList.FeatureRecord
    hide = {
        i for r in records if r.FeatureTag == ENDINGS for i in r.Feature.LookupListIndex
    }
    if not hide:
        raise SystemExit(f"the font has no {ENDINGS}")
    # calt is always on, and shapers run it in the same step as the ssNN features. Latin's too:
    # a line that begins with a Latin word may be shaped as Latin whole.
    for record in records:
        if record.FeatureTag == "calt":
            feature = record.Feature
            feature.LookupListIndex = sorted({*feature.LookupListIndex, *hide})
            feature.LookupCount = len(feature.LookupListIndex)
    for table in ("COLR", "CPAL", "FFTM"):
        if table in font:
            del font[table]
    names = font["name"]
    version = names.getDebugName(5)
    notice = LICENSE.read_text(encoding="utf-8")
    for record in list(names.names):
        new = {
            0: notice[
                notice.index("Copyright") : notice.index(
                    "\n\n", notice.index("Copyright")
                )
            ],
            1: FAMILY,
            3: f"{version};MKTB;{POSTSCRIPT}",
            4: f"{FAMILY} Regular",
            6: POSTSCRIPT,
            13: notice,
            16: FAMILY,
        }.get(record.nameID)
        if new:
            names.setName(
                new, record.nameID, record.platformID, record.platEncID, record.langID
            )
    return font


def shaped(
    data: bytes, text: str, features: dict[str, bool]
) -> list[tuple[int, int, int, int]]:
    font = hb.Font(hb.Face(data))
    out = []
    for line in filter(str.strip, text.splitlines()):
        buf = hb.Buffer()
        buf.add_str(line)
        buf.guess_segment_properties()
        hb.shape(font, buf, features)
        out += [
            (i.codepoint, p.x_advance, p.x_offset, p.y_offset)
            for i, p in zip(buf.glyph_infos, buf.glyph_positions, strict=True)
        ]
    return out


def main() -> int:
    ap = argparse.ArgumentParser(
        description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter
    )
    ap.add_argument("source", type=Path)
    ap.add_argument("--out", type=Path, required=True)
    ap.add_argument(
        "--sample", type=Path, help="UTF-8 Arabic text to check on, a line at a time"
    )
    a = ap.parse_args()
    raw = a.source.read_bytes()
    if (got := hashlib.sha256(raw).hexdigest()) != SOURCE_SHA256:
        raise SystemExit(f"{a.source} is not the font this was made for (sha256 {got})")
    font = bake(a.source)
    a.out.mkdir(parents=True, exist_ok=True)
    ttf = a.out / "MaktabaTashkeel.ttf"
    font.save(ttf)
    text = a.sample.read_text(encoding="utf-8") if a.sample else SAMPLE
    new = ttf.read_bytes()
    want = shaped(raw, text, {ENDINGS: True})
    if shaped(new, text, {}) != want:
        raise SystemExit(
            f"the new font does not draw the sample as the source with {ENDINGS} does"
        )
    if shaped(raw, text, {}) == want:
        raise SystemExit(f"{ENDINGS} changes nothing in the sample: it proves nothing")
    (a.out / "MaktabaTashkeel.ttfgz").write_bytes(gzip.compress(new, 9, mtime=0))
    font.flavor = "woff2"
    font.save(a.out / "MaktabaTashkeel.woff2")
    print(
        f"{ttf}: {len(want)} glyphs of the sample as the source draws them with {ENDINGS}"
    )
    return 0


SAMPLE = """\
Maktaba (مكتبة): شاهد جهازك الرئيسي من هاتفك
السلام عليكم ورحمة الله وبركاته
ثم ننتقل إلى الدرس التالي في هذا الباب
كتب الطالب الدرس في الدفتر وقرأ المعلم الكتاب
ذهب الرجل إلى السوق واشترى لأهله ما يحتاجون إليه
"""

if __name__ == "__main__":
    sys.exit(main())
