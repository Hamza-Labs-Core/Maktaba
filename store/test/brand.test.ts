// The store's look (brand/build.ts): maktaba.tv's tokens, fonts and shell published under
// /brand/, self-hosted, dark first with light, and small enough for a Worker's page.
import { gzipSync } from "node:zlib";
import { describe, expect, it } from "vitest";
import { ART, FONTS, adminCss, brandCss, brandFiles, consoleCss, themedTokens } from "../brand/build";

describe("the store's brand files", () => {
  const css = brandCss();
  const files = brandFiles();
  const names = files.map((f) => f.fileName);

  it("publishes every font brand.css names, and only from /brand/ (no third-party request)", () => {
    const urls = [...css.matchAll(/url\("?([^")]+)"?\)/g)].map((m) => m[1]!).filter((u) => !u.startsWith("#"));
    expect(urls.length).toBeGreaterThan(0);
    for (const u of urls) {
      expect(u).toMatch(/^\/brand\//);
      expect(names).toContain(u.slice(1));
    }
    for (const f of FONTS) expect(names).toContain(`brand/fonts/${f}.woff2`);
    for (const f of ART) expect(names).toContain(`brand/art/${f}`);
    expect(names).toContain("brand/fonts/OFL.txt");
    expect(names).toEqual(expect.arrayContaining(["favicon.ico", "brand/icon.svg", "brand/card-en.png", "brand/card-ar.png"]));
  });

  it("is the site's tokens and shell: brass accent, Maktaba Text and the display face, dark on :root", () => {
    expect(css).toMatch(/--color-brand-500: ?#E3B252/);
    expect(css).toMatch(/--site-type-family: ?Maktaba Text/);
    expect(css).toContain(".site-header");
    expect(css).toContain(".wordmark");
    expect(css).toMatch(/:root\{color-scheme: ?dark/);
  });

  it("follows the system's light unless the console chose dark, and the console's light always", () => {
    const t = themedTokens(
      ":root{color-scheme:dark}\n@media (prefers-color-scheme: light) {\n  :root {\n    color-scheme: light;\n  }\n}\n",
    );
    expect(t).toContain(':root:not([data-theme="dark"])');
    expect(t).toContain(':root[data-theme="light"] {\n    color-scheme: light;');
    expect(css).toMatch(/:root\[data-theme="light"\]\{color-scheme: ?light/);
  });

  it("stays light: the stylesheet under 10 KB gzipped, the cards under 250 KB", () => {
    expect(gzipSync(css).length).toBeLessThan(10 * 1024);
    // the console's layout and the admin pages' layer are apart: the public pages never load them
    expect(names).toContain("brand/console.css");
    expect(names).toContain("brand/admin.css");
    expect(css).not.toContain(".admin-layout");
    expect(consoleCss()).toContain(".admin-layout");
    // the queue and the review guide are the admin pages' alone: the portal never loads them
    expect(consoleCss()).not.toMatch(/\.queue\b|\.why-pill|\.filter-bar/);
    expect(adminCss()).toMatch(/\.queue\b/);
    expect(gzipSync(consoleCss()).length).toBeLessThan(10 * 1024);
    expect(gzipSync(adminCss()).length).toBeLessThan(10 * 1024);
    for (const f of files.filter((x) => x.fileName.endsWith(".png"))) expect(f.source.length).toBeLessThan(250 * 1024);
    // the illustration's largest file in the formats browsers take first, and in the fallback
    const art = (ext: string) => Math.max(...files.filter((x) => x.fileName.startsWith("brand/art/") && x.fileName.endsWith(ext)).map((x) => x.source.length));
    expect(art(".avif")).toBeLessThan(40 * 1024);
    expect(art(".webp")).toBeLessThan(60 * 1024);
    expect(art(".jpg")).toBeLessThan(90 * 1024);
  });
});
