// The store's look, from maktaba.tv's own sources (nothing copied, nothing moved): the vite
// build of the console (console/vite.config.ts) publishes these files under /brand/ beside the
// console, and both the console and the Worker's listing pages (web/shell.ts) load them.
//
//   brand/brand.css   the site's tokens (web/packages/website/design/site-tokens.css, generated
//                     from web/design-system/tokens), its @font-face rules (design/fonts.css),
//                     its shell (design/shell.css), then the store's own layer (store.css here)
//   brand/fonts/*     Maktaba Text 400 and 600 and Maktaba Display 700, Latin and Arabic files
//                     (static/fonts) with their OFL licences, self-hosted so the pages' CSP stays 'self'
//   brand/console.css the signed-in console's layout (console.css here), loaded by index.html and admin.html
//   brand/admin.css   the admin pages' own layer (admin.css here), loaded by admin.html only
//   brand/icon.svg    the app icon (static/icon.svg): the wordmark's mark and the favicon
//   brand/art/*       the front page's illustration (src/art, made by the site's scripts/art.mjs)
//   favicon.ico       the app icon at 16, 32 and 48 px (web/public), for what asks for /favicon.ico
//   brand/card-*.png  the social cards (made by scripts/cards.mjs here, committed)
//
// Dark is the default as on maktaba.tv; light follows the system. The console's theme button
// sets data-theme on <html>, so the light block is also keyed to [data-theme="light"] and the
// system's light is ignored under [data-theme="dark"].
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";
import type { Plugin } from "vite";

const HERE = path.dirname(fileURLToPath(import.meta.url));
export const WEBSITE = path.resolve(HERE, "../../web/packages/website");
const DESIGN = path.join(WEBSITE, "design");

/** The font files the store publishes: the text face's two weights and the display face. */
export const FONTS = [
  "maktaba-text-400-latin",
  "maktaba-text-400-arabic",
  "maktaba-text-600-latin",
  "maktaba-text-600-arabic",
  "maktaba-display-700-latin",
  "maktaba-display-700-arabic",
];

/** The hero illustration's files (web/packages/website/src/art): AVIF, WebP and JPEG by width. */
export const ART = [480, 768, 1200, 1365].flatMap((w) => ["avif", "webp", "jpg"].map((ext) => `arch-${w}.${ext}`));

/** The fonts a page preloads, by language (as maktaba.tv's shell does: an Arabic page sets
 * Latin names and numbers too). */
export const PRELOAD: Record<"en" | "ar", string[]> = {
  en: ["maktaba-text-400-latin", "maktaba-text-600-latin"],
  ar: ["maktaba-text-400-arabic", "maktaba-text-600-arabic", "maktaba-text-400-latin", "maktaba-text-600-latin"],
};

/** site-tokens.css with the console's data-theme: light under the system's light unless the
 * page chose dark, and light whenever the page chose light. */
export function themedTokens(css: string): string {
  const m = /@media \(prefers-color-scheme: light\) \{\s*:root \{([\s\S]*?)\}\s*\}/.exec(css);
  if (!m) throw new Error("site-tokens.css: no light block under prefers-color-scheme: light");
  const light = m[1] ?? "";
  return (
    css.slice(0, m.index) +
    `@media (prefers-color-scheme: light) {\n  :root:not([data-theme="dark"]) {${light}}\n}\n:root[data-theme="light"] {${light}}` +
    css.slice(m.index + m[0].length)
  );
}

/** fonts.css with its URLs pointing at /brand/fonts/. */
export function storeFonts(css: string): string {
  const out = css.replace(/url\("\.\.\/static\/fonts\/([a-z0-9-]+)\.woff2"\)/g, (_, name: string) => {
    if (!FONTS.includes(name)) throw new Error(`design/fonts.css: ${name} is not one of the store's fonts`);
    return `url("/brand/fonts/${name}.woff2")`;
  });
  if (/url\("?\.\.\//.test(out)) throw new Error("design/fonts.css: a URL the store does not publish");
  return out;
}

/** Comments out, runs of white space folded: the stylesheet is the same rules, smaller. */
export function minify(css: string): string {
  return css
    .replace(/\/\*[\s\S]*?\*\//g, "")
    .replace(/\s+/g, " ")
    .replace(/\s*([{};,>])\s*/g, "$1")
    .replace(/;}/g, "}")
    .trim();
}

/** brand.css: the site's tokens, fonts and shell, then the store's layer. */
export function brandCss(): string {
  const read = (f: string) => fs.readFileSync(f, "utf8");
  return minify(
    [
      themedTokens(read(path.join(DESIGN, "site-tokens.css"))),
      storeFonts(read(path.join(DESIGN, "fonts.css"))),
      read(path.join(DESIGN, "shell.css")),
      read(path.join(HERE, "store.css")),
    ].join("\n"),
  );
}

/** console.css: the signed-in console's layout, loaded after brand.css by both of the console's pages. */
export function consoleCss(): string {
  return minify(fs.readFileSync(path.join(HERE, "console.css"), "utf8"));
}

/** admin.css: the admin pages' layer, loaded after console.css by admin.html only. */
export function adminCss(): string {
  return minify(fs.readFileSync(path.join(HERE, "admin.css"), "utf8"));
}

/** Every file under /brand/, and /favicon.ico, as { fileName, source } (fileName relative to the console's dist). */
export function brandFiles(): { fileName: string; source: string | Uint8Array }[] {
  return [
    { fileName: "brand/brand.css", source: brandCss() },
    { fileName: "brand/console.css", source: consoleCss() },
    { fileName: "brand/admin.css", source: adminCss() },
    ...FONTS.map((f) => ({ fileName: `brand/fonts/${f}.woff2`, source: fs.readFileSync(path.join(WEBSITE, `static/fonts/${f}.woff2`)) })),
    ...["OFL.txt", "OFL-Amiri.txt"].map((f) => ({
      fileName: `brand/fonts/${f}`,
      source: fs.readFileSync(path.join(WEBSITE, `static/fonts/${f}`)),
    })),
    ...ART.map((f) => ({ fileName: `brand/art/${f}`, source: fs.readFileSync(path.join(WEBSITE, "src/art", f)) })),
    { fileName: "brand/icon.svg", source: fs.readFileSync(path.join(WEBSITE, "static/icon.svg")) },
    { fileName: "favicon.ico", source: fs.readFileSync(path.resolve(WEBSITE, "../../public/favicon.ico")) },
    ...["en", "ar"].map((l) => ({ fileName: `brand/card-${l}.png`, source: fs.readFileSync(path.join(HERE, `card-${l}.png`)) })),
  ];
}

/** The vite plugin: publishes brandFiles() with the console's build. */
export function brandPlugin(): Plugin {
  return {
    name: "maktaba-store-brand",
    generateBundle() {
      for (const f of brandFiles()) this.emitFile({ type: "asset", fileName: f.fileName, source: f.source });
    },
  };
}
