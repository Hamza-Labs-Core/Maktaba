// @vitest-environment node
// Story 60.03 T05: the build's parts (the page sources, security.txt, the twin check), and the
// built dist/ itself. The second part reads dist/: run `npm run build` first (CI does).
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { describe, expect, it } from "vitest";
// @ts-ignore: plain JavaScript build scripts
import * as b from "../scripts/build.mjs";
// @ts-ignore
import { page, twinOf } from "../scripts/shell.mjs";
// @ts-ignore
import { readPolicy, POLICY_FIELDS } from "../scripts/legal.mjs";
// @ts-ignore
import { cardSub, isPartBCard } from "../scripts/cards.mjs";

const DIST: string = b.DIST;
const REPO: string = b.REPO;
const read = (rel: string) => fs.readFileSync(path.join(DIST, rel), "utf8");

describe("the build's parts", () => {
  it("60.05 T07: drops a placeholder figure whose screenshot is missing, keeps it once it exists", () => {
    const fig = (shot: string) =>
      `      <figure class="placeholder" data-shot="${shot}">\n        <figcaption>📷 <strong>Screenshot to come:</strong> x</figcaption>\n      </figure>\n`;
    const html = `<li>\n      <p>Step one.</p>\n${fig("screenshots/qnap/a.en.png")}${fig("screenshots/qnap/b.en.png")}    </li>\n`;
    const out = b.dropMissingFigures(html, (s: string) => s === "screenshots/qnap/b.en.png");
    expect(out).toContain("<p>Step one.</p>");
    expect(out).not.toContain('data-shot="screenshots/qnap/a.en.png"');
    expect(out).toContain('data-shot="screenshots/qnap/b.en.png"');
    expect(b.dropMissingFigures(html, () => false)).toBe(
      "<li>\n      <p>Step one.</p>\n    </li>\n"
    );
    // the real lookup: a file the install site has, and one it does not
    expect(b.shotExists("install/install.css")).toBe(true);
    expect(b.shotExists("screenshots/truenas/no-such.en.png")).toBe(false);
    expect(b.shotExists("../../../LICENSE")).toBe(false);
  });

  it("60.06: resolves a built path and its fragment, and nothing outside dist/", () => {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), "resolver-"));
    try {
      fs.mkdirSync(path.join(dir, "install/troubleshooting"), { recursive: true });
      fs.writeFileSync(
        path.join(dir, "install/troubleshooting/index.html"),
        '<h2 id="port-in-use">x</h2>'
      );
      const r = b.resolver(dir);
      expect(r("/install/troubleshooting/")).toBe(true);
      expect(r("/install/troubleshooting")).toBe(true);
      expect(r("/install/troubleshooting/#port-in-use")).toBe(true);
      expect(r("/install/troubleshooting/#nope")).toBe(false);
      expect(r("/help/users/#seat-limit")).toBe(false);
      expect(r("/../../etc/passwd")).toBe(false);
    } finally {
      fs.rmSync(dir, { recursive: true, force: true });
    }
  });

  it("reads a page source's leading comment", () => {
    const p = b.parsePage("<!--\ntitle: T: x\ndescription: D\n-->\n<h1>x</h1>\n");
    expect(p).toEqual({ title: "T: x", description: "D", body: "<h1>x</h1>\n" });
    expect(() => b.parsePage("<h1>x</h1>", "x.html")).toThrow(/x.html: no leading/);
    expect(() => b.parsePage("<!--\ntitle: T\n-->\n", "y.html")).toThrow(/no description/);
  });

  it("renders security.txt with a rolling Expires and both Canonical lines", () => {
    const now = new Date("2026-03-31T15:00:00Z");
    const txt: string = b.securityTxt(b.readDisclosurePolicy(now));
    // 11 months after Mar 31 is Feb 31, which rolls to Mar 3 (as Go's time.Date)
    expect(txt).toContain("Expires: 2027-03-03T00:00:00Z\n");
    expect(txt).toContain("Canonical: https://maktaba.tv/.well-known/security.txt\n");
    expect(txt).toContain("Canonical: https://maktaba.dev/.well-known/security.txt\n");
    expect(txt).toMatch(/^Contact: mailto:/);
  });

  it("finds a page without its twin, in either direction", () => {
    expect(b.twinFindings(["index.html", "ar/index.html", "a.css"])).toEqual([]);
    expect(
      b.twinFindings(["index.html", "x/index.html", "ar/index.html", "ar/y/index.html"])
    ).toEqual([
      "ar/y/index.html: an Arabic page with no English twin",
      "x/index.html: no Arabic twin (ar/x/index.html)",
    ]);
  });

  it("links each page to its twin", () => {
    expect(twinOf("en", "/install/")).toBe("/ar/install/");
    expect(twinOf("ar", "/ar/install/")).toBe("/install/");
    expect(twinOf("ar", "/ar/")).toBe("/");
    const html: string = page({
      lang: "en",
      path: "/x/",
      title: "T",
      description: "D",
      body: "<p>b</p>",
    });
    expect(html).toContain('id="lang-switch" class="lang-switch" href="/ar/x/"');
    expect(html).toContain(
      '<link rel="alternate" hreflang="x-default" href="https://maktaba.tv/x/" />'
    );
  });
});

describe("the built site (dist/)", () => {
  it("has been built", () => {
    expect(fs.existsSync(path.join(DIST, "index.html")), "run `npm run build` first").toBe(true);
  });

  it("the download page is in part B's shell: its nav's Download is itself, marked current", () => {
    for (const rel of ["download/index.html", "ar/download/index.html"]) {
      const html = read(rel);
      const nav = html.slice(html.indexOf('<nav class="nav"'), html.indexOf("</nav>"));
      const own = rel.startsWith("ar/") ? "/ar/download/" : "/download/";
      expect(nav, rel).toContain(`<a href="${own}" aria-current="page">`);
      expect(nav, rel).not.toContain("releases/latest");
      expect(html, rel).toMatch(/class="wordmark wm-32"/);
    }
  });

  it("broadcasting is off (2026-11-24): no Broadcast access help page, and the help index doesn't list it", () => {
    for (const pre of ["", "ar/"]) {
      expect(fs.existsSync(path.join(DIST, `${pre}help/broadcast-access/index.html`)), pre).toBe(
        false
      );
      expect(read(`${pre}help/index.html`), pre).not.toContain("/help/broadcast-access");
    }
  });

  it("60.12: the help pages are in part B's shell: Help current, Download to its page (built after)", () => {
    for (const lang of ["en", "ar"]) {
      const pre = lang === "ar" ? "/ar" : "";
      for (const rel of ["help/index.html", "help/search/index.html", "help/plex/index.html"]) {
        const file = `${pre.slice(1)}${pre ? "/" : ""}${rel}`;
        const html = read(file);
        const nav = html.slice(html.indexOf('<nav class="nav"'), html.indexOf("</nav>"));
        expect(nav, file).toContain(`<a href="${pre}/help/" aria-current="page">`);
        // the download page is written after the help pages, and still their nav links it
        expect(nav, file).toContain(`<a href="${pre}/download/">`);
        expect(html, file).toMatch(/class="wordmark wm-32"/);
        expect(html, file).toMatch(
          /<link rel="stylesheet" href="\/assets\/help-[A-Za-z0-9_-]+\.css" \/>/
        );
      }
    }
    // part A's pages and the 404 send Help to the help pages, not to troubleshooting
    for (const rel of ["legal/privacy/index.html", "404.html"])
      expect(read(rel), rel).toContain('href="/help/"');
    expect(read("ar/404.html")).toContain('href="/ar/help/"');
  });

  it("Phase 3: the problem pages, their index, the legal pages and the 404 are in part B's shell", () => {
    const moved = [
      "problems/index.html",
      "problems/invalid-query/index.html",
      "problems/node-signature/index.html",
      "legal/privacy/index.html",
      "legal/terms/index.html",
      "404.html",
    ];
    // the messages are part of Help: Help is their nav item (they have none of their own)
    const current: Record<string, string | null> = {
      problems: "/help/",
      legal: null,
      "404.html": null,
    };
    for (const en of moved)
      for (const rel of [en, `ar/${en}`]) {
        const html = read(rel);
        const pre = rel.startsWith("ar/") ? "/ar" : "";
        expect(html, rel).toMatch(
          /<link rel="stylesheet" href="\/assets\/part-b-[\w-]{10}\.css" \/>/
        );
        expect(html, rel).toMatch(/class="wordmark wm-32"/);
        expect(html, rel).toContain('<use href="#mk-icon"/>');
        // part B's footer: the lockup in both scripts
        expect(html, rel).toMatch(/class="wordmark wm-28"[^]*?class="wm-rule"/);
        // the nav: Download is the built page (download.mjs runs before the problem pages,
        // build.mjs FAMILIES), and the page's own item is marked current
        const nav = html.slice(html.indexOf('<nav class="nav"'), html.indexOf("</nav>"));
        expect(nav, rel).toContain(`<a href="${pre}/download/"`);
        expect(nav, rel).not.toContain("releases/latest");
        const own = current[en.split("/")[0]];
        const marked = nav.match(/<a href="([^"]+)" aria-current="page">/)?.[1] ?? null;
        expect(marked, rel).toBe(own === null ? null : `${pre}${own}`);
        // part A's mark (an <img>) is gone
        expect(html, rel).not.toMatch(/<a class="mark"[^>]*><img /);
      }
  });

  it("Messages are part of Help: no page's nav has a Messages item; Help is current on every message", () => {
    const pages: string[] = [];
    const walk = (dir: string) => {
      for (const f of fs.readdirSync(dir, { withFileTypes: true })) {
        const p = path.join(dir, f.name);
        if (f.isDirectory()) walk(p);
        else if (f.name.endsWith(".html")) pages.push(path.relative(DIST, p));
      }
    };
    walk(DIST);
    let navs = 0;
    for (const rel of pages) {
      const html = read(rel);
      const at = html.indexOf('<nav class="nav" id="site-nav"');
      if (at < 0) continue;
      navs++;
      const nav = html.slice(at, html.indexOf("</nav>", at));
      expect(nav, rel).not.toMatch(/href="(\/ar)?\/problems\//);
      expect(nav, rel).not.toMatch(/>(Messages|الرسائل)</);
      if (/^(ar\/)?problems\//.test(rel)) {
        const pre = rel.startsWith("ar/") ? "/ar" : "";
        expect(nav, rel).toContain(`<a href="${pre}/help/" aria-current="page">`);
      }
    }
    expect(navs).toBeGreaterThan(700);
  });

  it("every message's page is still at its problem type URI's path, with the trail Help › Messages › it", () => {
    const reg = JSON.parse(fs.readFileSync(path.join(REPO, "shared/api/problems.json"), "utf8"));
    expect(reg.base).toBe("https://maktaba.tv/problems/");
    for (const e of reg.problems as { slug: string; title: Record<string, string> }[])
      for (const lang of ["en", "ar"]) {
        const pre = lang === "ar" ? "ar/" : "";
        const rel = `${pre}problems/${e.slug}/index.html`;
        expect(fs.existsSync(path.join(DIST, rel)), rel).toBe(true);
      }
    for (const [rel, help, messages] of [
      ["problems/access-denied/index.html", '"/help/">Help<', '"/problems/">Messages<'],
      ["ar/problems/access-denied/index.html", '"/ar/help/">المساعدة<', '"/ar/problems/">الرسائل<'],
    ]) {
      const html = read(rel);
      const trail = html.match(/<nav class="crumbs"[^]*?<\/nav>/)?.[0] ?? "";
      expect(trail, rel).toContain(help);
      expect(trail, rel).toContain(messages);
      expect(trail, rel).toMatch(/<span aria-current="page">[^<]+<\/span>/);
      expect(html, rel).toContain('"@type":"BreadcrumbList"');
    }
    for (const [rel, lead] of [
      ["problems/index.html", '<a href="/help/">Help</a>'],
      ["ar/problems/index.html", '<a href="/ar/help/">المساعدة</a>'],
    ]) {
      expect(read(rel), rel).toMatch(/<title>[^<]+ · (Help|المساعدة) · (Maktaba|مكتبة)<\/title>/);
      expect(read(rel), rel).toContain(lead);
    }
    // the help hub links the messages
    expect(read("help/index.html")).toContain(
      '<a href="/problems/"><strong>Messages and what they mean</strong>'
    );
    expect(read("ar/help/index.html")).toContain(
      '<a href="/ar/problems/"><strong>الرسائل ومعانيها</strong>'
    );
  });

  it("Phase 3: every page in part B's shell has part B's social card, and the install guides keep theirs", () => {
    for (const p of [
      "/",
      "/download/",
      "/problems/",
      "/problems/invalid-query/",
      "/legal/terms/",
      "/help/",
      "/help/search/",
    ])
      expect(isPartBCard(p), p).toBe(true);
    for (const p of ["/install/synology/", "/install/troubleshooting/"])
      expect(isPartBCard(p), p).toBe(false);
    expect(cardSub("/problems/node-signature/")).toEqual(cardSub("/problems/"));
    expect(cardSub("/legal/terms/")).toEqual({
      en: "Privacy and terms",
      ar: "الخصوصية وشروط الاستخدام",
    });
  });

  it("Phase 3: the legal contents list marks the section in view with CSS alone", () => {
    const css = fs
      .readdirSync(path.join(DIST, "assets"))
      .filter((f) => /^part-b-[\w-]{10}\.css$/.test(f))
      .map((f) => fs.readFileSync(path.join(DIST, "assets", f), "utf8"))
      .join("\n");
    expect(css).toMatch(/\.toc ol\s*\{\s*scroll-target-group: auto;/);
    expect(css).toMatch(/\.toc a:target-current\s*\{/);
    // no script sets the mark, and no entry is marked in the markup (it would be wrong once
    // the reader scrolls)
    expect(read("legal/privacy/index.html")).not.toContain('aria-current="true"');
  });

  it("every product screenshot is in its page's language, but the two-language pair and #1198's", () => {
    // The visual references mask the apps' screenshots, so this is what checks a page shows
    // its own language's screens. Allowed in the other language: the pair that shows both side
    // by side (<ul class="pair">), and the Mac window in English on both pages until the Arabic
    // one mirrors (#1198).
    const OTHER_ALLOWED = new Set(["mac-library-en"]);
    const pages = ["index.html", "ar/index.html", "download/index.html", "ar/download/index.html"];
    for (const rel of pages) {
      const lang = rel.startsWith("ar/") ? "ar" : "en";
      const html = read(rel).replace(/<ul class="pair">[\s\S]*?<\/ul>/g, "");
      const shots = [
        ...html.matchAll(
          /<img\b[^>]*\bsrc="\/shots\/([a-z0-9-]+?)-(en|ar)-\d+\.(?:webp|avif)"[^>]*>/g
        ),
      ];
      for (const [tag, key, shotLang] of shots) {
        expect(tag, `${rel}: an image's lang is its picture's`).toContain(`lang="${shotLang}"`);
        if (shotLang !== lang)
          expect(
            OTHER_ALLOWED.has(`${key}-${shotLang}`),
            `${rel}: ${key}-${shotLang} is not in the page's language`
          ).toBe(true);
      }
    }
    expect(read("ar/index.html")).toMatch(/\/shots\/webphone-home-ar-\d+\.webp/);
  });

  it("the home page's headline is the chosen tagline (Q1, 2026-11-12), in both languages", () => {
    const h1 = (rel: string) => read(rel).match(/<h1[^>]*>([^<]*)<\/h1>/)?.[1];
    expect(h1("index.html")).toBe("Your own library, on every screen at home.");
    expect(h1("ar/index.html")).toBe("مكتبتكم، على كل شاشة في البيت.");
  });

  it("T05: serves the log schema at its $id, byte for byte", () => {
    const src = fs.readFileSync(path.join(REPO, "shared/log/schema/line.schema.json"));
    expect(fs.readFileSync(path.join(DIST, "schema/log-line.json")).equals(src)).toBe(true);
    expect(JSON.parse(src.toString()).$id).toBe("https://maktaba.tv/schema/log-line.json");
  });

  it("T05: security.txt has an Expires ahead and both Canonical lines", () => {
    const txt = read(".well-known/security.txt");
    const m = txt.match(/^Expires: (\S+)$/m);
    expect(m).not.toBeNull();
    expect(new Date(m![1]).getTime()).toBeGreaterThan(Date.now());
    expect(txt.match(/^Canonical: /gm)).toHaveLength(2);
  });

  it("has the home page (60.10) and the 404 page in both languages", () => {
    const en = read("index.html");
    expect(en).toContain('<html lang="en" dir="ltr">');
    expect(en).toContain('id="lang-switch" class="lang-switch" href="/ar/"');
    expect(read("ar/index.html")).toContain('<html lang="ar" dir="rtl">');
    // the home page's marker (tools/cloudflare/smoke.mjs), the chosen tagline, part B's shell
    expect(en).toContain('data-page="home"');
    expect(en).toContain("Your own library, on every screen at home.");
    expect(read("ar/index.html")).toContain('data-page="home"');
    expect(read("ar/index.html")).toContain("مكتبتكم، على كل شاشة في البيت.");
    for (const f of ["index.html", "ar/index.html"]) {
      expect(read(f), f).toMatch(
        /<link rel="stylesheet" href="\/assets\/part-b-[\w-]{10}\.css" \/>/
      );
      expect(read(f), f).toMatch(/<script src="\/assets\/home-[\w-]{10}\.js"><\/script>/);
      expect(read(f), f).toContain('<use href="#mk-icon"/>');
    }
    for (const f of ["404.html", "ar/404.html"]) expect(read(f), f).toContain('content="404"');
    expect(read("404.html")).toContain("This page isn’t here");
    expect(read("ar/404.html")).toContain("هذه الصفحة غير موجودة");
    for (const f of ["index.html", "ar/index.html", "404.html", "ar/404.html"])
      expect(read(f), f).toContain('<meta name="maktaba-site" content="maktaba-website" />');
  });

  it("has the install guides at the root, their hashed files under /install/assets/", () => {
    for (const g of ["nas", "docker", "synology", "truenas", "troubleshooting"]) {
      expect(fs.existsSync(path.join(DIST, `install/${g}/index.html`)), g).toBe(true);
      expect(fs.existsSync(path.join(DIST, `ar/install/${g}/index.html`)), g).toBe(true);
    }
    const docker = read("install/docker/index.html");
    expect(docker).toContain('<main id="app">');
    for (const src of docker.match(/(?:src|href)="\/[^"]+\.(?:js|css)"/g) ?? [])
      expect(src).toMatch(/="\/(install\/)?assets\//);
    expect(fs.existsSync(path.join(DIST, "install/assets"))).toBe(true);
  });

  it("60.05 T01: the ten guides in both languages, every one on the download page, the install assets", () => {
    const guides = [
      "nas",
      "docker",
      "synology",
      "truenas",
      "unraid",
      "qnap",
      "ugreen",
      "asustor",
      "after-setup",
      "troubleshooting",
    ];
    const dirs = (rel: string) =>
      fs
        .readdirSync(path.join(DIST, rel), { withFileTypes: true })
        .filter((e) => e.isDirectory() && fs.existsSync(path.join(DIST, rel, e.name, "index.html")))
        .map((e) => e.name)
        .sort();
    expect(dirs("install")).toEqual([...guides].sort());
    expect(dirs("ar/install")).toEqual([...guides].sort());
    // the guides' index is the download page (60.05, 60.11): /install/ redirects there (the Worker)
    for (const f of ["install/index.html", "ar/install/index.html"])
      expect(fs.existsSync(path.join(DIST, f)), f).toBe(false);
    for (const f of ["download/index.html", "ar/download/index.html"]) {
      const html = read(f);
      const prefix = f.startsWith("ar/") ? "/ar" : "";
      for (const g of guides)
        expect(html, `${f}: ${g}`).toContain(`href="${prefix}/install/${g}/"`);
    }
    expect(fs.readdirSync(path.join(DIST, "install/assets")).some((f) => f.endsWith(".js"))).toBe(
      true
    );
  });

  it("58.03: /tv in both languages forwards a TV's code to Maktaba Cloud, and links it without JavaScript", () => {
    const scripts = new Set<string>();
    for (const [f, lang] of [
      ["tv/index.html", "en"],
      ["ar/tv/index.html", "ar"],
    ]) {
      const html = read(f);
      expect(html, f).toContain(`<html lang="${lang}"`);
      if (lang === "ar") expect(html, f).toContain('dir="rtl"');
      expect(html, f).toMatch(/class="wordmark wm-32"/);
      // the no-script way: Maktaba Cloud's page, where the person types the code
      expect(html, f).toContain('href="https://app.maktaba.tv/tv"');
      // the forward is a script of the site's own (the CSP allows no inline code), in the head
      const head = html.slice(0, html.indexOf("</head>"));
      const m = head.match(/<script src="(\/assets\/tv-[A-Za-z0-9_-]{10}\.js)"><\/script>/);
      expect(m, f).not.toBeNull();
      scripts.add(m![1]);
      expect(html, f).not.toMatch(/<script>(?!<\/script>)/);
    }
    expect(scripts.size).toBe(1);
    const js = read([...scripts][0].slice(1));
    expect(js).not.toMatch(/^\s*(import|export)\b/m);
    expect(js).toContain("https://app.maktaba.tv/tv");
    expect(js).toContain("location.replace(to)");
  });

  it("60.05 T07: no guide shows a screenshot still to come", () => {
    for (const g of ["truenas", "unraid", "qnap", "ugreen", "asustor"])
      for (const f of [`install/${g}/index.html`, `ar/install/${g}/index.html`]) {
        expect(read(f), f).not.toContain('class="placeholder"');
        expect(read(f), f).not.toContain("Screenshot to come");
      }
  });

  it("60.07: the legal pages in both languages, dated", () => {
    for (const n of ["privacy", "terms"])
      for (const f of [`legal/${n}/index.html`, `ar/legal/${n}/index.html`]) {
        const html = read(f);
        expect(html, f).toMatch(/<time datetime="\d{4}-\d{2}-\d{2}">/);
        expect(html, f).toContain(`data-legal="${n}"`);
        expect(html, f).toContain('<meta name="maktaba-site" content="maktaba-website" />');
      }
  });

  it("60.07: no copyright page, no link to it and no copyright address anywhere in dist/", () => {
    expect(fs.existsSync(path.join(DIST, "legal/copyright"))).toBe(false);
    expect(fs.existsSync(path.join(DIST, "ar/legal/copyright"))).toBe(false);
    expect(
      fs.readdirSync(path.join(DIST, "assets")).some((f) => f.startsWith("copyright-form-"))
    ).toBe(false);
    const text = /\.(html|xml|txt|json|js|css|svg|webmanifest)$/;
    const files = (fs.readdirSync(DIST, { recursive: true }) as string[]).filter((f) =>
      text.test(f)
    );
    expect(files.length).toBeGreaterThan(100);
    for (const f of files) {
      const body = read(f);
      expect(body.includes("/legal/copyright"), `${f}: a link to the copyright page`).toBe(false);
      expect(body.includes("copyright@maktaba.tv"), `${f}: the copyright address`).toBe(false);
    }
  });

  it("60.07 T01: the privacy page's cloud section equals `go run ./cmd/privacy-json`", () => {
    const policy = readPolicy(REPO);
    const html = read("legal/privacy/index.html");
    const unesc = (s: string) =>
      s
        .replace(/&lt;/g, "<")
        .replace(/&gt;/g, ">")
        .replace(/&quot;/g, '"')
        .replace(/&amp;/g, "&");
    const field = (f: string) => {
      const m = html.match(new RegExp(`<dd data-field="${f}">([\\s\\S]*?)</dd>`));
      expect(m, f).not.toBeNull();
      return m![1];
    };
    for (const f of POLICY_FIELDS as string[]) {
      const v = policy[f];
      const dd = field(f);
      if (Array.isArray(v))
        expect(
          [...dd.matchAll(/<li>([^<]*)<\/li>/g)].map((m) => unesc(m[1])),
          f
        ).toEqual(v);
      else if (f === "retention_days") expect(dd, f).toBe(`${v} days, then deleted`);
      else if (f === "contact") expect(dd, f).toBe(`<a href="mailto:${v}">${v}</a>`);
      else expect(unesc(dd), f).toBe(v);
    }
    // the page's date is never older than the policy's
    const date = html.match(/<time datetime="([\d-]+)">/)![1];
    expect(date >= policy.updated_at).toBe(true);
    // the Arabic page lists as many values as the policy has
    const ar = read("ar/legal/privacy/index.html");
    for (const f of ["data_categories", "not_collected", "account_data", "processors", "rights"]) {
      const m = ar.match(new RegExp(`<dd data-field="${f}">([\\s\\S]*?)</dd>`))!;
      expect((m[1].match(/<li>/g) ?? []).length, f).toBe(policy[f].length);
    }
  });

  it("links only to pages it has, or to the latest release, GitHub and maktaba.dev", () => {
    const allowed = [
      "https://github.com/Hamza-Labs-Core/Maktaba/releases/latest",
      "https://github.com/Hamza-Labs-Core/Maktaba",
      "https://maktaba.dev/",
      "https://maktaba.dev/ar/",
    ];
    for (const f of ["index.html", "ar/index.html", "404.html", "ar/404.html"]) {
      for (const [, href] of read(f).matchAll(/<a [^>]*href="([^"]+)"/g)) {
        if (/^https?:/.test(href)) {
          expect(allowed, `${f}: ${href}`).toContain(href);
          continue;
        }
        // an in-page link (the skip link's #main): links.mjs --dist checks fragments
        if (href.startsWith("#")) continue;
        const rel = href.replace(/#.*$/, "").replace(/^\//, "");
        const file = rel === "" || rel.endsWith("/") ? `${rel}index.html` : rel;
        expect(fs.existsSync(path.join(DIST, file)), `${f}: ${href}`).toBe(true);
      }
    }
  });

  it("has robots.txt (naming the sitemap, story 60.04)", () => {
    expect(read("robots.txt")).toMatch(/^User-agent: \*\nAllow: \/\n/);
  });
});
