// The hero illustration (scripts/art.mjs): the committed files are the master's own picture at
// every width, light and without metadata, and the pages draw it sized, unmirrored and first.
import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import { test } from "node:test";
import sharp from "sharp";
import { ART_DIR, ART_FORMATS, ART_SIZE, ART_WIDTHS, MASTER, artName, artPicture } from "./art.mjs";
import { ART_SLOT, PKG, parsePage } from "./build.mjs";
import { homePage } from "./home.mjs";
import { bLinks, shellAssets } from "./shell.mjs";

/** The largest file of each format: a hand-made page weighs 500 KB in all (lighthouserc.json). */
const BUDGET = { avif: 40 * 1024, webp: 60 * 1024, jpg: 90 * 1024 };

test("every width in every format: the master's shape, no metadata, under the budget", async () => {
  const master = await sharp(MASTER).metadata();
  assert.deepEqual([master.width, master.height], [ART_SIZE.width, ART_SIZE.height]);
  const names = ART_WIDTHS.flatMap((w) => Object.keys(ART_FORMATS).map((f) => artName(w, f)));
  assert.deepEqual(fs.readdirSync(ART_DIR).sort(), names.sort());
  for (const w of ART_WIDTHS)
    for (const f of Object.keys(ART_FORMATS)) {
      const file = path.join(ART_DIR, artName(w, f));
      const m = await sharp(file).metadata();
      assert.equal(m.width, w, file);
      assert.equal(m.height, Math.round((w * ART_SIZE.height) / ART_SIZE.width), file);
      assert.ok(!m.exif && !m.xmp && !m.icc, `${file}: metadata`);
      assert.ok(fs.statSync(file).size < BUDGET[f], `${file}: over ${BUDGET[f]} bytes`);
    }
});

test("the colours are the master's: no file strays from it by more than a level or two", async () => {
  const mean = async (file) =>
    (await sharp(file).removeAlpha().stats()).channels.map((c) => c.mean);
  const want = await mean(MASTER);
  for (const w of ART_WIDTHS)
    for (const f of Object.keys(ART_FORMATS))
      (await mean(path.join(ART_DIR, artName(w, f)))).forEach((v, i) =>
        assert.ok(Math.abs(v - want[i]) < 2, `${artName(w, f)}: channel ${i} ${v}, not ${want[i]}`)
      );
});

test("a head's illustration is sized, decorative, unmirrored and fetched first; hashed names", () => {
  const html = artPicture(shellAssets().art, { sizes: "100vw" });
  assert.match(html, /<picture class="hero-art" data-nomirror>/);
  assert.match(html, / width="1365" height="1024" alt="" data-nomirror fetchpriority="high"/);
  assert.doesNotMatch(html, /loading=/);
  for (const f of Object.keys(ART_FORMATS))
    for (const w of ART_WIDTHS)
      assert.match(html, new RegExp(`/assets/arch-${w}-[\\w-]{10}\\.${f} ${w}w`));
});

test("the home page draws it in the hero (first) and the privacy band (lazy); each 404 has its place", () => {
  for (const lang of ["en", "ar"]) {
    const html = homePage(lang, { links: bLinks(() => true), resolves: () => true }).body;
    const [hero, stays, ...rest] = html.match(/<picture class="hero-art"[\s\S]*?<\/picture>/g);
    assert.match(hero, /fetchpriority="high"/);
    assert.match(stays, /loading="lazy"/);
    assert.equal(rest.length, 0);
    const file = `${lang === "ar" ? "ar/" : ""}404.html`;
    const page = parsePage(fs.readFileSync(path.join(PKG, "src/pages", file), "utf8"), file);
    assert.equal(page.body.split(ART_SLOT).length, 2, file);
  }
});
