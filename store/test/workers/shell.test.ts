// The listing pages in maktaba.tv's shell: the wordmark to maktaba.tv, Plugins, Developers, Help
// and Download, the Sign in action, the language switch, English left to right and Arabic right to left, the empty catalogue in both
// languages, the social card, and a CSP that names only this origin for style, fonts and images.
import { describe, expect, it } from "vitest";
import { exports } from "cloudflare:workers";

const get = (path: string) => (exports as unknown as { default: Fetcher }).default.fetch(`https://plugins.maktaba.tv${path}`);

describe("the listing pages' shell", () => {
  it("English: the wordmark, the nav to maktaba.tv, the empty catalogue and the card", async () => {
    const res = await get("/");
    const html = await res.text();
    expect(html).toContain('<html lang="en" dir="ltr">');
    expect(html).toMatch(/<a class="mark" href="https:\/\/maktaba\.tv\/"[^>]*><span class="wordmark">/);
    expect(html).toContain('<span class="wm-name">Maktaba</span>');
    expect(html).toContain('href="https://maktaba.tv/help/"');
    expect(html).toContain('href="https://maktaba.tv/download/"');
    const nav = html.slice(html.indexOf('<nav class="nav"'), html.indexOf("</nav>"));
    expect([...nav.matchAll(/<a href="([^"]+)"[^>]*>([^<]+)/g)].map((m) => [m[1], m[2]!.trim()])).toEqual([
      ["/", "Plugins"],
      ["/developers", "Developers"],
      ["https://maktaba.tv/help/", "Help"],
      ["https://maktaba.tv/download/", "Download"],
    ]);
    expect(nav).toContain('<a href="/" aria-current="page">');
    // Sign in is the bar's action, after the nav and before the language switch (the page is
    // cached publicly, so it never shows Account)
    expect(html).toMatch(/<\/nav>\s*<a class="button quiet signin" href="\/signin">Sign in<\/a>\s*<a class="lang-switch"/);
    expect(html).not.toContain('href="/account"');
    expect(html).toContain('<a class="lang-switch" href="/ar" hreflang="ar"');
    expect(html).toContain('<link rel="stylesheet" href="/brand/brand.css">');
    expect(html).toContain('<link rel="icon" href="/brand/icon.svg"');
    expect(html).toContain('content="https://plugins.maktaba.tv/brand/card-en.png"');
    expect(html).toContain('<meta name="theme-color" content="#0B111C"');
    // the catalogue is empty in a test store: what plugins are, and that it opens soon
    expect(html).toContain('id="opening"');
    // the hero illustration: every format and width from this origin, sized, first to load
    expect(html).toContain('<picture class="hero-art" data-nomirror>');
    expect(html).toMatch(/<img src="\/brand\/art\/arch-768\.jpg"[^>]* width="1365" height="1024" alt=""[^>]* fetchpriority="high"/);
    expect(html).not.toContain('loading="lazy"');
    expect(html).not.toContain("390V366");
    expect(html).toContain("The catalogue opens soon");
    expect(html).toContain("What a plugin is");
    expect(html).toContain('class="site-footer"');
    expect(html).not.toContain("<script");
    const csp = res.headers.get("Content-Security-Policy") ?? "";
    expect(csp).toContain("default-src 'none'");
    expect(csp).toContain("font-src 'self'");
    expect(csp).toContain("style-src 'self' 'unsafe-inline'");
    expect(csp).not.toMatch(/https:\/\/(?!plugins-cdn\.maktaba\.tv)/);
  });

  it("Arabic: right to left, the Arabic wordmark, maktaba.tv's Arabic pages and the empty catalogue", async () => {
    const html = await (await get("/ar")).text();
    expect(html).toContain('<html lang="ar" dir="rtl">');
    expect(html).toContain('<span class="wm-name">مكتبة</span>');
    expect(html).toContain('<span class="wm-store">الإضافات</span>');
    expect(html).toContain('href="https://maktaba.tv/ar/help/"');
    expect(html).toContain('href="https://maktaba.tv/ar/download/"');
    const nav = html.slice(html.indexOf('<nav class="nav"'), html.indexOf("</nav>"));
    expect([...nav.matchAll(/<a href="([^"]+)"[^>]*>([^<]+)/g)].map((m) => [m[1], m[2]!.trim()])).toEqual([
      ["/ar", "الإضافات"],
      ["/developers", "المطوّرون"],
      ["https://maktaba.tv/ar/help/", "المساعدة"],
      ["https://maktaba.tv/ar/download/", "التنزيل"],
    ]);
    expect(html).toContain('<a class="button quiet signin" href="/signin">تسجيل الدخول</a>');
    expect(html).toContain('<a class="lang-switch" href="/" hreflang="en" lang="en" dir="ltr"');
    expect(html).toContain("المتجر يُفتح قريبًا");
    expect(html).toContain("ما الإضافة؟");
    expect(html).toContain('content="https://plugins.maktaba.tv/brand/card-ar.png"');
    expect(html).toContain('rel="preload" href="/brand/fonts/maktaba-text-400-arabic.woff2"');
  });
});
