#!/usr/bin/env node
// The hero illustration: a brass arch lit from above over an open book, on deep navy
// (design/art/arch-book-hero.png, 1365×1024). maktaba.tv draws it on the home page and the 404,
// plugins.maktaba.tv on its front page (store/brand/build.ts reads the same files), and both
// sites' social cards carry it.
//
//   node scripts/art.mjs            writes src/art/arch-<width>.{avif,webp,jpg} from the master
//
// The files are resized and encoded, nothing else: no recolouring, no crop, no metadata. AVIF is
// 4:4:4, so the thin brass lines keep their colour. They are committed; the build only copies
// them (shell.mjs's shellAssets, under content-hashed names).

import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

const HERE = path.dirname(fileURLToPath(import.meta.url));
const PKG = path.resolve(HERE, "..");
export const MASTER = path.join(PKG, "design/art/arch-book-hero.png");
export const ART_DIR = path.join(PKG, "src/art");

/** The illustration's own size, which every <img> of it declares (CLS 0). */
export const ART_SIZE = { width: 1365, height: 1024 };
export const ART_WIDTHS = [480, 768, 1200, 1365];
export const ART_FORMATS = {
  avif: { quality: 65, effort: 6, chromaSubsampling: "4:4:4" },
  webp: { quality: 88, effort: 6, smartSubsample: true },
  jpg: { quality: 84, mozjpeg: true, chromaSubsampling: "4:4:4" },
};
export const artName = (width, format) => `arch-${width}.${format}`;

/** The widest box each place draws the whole picture in (design/shell.css, `.hero-art`;
 * design/site.css, `.hero .stage` and `.stays`), for `sizes`. */
export const ART_SIZES = {
  // the home hero: four thirds of the stage's width, whose height it fills
  home: "(min-width: 608px) 768px, calc(133vw - 43px)",
  // the 404: beside the text from 768 px (a square crop, 3:4 under 1024 px), under it below
  lost: "(min-width: 1024px) 632px, (min-width: 768px) 560px, calc(100vw - 32px)",
  // the home page's privacy band, from 1024 px (a 3:4 crop)
  stays: "490px",
};

/**
 * The illustration as a <picture>: AVIF, then WebP, then JPEG, at every width, with its own
 * width and height. `files[format][width]` are the published paths. It is a decoration (alt="")
 * and symmetric, so it never mirrors. Above the fold it is fetched first (`eager`); below it,
 * lazily.
 */
export function artPicture(files, { sizes, eager = true, className = "hero-art" }) {
  const set = (f) => ART_WIDTHS.map((w) => `${files[f][w]} ${w}w`).join(", ");
  const load = eager ? 'fetchpriority="high"' : 'loading="lazy"';
  return `<picture class="${className}" data-nomirror><source type="image/avif" srcset="${set("avif")}" sizes="${sizes}" /><source type="image/webp" srcset="${set("webp")}" sizes="${sizes}" /><img src="${files.jpg[768]}" srcset="${set("jpg")}" sizes="${sizes}" width="${ART_SIZE.width}" height="${ART_SIZE.height}" alt="" data-nomirror ${load} decoding="async" /></picture>`;
}

async function main() {
  const { default: sharp } = await import("sharp");
  fs.mkdirSync(ART_DIR, { recursive: true });
  await Promise.all(
    ART_WIDTHS.flatMap((width) =>
      Object.entries(ART_FORMATS).map(async ([format, options]) => {
        const out = path.join(ART_DIR, artName(width, format));
        const image = sharp(MASTER).removeAlpha().resize({ width });
        const { size } = await image[format === "jpg" ? "jpeg" : format](options).toFile(out);
        console.log(`${path.relative(PKG, out)}: ${size} bytes`);
      })
    )
  );
}

if (import.meta.url === `file://${process.argv[1]}`) await main();
