// @vitest-environment node
// The build and the built site (dist/, from `npm run build`): the public-safety scan, the
// allow-list, every page in English and Arabic (and the checks that keep them paired),
// security.txt, robots.txt and the sitemap.
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { describe, expect, it } from "vitest";
import zlib from "node:zlib";
import { imageMetadata, scanDir, scanText } from "../scripts/scan.mjs";
import { APPS, appShots } from "../scripts/apps.mjs";
import {
  APP_IMAGES,
  appImage,
  appPath,
  webpSize,
  DOCS,
  MAX_EXPIRY_MONTHS,
  REPO,
  WIKI_ALLOW,
  arabicWikiIndex,
  checkSources,
  clip,
  firstParagraph,
  wikiSitePath,
  expiresAt,
  readDisclosurePolicy,
  rewriteHref,
  scrubMarkdown,
  markdownToHtml,
  securityTxt,
  slug,
} from "../scripts/build.mjs";
import { isSafeUrl } from "../scripts/urls.mjs";
import {
  goConsts,
  parseTables,
  pluginFindings,
  pluginReference,
  readPluginSources,
} from "../scripts/plugins.mjs";
import {
  MAX_LATIN_SHARE,
  applyOverlay,
  changelogOutline,
  checkApps,
  checkChangelog,
  checkGuides,
  checkOverlay,
  checkPages,
  checkWiki,
  htmlProse,
  latinShare,
  openapiProse,
  wikiHash,
} from "../scripts/parity.mjs";
import { STRINGS as WIKI_UI, dbBase, langFrom } from "../../../wiki-app/src/lib/i18n";
import { parse, type DefaultTreeAdapterMap } from "parse5";

type Element = DefaultTreeAdapterMap["element"];
type ParentNode = DefaultTreeAdapterMap["parentNode"];

/** Every element under a parsed document, in document order. */
function elements(node: ParentNode): Element[] {
  const out: Element[] = [];
  for (const child of node.childNodes) {
    if ("tagName" in child) out.push(child);
    if ("childNodes" in child) out.push(...elements(child as ParentNode));
  }
  if ("content" in node) out.push(...elements((node as DefaultTreeAdapterMap["template"]).content));
  return out;
}
const attr = (e: Element, name: string) => e.attrs.find((a) => a.name === name)?.value;
import { STRINGS as RAW } from "../scripts/strings.mjs";

const STRINGS = RAW as Record<"en" | "ar", Record<string, string>>;
const DIST = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "../dist");
const read = (rel: string) => fs.readFileSync(path.join(DIST, rel), "utf8");

function files(dir: string, base = dir): string[] {
  return fs.readdirSync(dir, { withFileTypes: true }).flatMap((e) => {
    const p = path.join(dir, e.name);
    return e.isDirectory() ? files(p, base) : [path.relative(base, p).split(path.sep).join("/")];
  });
}

describe("the public-safety scan", () => {
  it.each([
    ["a home path", "see /Users/someone/Code/Maktaba"],
    ["the Claude trail", "read docs/claude-trail.md first"],
    ["an audit", "docs/audits/2026-10-01.md"],
    ["a LAN address", "the NAS at 192.168.1.20"],
    ["a 10/8 address", "host 10.0.4.7"],
    ["a 172.16/12 address", "172.20.0.3"],
    ["a tailnet address", "100.101.102.103"],
    ["a personal mDNS name", "Someones-Mac-Studio.local"],
    ["a tailnet name", "studio.tail1234.ts.net"],
    ["a private key", "-----BEGIN OPENSSH PRIVATE KEY-----"],
    ["an AWS key", "AKIAIOSFODNN7EXAMPLE"],
    ["a GitHub token", "ghp_" + "a".repeat(36)],
    ["a Stripe live key", "sk_live_" + "a".repeat(24)],
    ["a Slack token", "xoxb-1234567890-abcdef"],
    [
      "a JWT",
      "eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.dozjgNryP4J3jVmNHl0w5N_XgL0n3I9PlFUP0THsR8U",
    ],
    ["a token assignment", 'CLOUDFLARE_API_TOKEN="Zm9vYmFyYmF6cXV4cXV1eGNvcmdl"'],
    ["an account id", 'account_id = "0123456789abcdef0123456789abcdef"'],
  ])("flags %s", (_what, text) => {
    expect(scanText(text).length).toBeGreaterThan(0);
  });

  it.each([
    ["the product's mDNS name", "open maktaba.local in a browser"],
    ["the service type", "_maktaba._tcp.local"],
    ["a public address", "8.8.8.8 and 1.1.1.1"],
    ["a version number", "Go 1.24.10.2 and 10.15.7"],
    ["a placeholder", "[name].local"],
  ])("lets %s through", (_what, text) => {
    expect(scanText(text)).toEqual([]);
  });

  it("finds nothing in the built site", () => {
    expect(scanDir(DIST)).toEqual([]);
  });
});

describe("the allow-list", () => {
  it("publishes no internal document", () => {
    const all = files(DIST);
    expect(all.some((f) => /claude-trail|audits|advisories|\.md$/.test(f))).toBe(false);
  });

  it("publishes only the docs it names: the developer guides, the changelog and the plugin reference", () => {
    const srcs = DOCS.map((d: { src: string }) => d.src);
    expect(srcs).toContain("CHANGELOG.md");
    expect(
      srcs.every(
        (s: string) =>
          s === "CHANGELOG.md" ||
          s.startsWith("docs/developers/") ||
          s === "generated:plugins/reference"
      )
    ).toBe(true);
    for (const d of DOCS) expect(fs.existsSync(path.join(DIST, d.out, "index.html"))).toBe(true);
  });

  // the epics are on the site as the wiki (its database), never as spec or story pages
  it("carries no spec pages: the epics are in the wiki", () => {
    const all = files(DIST);
    expect(all.some((f) => /story-\d\d-|specs\/epics/.test(f))).toBe(false);
  });

  it("every wiki file is one the wiki's allow-list names, and no mockup", () => {
    const wiki = files(DIST).filter((f) => f.startsWith("wiki/") || f.startsWith("ar/wiki/"));
    expect(wiki.length).toBeGreaterThan(5);
    for (const f of wiki) {
      expect(f.includes("mockups"), f).toBe(false);
      if (f === "ar/wiki/index.html") continue; // written by the build from wiki/index.html
      const rel = f.startsWith("ar/wiki/db/")
        ? `db/ar/${f.slice("ar/wiki/db/".length)}`
        : f.slice("wiki/".length);
      expect(wikiSitePath(rel), f).toBe(f);
    }
    // the allow-list maps the Arabic database under /ar/wiki/db/, and drops the rest
    expect(wikiSitePath("db/ar/wiki.json")).toBe("ar/wiki/db/wiki.json");
    expect(wikiSitePath("db/wiki-epics-01-09.json")).toBe("wiki/db/wiki-epics-01-09.json");
    expect(wikiSitePath("mockups/home.html")).toBeNull();
    expect(wikiSitePath("db/wiki-schema.json")).toBeNull();
    expect(WIKI_ALLOW.length).toBeGreaterThan(0);
  });

  it("the wiki is at /wiki/ in English and /ar/wiki/ in Arabic, right to left", () => {
    const en = read("wiki/index.html");
    expect(en).toContain('<html lang="en" dir="ltr">');
    expect(en).toMatch(/src="\/wiki\/assets\/index-[^"]+\.js"/);
    expect(en).toContain('hreflang="ar" href="https://maktaba.dev/ar/wiki/"');
    const ar = read("ar/wiki/index.html");
    expect(ar).toContain('<html lang="ar" dir="rtl">');
    expect(ar).toContain(`<title>${STRINGS.ar["wiki.title"]}</title>`);
    // the same bundle: it picks the language from the path and loads /ar/wiki/db/
    expect(ar.match(/src="(\/wiki\/assets\/[^"]+)"/)?.[1]).toBe(
      en.match(/src="(\/wiki\/assets\/[^"]+)"/)?.[1]
    );
    expect(ar).toContain('rel="canonical" href="https://maktaba.dev/ar/wiki/"');
    expect(ar).toContain('hreflang="en" href="https://maktaba.dev/wiki/"');
    // the portal links the wiki in each language
    expect(read("index.html")).toContain('href="/wiki/"');
    expect(read("ar/index.html")).toContain('href="/ar/wiki/"');
  });

  it("the wiki's database is served in both languages, the Arabic in Arabic", () => {
    for (const f of ["wiki.json", "wiki-cross-refs.json"]) {
      expect(fs.existsSync(path.join(DIST, "wiki/db", f)), f).toBe(true);
      expect(fs.existsSync(path.join(DIST, "ar/wiki/db", f)), f).toBe(true);
    }
    const en = JSON.parse(read("wiki/db/wiki.json"));
    const ar = JSON.parse(read("ar/wiki/db/wiki.json"));
    expect(ar.lang).toBe("ar");
    expect(ar.entries.map((e: { id: string }) => e.id)).toEqual(
      en.entries.map((e: { id: string }) => e.id)
    );
    const epic = ar.entries.find((e: { type: string }) => e.type === "epic");
    expect(/[؀-ۿ]/.test(epic.title), epic.title).toBe(true);
    expect(/[؀-ۿ]/.test(epic.content)).toBe(true);
    // the bundle reads the database where the build put it
    const bundle = files(DIST)
      .filter((f) => /^wiki\/assets\/.+\.js$/.test(f))
      .map(read)
      .join("\n");
    expect(bundle).toContain("/ar");
  });

  it("no Linear: no linear.app link or Linear field anywhere on the site", () => {
    for (const f of files(DIST).filter((f) => /\.(html|json|js)$/.test(f))) {
      expect(read(f).includes("linear.app"), f).toBe(false);
    }
    const ar = JSON.parse(read("ar/wiki/db/wiki.json"));
    for (const e of ar.entries) expect("linear" in e, e.id).toBe(false);
  });

  it("has the plugin, contributing and security guides, each in its group's contents", () => {
    for (const p of [
      "plugins/index.html",
      "plugins/manifest/index.html",
      "plugins/sandbox/index.html",
      "plugins/queue-and-api/index.html",
      "plugins/flows/index.html",
      "plugins/installing/index.html",
      "plugins/testing-and-packaging/index.html",
      "plugins/trust/index.html",
      "plugins/publishing/index.html",
      "plugins/guidelines/index.html",
      "plugins/selling/index.html",
      "contributing/index.html",
      "contributing/architecture/index.html",
      "contributing/repo-layout/index.html",
      "contributing/local-setup/index.html",
      "contributing/cloud/index.html",
      "contributing/tests/index.html",
      "contributing/conventions/index.html",
      "contributing/ci/index.html",
      "contributing/pull-requests/index.html",
      "security/conformance/index.html",
    ])
      expect(fs.existsSync(path.join(DIST, p)), p).toBe(true);
    const html = read("plugins/sandbox/index.html");
    expect(html).toContain('<nav class="toc"');
    expect(html).toContain('href="/plugins/manifest/"');
    expect(read("contributing/index.html")).toContain('href="/contributing/pull-requests/"');
    expect(read("security/policy/index.html")).toContain('href="/security/conformance/"');
    const home = read("index.html");
    for (const href of ["/plugins/", "/contributing/", "/api/", "/changelog/", "/security/policy/"])
      expect(home).toContain(`href="${href}"`);
    expect(home).toContain(
      'href="https://github.com/Hamza-Labs-Core/Maktaba/tree/main/specs/epics"'
    );
  });

  it("quotes no one: no owner's words on any page", () => {
    for (const p of files(DIST).filter((f) => f.endsWith(".html"))) {
      expect(read(p), p).not.toMatch(
        /the owner(?:'s|&#39;s)? (?:words|said|asked|decided)|The owner, 20\d\d/i
      );
    }
  });

  it("the API reference ships its OpenAPI description and Redoc from this site", () => {
    expect(JSON.parse(read("api/openapi.json")).openapi).toMatch(/^3\./);
    expect(fs.existsSync(path.join(DIST, "api/redoc.standalone.js"))).toBe(true);
    const html = read("api/index.html");
    expect(html).toMatch(/src="\/api\/redoc\.standalone\.js\?v=[0-9a-f]{10}"/);
    expect(html).not.toMatch(/<script[^>]+src="https?:/);
  });
});

describe("scrubbing markdown", () => {
  it("drops a bullet that mentions internal material, keeps the rest", () => {
    const md =
      "## Added\n\n- **One.** fine\n- **Two.** see `docs/claude-trail.md`\n  more of two\n- **Three.** fine\n";
    const out = scrubMarkdown(md);
    expect(out).toContain("**One.**");
    expect(out).toContain("**Three.**");
    expect(out).not.toContain("Two");
    expect(out).not.toContain("more of two");
  });

  it("replaces a machine's own mDNS name but keeps the product's", () => {
    const out = scrubMarkdown('renamed ("Someones-Mac-Studio-2.local"); open maktaba.local\n');
    expect(out).toContain('"[name].local"');
    expect(out).toContain("maktaba.local");
  });

  it("links a published doc locally and anything else to GitHub, never to internal files", () => {
    const published = new Map([
      ["docs/developers/plugins/README.md", "plugins/"],
      ["docs/developers/security/conformance.md", "security/conformance/"],
    ]);
    const from = "docs/developers/plugins/sandbox.md";
    expect(rewriteHref("README.md#the-plugin-model", from, published)).toBe(
      "/plugins/#the-plugin-model"
    );
    expect(rewriteHref("../security/conformance.md", from, published)).toBe(
      "/security/conformance/"
    );
    expect(rewriteHref("../../../specs/epics/54-plugins/README.md", from, published)).toBe(
      "https://github.com/Hamza-Labs-Core/Maktaba/blob/main/specs/epics/54-plugins/README.md"
    );
    expect(rewriteHref("../../claude-trail.md", from, published)).toBeNull();
    expect(rewriteHref("https://example.com/x", from, published)).toBe("https://example.com/x");
  });
});

describe("isSafeUrl", () => {
  it.each([
    "https://github.com/Hamza-Labs-Core/Maktaba",
    "http://example.com/",
    "mailto:security@maktaba.dev",
    "/contributing/",
    "../plugins/",
    "manifest/",
    "#4-the-plugin-model",
    "/api/openapi.json?v=1",
  ])("allows %s", (u) => {
    expect(isSafeUrl(u)).toBe(true);
  });

  it.each([
    "javascript:alert(1)",
    "JavaScript:alert(1)",
    "  javascript:alert(1)",
    "java\tscript:alert(1)",
    "java\nscript:alert(1)",
    "&#106;avascript:alert(1)",
    "&#x6A;avascript:alert(1)",
    "javascript&colon;alert(1)",
    "DATA:text/html,<script>alert(1)</script>",
    "data:image/svg+xml;base64,PHN2Zz4=",
    "vbscript:msgbox(1)",
    "VBScript:msgbox(1)",
    "file:///etc/passwd",
    "ftp://example.com/",
  ])("rejects %j", (u) => {
    expect(isSafeUrl(u)).toBe(false);
  });

  it("the renderer drops a link it rejects, keeping its text", () => {
    for (const href of ["DATA:text/html,x", "vbscript:x", "&#106;avascript:x"]) {
      const html = markdownToHtml(`[click](${href})`, "CHANGELOG.md", new Map());
      expect(
        elements(parse(html)).some((e) => e.tagName === "a"),
        href
      ).toBe(false);
      expect(html).toContain("click");
    }
  });
});

describe("heading ids", () => {
  it("are letters, digits and hyphens, from the heading's text", () => {
    expect(slug('5. The "no internet" guarantee')).toBe("5-the-no-internet-guarantee");
    expect(slug("`StageDef` and edges")).toBe("stagedef-and-edges");
    expect(slug('x" onmouseover="alert(1)')).toMatch(/^[\p{L}\p{N}-]+$/u);
  });
});

describe("English and Arabic", () => {
  it("every string has both languages", () => {
    const en = Object.keys(STRINGS.en).sort();
    const ar = Object.keys(STRINGS.ar).sort();
    expect(ar).toEqual(en);
    for (const k of en) {
      expect(STRINGS.en[k].trim(), k).not.toBe("");
      expect(STRINGS.ar[k].trim(), k).not.toBe("");
    }
  });

  it("the Arabic is Arabic", () => {
    for (const [k, v] of Object.entries(STRINGS.ar) as [string, string][]) {
      if (k === "lang.toggle") continue;
      expect(/[؀-ۿ]/.test(v), k).toBe(true);
    }
  });

  it("every page is in both languages, each linking the other", () => {
    const pages = files(DIST).filter((f) => f.endsWith(".html"));
    const en = pages.filter((f) => !f.startsWith("ar/"));
    const ar = pages.filter((f) => f.startsWith("ar/"));
    expect(en.length).toBeGreaterThan(15);
    expect(ar.map((f) => f.slice(3)).sort()).toEqual([...en].sort());
    for (const p of en) {
      const sitePath = "/" + p.replace(/index\.html$/, "").replace(/\.html$/, "");
      const html = read(p);
      expect(html, p).toContain('<html lang="en" dir="ltr">');
      // the wiki's language switch is drawn by its app (LangSwitch.tsx), not in its HTML
      if (p === "wiki/index.html") {
        expect(read(`ar/${p}`)).toContain('<html lang="ar" dir="rtl">');
        expect(html).toContain(`hreflang="ar" href="https://maktaba.dev/ar${sitePath}"`);
        continue;
      }
      expect(html, p).toMatch(new RegExp(`id="lang-switch"[^>]*href="/ar${sitePath}"`));
      const arHtml = read(`ar/${p}`);
      expect(arHtml, p).toContain('<html lang="ar" dir="rtl">');
      expect(arHtml, p).toMatch(new RegExp(`id="lang-switch"[^>]*href="${sitePath}"`));
      // the 404 page is at no address of its own, so it names none to a search engine
      if (p !== "404.html")
        expect(arHtml, p).toContain(`hreflang="en" href="https://maktaba.dev${sitePath}"`);
    }
    // the Arabic chrome links Arabic pages
    const home = read("ar/index.html");
    for (const href of ["/ar/plugins/", "/ar/contributing/", "/ar/api/", "/ar/changelog/"])
      expect(home).toContain(`href="${href}"`);
    expect(read("ar/plugins/sandbox/index.html")).toContain('href="/ar/plugins/manifest/"');
  });

  it("an Arabic page is Arabic: its prose outside code is mostly Arabic script", () => {
    for (const p of files(DIST).filter((f) => f.startsWith("ar/") && f.endsWith(".html"))) {
      expect(latinShare(htmlProse(read(p))), p).toBeLessThan(MAX_LATIN_SHARE);
    }
    // and the check tells an English page apart
    expect(latinShare(htmlProse(read("plugins/manifest/index.html")))).toBeGreaterThan(0.9);
  });

  it("the Arabic API reference reads the description with its prose in Arabic", () => {
    const ar = JSON.parse(read("ar/api/openapi.json"));
    const en = JSON.parse(read("api/openapi.json"));
    expect(Object.keys(ar.paths)).toEqual(Object.keys(en.paths));
    expect(ar.info.title).toBe("واجهة مكتبة البرمجية");
    expect(ar.tags[0].name).toBe(en.tags[0].name);
    expect(/[؀-ۿ]/.test(ar.tags[0]["x-displayName"])).toBe(true);
    const html = read("ar/api/index.html");
    expect(html).toContain('data-spec="/ar/api/openapi.json"');
    expect(read("api/index.html")).toContain('data-spec="/api/openapi.json"');
  });

  it("the sources agree in both languages (the build's parity check)", () => {
    expect(checkSources()).toEqual([]);
  });

  it("a guide with no Arabic twin, or an Arabic guide with no English one, fails", () => {
    const tmp = fs.mkdtempSync(path.join(os.tmpdir(), "parity-"));
    fs.mkdirSync(path.join(tmp, "g"));
    fs.writeFileSync(path.join(tmp, "g/a.md"), "# A");
    fs.writeFileSync(path.join(tmp, "g/b.ar.md"), "# ب");
    expect(checkGuides(tmp, "g", ["g/a.md"])).toEqual([
      "g/a.md: no Arabic version (g/a.ar.md)",
      "g/b.ar.md: an Arabic guide with no English page to pair",
    ]);
    fs.rmSync(tmp, { recursive: true });
  });

  it("an unpaired or English-only page fails the page check", () => {
    const english = "<p>This page was left in English, every word of it.</p>";
    const arabic = "<p>هذه الصفحة بالعربية، و`code` يبقى كما هو.</p>";
    expect(checkPages(["a.html", "ar/a.html"], () => arabic)).toEqual([]);
    expect(checkPages(["a.html", "ar/a.html", "b.html"], () => english)).toEqual([
      "ar/a.html: 100% of its prose is Latin script",
      "b.html: no Arabic page (ar/b.html)",
    ]);
    expect(checkPages(["ar/c.html"], () => arabic)).toEqual([
      "ar/c.html: an Arabic page with no English page",
    ]);
  });

  it("a changelog entry in one language only fails", () => {
    const en = fs.readFileSync(path.join(REPO, "CHANGELOG.md"), "utf8");
    const ar = fs.readFileSync(path.join(REPO, "CHANGELOG.ar.md"), "utf8");
    expect(checkChangelog(en, ar)).toEqual([]);
    expect(changelogOutline(ar, "ar")[0].release).toBe("Unreleased");
    const added = en.replace(
      "## [Unreleased]\n",
      "## [Unreleased]\n\n### Fixed\n\n- one more fix\n"
    );
    expect(checkChangelog(added, ar)).toHaveLength(1);
    expect(checkChangelog(added, ar)[0]).toMatch(/every entry is added in both languages/);
    // the same entry counts, with the sections named in Arabic
    const one = "## [Unreleased]\n\n### Fixed\n\n- a\n- b\n";
    expect(checkChangelog(one, "## [لم يصدر بعد]\n\n### أُصلح\n\n- أ\n- ب\n")).toEqual([]);
    expect(checkChangelog(one, "## [لم يصدر بعد]\n\n### أُصلح\n\n- أ\n")).toHaveLength(1);
  });

  it("the OpenAPI overlay translates every string, against the current English", () => {
    const doc = {
      info: { title: "T", description: "About." },
      tags: [{ name: "Auth" }],
      paths: { "/a/{id}": { get: { summary: "Get one." } } },
    };
    const prose = openapiProse(doc);
    expect(Object.keys(prose)).toEqual([
      "/info/title",
      "/info/description",
      "/tags/0/name",
      "/paths/~1a~1{id}/get/summary",
    ]);
    const strings = Object.fromEntries(
      Object.entries(prose).map(([k, en], i) => [k, { en, ar: `نص عربي ${i}` }])
    );
    expect(checkOverlay(doc, { strings })).toEqual([]);
    const out = applyOverlay(doc, { strings });
    expect(out.paths["/a/{id}"].get.summary).toBe("نص عربي 3");
    expect(out.tags[0]).toEqual({ name: "Auth", "x-displayName": "نص عربي 2" });
    // the English changed: translate again; a string left out, or left in English, fails
    const changed = { ...doc, info: { ...doc.info, description: "About, new." } };
    expect(checkOverlay(changed, { strings })[0]).toMatch(/the English changed/);
    const rest: Record<string, { en: string; ar: string }> = { ...strings };
    delete rest["/info/title"];
    expect(checkOverlay(doc, { strings: rest })[0]).toMatch(/has no Arabic/);
    const english = { ...strings, "/info/description": { en: "About.", ar: "About." } };
    expect(checkOverlay(doc, { strings: english })[0]).toMatch(/not Arabic/);
  });

  it("the wiki's Arabic database: a missing, stale or English entry fails, naming the entry and field", () => {
    const content = "Plays a `video.mp4` from the start.";
    const en = {
      "wiki.json": {
        entries: [
          { id: "epic-01", type: "epic", epic: "01", title: "Playback", content, engine: "" },
          { id: "glossary-x", type: "glossary", title: "Queue", content: "The jobs, in order." },
        ],
      },
    };
    const good = () => ({
      "wiki.json": {
        lang: "ar",
        entries: [
          {
            id: "epic-01",
            title: "التشغيل",
            content: "يشغّل `video.mp4` من البداية.",
            i18n: {
              lang: "ar",
              source: { title: wikiHash("Playback"), content: wikiHash(content) },
            },
          },
          {
            id: "glossary-x",
            title: "الطابور",
            content: "المهام، بالترتيب.",
            i18n: {
              lang: "ar",
              source: { title: wikiHash("Queue"), content: wikiHash("The jobs, in order.") },
            },
          },
        ],
      },
    });
    expect(checkWiki(en, good(), "db")).toEqual([]);
    // the English changed since it was translated
    const changed = structuredClone(en);
    changed["wiki.json"].entries[0].content = "Plays a `video.mp4` from where you left it.";
    expect(checkWiki(changed, good(), "db")).toEqual([
      "db/ar/wiki.json: epic-01 content: the English changed since it was translated: " +
        "translate it again in docs/wiki/db/ar/epic-01.json, then run python3 docs/wiki/db/generate_wiki.py",
    ]);
    // an entry with no Arabic for a field, a missing entry, an English "translation"
    const missing = good();
    delete (missing["wiki.json"].entries[1].i18n.source as Record<string, string>).title;
    expect(checkWiki(en, missing, "db")[0]).toBe(
      "db/ar/wiki.json: glossary-x title has no Arabic: translate it in docs/wiki/db/ar/common.json, then run python3 docs/wiki/db/generate_wiki.py"
    );
    const gone = good();
    gone["wiki.json"].entries.pop();
    expect(checkWiki(en, gone, "db")[0]).toMatch(/glossary-x has no Arabic entry/);
    const english = good();
    english["wiki.json"].entries[1].content = "The jobs, in order.";
    expect(checkWiki(en, english, "db")[0]).toMatch(/glossary-x content: the Arabic is English/);
    // a file with no Arabic twin, or not marked Arabic
    expect(checkWiki({ ...en, "wiki-epics-01-09.json": { entries: [] } }, good(), "db")[0]).toMatch(
      /^db\/ar\/wiki-epics-01-09\.json: missing/
    );
    const unmarked = good() as Record<string, { lang?: string }>;
    delete unmarked["wiki.json"].lang;
    expect(checkWiki(en, unmarked, "db")[0]).toMatch(/not marked "lang": "ar"/);
    // the hash is the generator's (wiki_ar.text_hash: sha256 of the UTF-8, 16 hex digits)
    expect(wikiHash("Playback")).toMatch(/^[0-9a-f]{16}$/);
  });

  it("an Arabic wiki page whose prose is mostly Latin script fails", () => {
    const en = { "wiki.json": { entries: [] as Record<string, string>[] } };
    const ar = { "wiki.json": { lang: "ar", entries: [] as Record<string, unknown>[] } };
    for (let i = 0; i < 4; i++) {
      const text = `Entry ${i} was left in English, every word of it.`;
      en["wiki.json"].entries.push({ id: `g${i}`, type: "glossary", title: "", content: text });
      ar["wiki.json"].entries.push({
        id: `g${i}`,
        content: `مدخل ${i}: Entry was left in English, every word of it.`,
        i18n: { lang: "ar", source: { content: wikiHash(text) } },
      });
    }
    expect(checkWiki(en, ar, "db")).toEqual([
      "db/ar/wiki.json: 89% of its Arabic prose is Latin script",
    ]);
  });

  it("the wiki app's own strings are in both languages, the Arabic in Arabic", () => {
    expect(Object.keys(WIKI_UI.ar).sort()).toEqual(Object.keys(WIKI_UI.en).sort());
    for (const [k, v] of Object.entries(WIKI_UI.ar) as [string, string][]) {
      // the switch and its label are in the language it opens: English
      if (k.startsWith("lang.switch")) continue;
      if (k === "nav.issues.hint") continue; // a product name: GitHub
      expect(/[؀-ۿ]/.test(v), k).toBe(true);
    }
    expect(langFrom("/ar/wiki/")).toBe("ar");
    expect(langFrom("/wiki/")).toBe("en");
    expect(langFrom("/", "?lang=ar")).toBe("ar");
    expect(dbBase("ar", "/wiki/")).toBe("/ar/wiki/db");
    expect(dbBase("en", "/wiki/")).toBe("/wiki/db");
  });

  it("the Arabic wiki page is the English one in Arabic, right to left", () => {
    const en = read("wiki/index.html");
    const ar = arabicWikiIndex(
      '<html lang="en" dir="ltr">\n<head><title>Maktaba Wiki</title><meta name="description" content="x" /></head>' +
        "<body><noscript>needs JS</noscript></body></html>"
    );
    expect(ar).toContain('<html lang="ar" dir="rtl">');
    expect(ar).toContain(`<noscript>${STRINGS.ar["wiki.noscript"]}</noscript>`);
    expect(ar).toContain(`content="${STRINGS.ar["wiki.description"]}"`);
    expect(() => arabicWikiIndex("<html><head></head></html>")).toThrow(/no <html lang dir>/);
    expect(en).toContain("<noscript>");
  });

  it("the portal's pages carry no inline script (the CSP allows none)", () => {
    // parsed as a browser would (parse5): every script has a src and no body, and no element
    // carries an event handler or a javascript: URL
    for (const p of files(DIST).filter((f) => f.endsWith(".html"))) {
      const els = elements(parse(read(p)));
      const scripts = els.filter((e) => e.tagName === "script");
      for (const s of scripts) {
        expect(attr(s, "src"), p).toBeTruthy();
        expect(s.childNodes.length, p).toBe(0);
      }
      for (const e of els) {
        for (const a of e.attrs) {
          expect(a.name.startsWith("on"), `${p}: <${e.tagName} ${a.name}>`).toBe(false);
          if (a.name === "href" || a.name === "src") {
            // the renderer's own allow-list: http(s), mailto, or a path on this site
            expect(isSafeUrl(a.value), `${p}: ${a.value}`).toBe(true);
          }
        }
      }
    }
  });

  it("markdown's raw HTML is shown as text, never rendered", () => {
    const html = markdownToHtml(
      'Install <version> now.\n\n<script>alert(1)</script>\n\n<img src=x onerror="alert(1)">\n\n[x](javascript:alert(1))\n',
      "CHANGELOG.md",
      new Map()
    );
    const els = elements(parse(html));
    expect(els.some((e) => ["script", "img", "version"].includes(e.tagName))).toBe(false);
    expect(els.some((e) => e.attrs.some((a) => a.name.startsWith("on")))).toBe(false);
    expect(els.some((e) => e.tagName === "a")).toBe(false);
    expect(html).toContain("Install &lt;version&gt; now.");
  });
});

describe("tables", () => {
  it("a cell keeps its words whole: break-word, not .doc's anywhere", () => {
    const css = read("assets/portal.css");
    const cells = css.match(/\.doc th,\s*\.doc td\s*\{([^}]*)\}/);
    expect(cells, "the .doc th, .doc td rule").not.toBeNull();
    // `anywhere` counts a word's letters as break points when sizing a column, so a phone
    // squeezed "Planned" into a 22 px column; `break-word` sizes it by the whole word
    expect(cells![1]).toMatch(/overflow-wrap:\s*break-word/);
  });
});

describe("security.txt, robots.txt, sitemap", () => {
  it("security.txt is the API's own disclosure policy, with an expiry ahead", () => {
    const policy = readDisclosurePolicy();
    const txt = read(".well-known/security.txt");
    const noExpires = (s: string) => s.replace(/^Expires: .*\n/m, "");
    expect(noExpires(txt)).toBe(noExpires(securityTxt(policy)));
    expect(txt).toMatch(/^Contact: mailto:security@maktaba\.dev$/m);
    expect(txt).toMatch(/^Policy: https:\/\/maktaba\.dev\/security\/policy$/m);
    expect(txt).toMatch(/^Canonical: https:\/\/maktaba\.dev\/\.well-known\/security\.txt$/m);
    expect(txt).toMatch(/^Preferred-Languages: en, ar$/m);
    // the rolling expiry: the build day (today, or yesterday for a build that ran past
    // midnight UTC) plus ExpiryMonths, ahead of now and under a year (RFC 9116)
    const m = txt.match(/^Expires: (\d{4}-\d\d-\d\dT00:00:00Z)$/m);
    expect(m).not.toBeNull();
    const exp = new Date(m![1]);
    const now = new Date();
    const day = 86400000;
    const built = [now, new Date(now.getTime() - day)].map((d) =>
      expiresAt(d, policy.expiryMonths).getTime()
    );
    expect(built).toContain(exp.getTime());
    expect(exp.getTime()).toBeGreaterThan(now.getTime());
    expect(exp.getTime()).toBeLessThan(now.getTime() + 365 * day);
  });

  it("the expiry rolls: ExpiryMonths after the build day, as the API's ExpiresAt", () => {
    const at = (iso: string) => readDisclosurePolicy(new Date(iso)).expires.toISOString();
    expect(readDisclosurePolicy().expiryMonths).toBe(MAX_EXPIRY_MONTHS);
    // the same cases as api/internal/security/security_test.go TestDefaultPolicyExpiryRolls
    expect(at("2026-11-03T15:04:05Z")).toBe("2027-10-03T00:00:00.000Z");
    expect(at("2027-01-01T00:00:00Z")).toBe("2027-12-01T00:00:00.000Z");
    expect(at("2026-03-31T12:00:00Z")).toBe("2027-03-03T00:00:00.000Z");
    expect(at("2026-11-03T23:30:00-05:00")).toBe("2027-10-04T00:00:00.000Z");
    // the file the build writes, for a build on a given day
    expect(securityTxt(readDisclosurePolicy(new Date("2026-11-03T09:00:00Z")))).toMatch(
      /^Expires: 2027-10-03T00:00:00Z$/m
    );
  });

  it("the policy and hall-of-fame pages security.txt names exist", () => {
    expect(fs.existsSync(path.join(DIST, "security/policy/index.html"))).toBe(true);
    expect(fs.existsSync(path.join(DIST, "security/hall-of-fame/index.html"))).toBe(true);
  });

  it("every page has a description of its own, and tells crawlers and link previews what it is", () => {
    const pages = files(DIST).filter((f) => f.endsWith("index.html"));
    const seen = new Map<string, string>();
    for (const f of pages) {
      const all = elements(parse(read(f)));
      const meta = (name: string) =>
        all.filter(
          (e) => e.tagName === "meta" && (attr(e, "name") ?? attr(e, "property")) === name
        );
      const one = (name: string) => {
        expect(meta(name).length, `${f}: ${name}`).toBe(1);
        return attr(meta(name)[0]!, "content")!;
      };
      const link = (rel: string, lang?: string) =>
        all
          .filter(
            (e) => e.tagName === "link" && attr(e, "rel") === rel && attr(e, "hreflang") === lang
          )
          .map((e) => attr(e, "href"));
      const description = one("description");
      expect(description.length, f).toBeGreaterThan(30);
      expect(description.length, f).toBeLessThanOrEqual(201);
      expect(description, f).not.toMatch(/:$/);
      expect(seen.get(description), `${f} has another page's description`).toBeUndefined();
      seen.set(description, f);

      const lang = f.startsWith("ar/") ? "ar" : "en";
      const en = `https://maktaba.dev/${f.replace(/^ar\//, "").replace(/index\.html$/, "")}`;
      const here = lang === "ar" ? en.replace("maktaba.dev/", "maktaba.dev/ar/") : en;
      expect(link("canonical"), f).toEqual([here]);
      expect(link("alternate", "x-default"), f).toEqual([en]);
      expect(one("og:url"), f).toBe(here);
      expect(one("og:description"), f).toBe(description);
      expect(one("og:title").length, f).toBeGreaterThan(0);
      expect(one("twitter:card"), f).toBe("summary_large_image");
      expect(one("og:image"), f).toBe(`https://maktaba.dev/assets/card-${lang}.png`);
    }
    for (const lang of ["en", "ar"]) {
      const png = fs.readFileSync(path.join(DIST, `assets/card-${lang}.png`));
      expect([png.readUInt32BE(16), png.readUInt32BE(20)]).toEqual([1200, 630]);
    }
  });

  it("a guide's description is its first paragraph, plain, whole or cut at a word", () => {
    expect(firstParagraph("# T\n\n> note\n\nSee `x` and [the **guide**](a.md).\n\nMore.")).toBe(
      "See x and the guide."
    );
    expect(firstParagraph("# T\n\nA plugin adds a function. It:\n\n- runs")).toBe(
      "A plugin adds a function."
    );
    expect(firstParagraph("# T\n\nHold to these:\n\n- one")).toBe("Hold to these.");
    expect(clip("one two, three", 10)).toBe("one two…");
  });

  it("robots.txt allows all and names the sitemap", () => {
    expect(read("robots.txt")).toBe(
      "User-agent: *\nAllow: /\n\nSitemap: https://maktaba.dev/sitemap.xml\n"
    );
  });

  it("the sitemap lists every page, each one built", () => {
    const xml = read("sitemap.xml");
    const locs = [...xml.matchAll(/<loc>https:\/\/maktaba\.dev(\/[^<]*)<\/loc>/g)].map((m) => m[1]);
    expect(locs).toContain("/");
    expect(locs).toContain("/wiki/");
    expect(locs).toContain("/ar/wiki/");
    expect(locs).toContain("/plugins/");
    expect(locs).toContain("/contributing/");
    expect(locs).toContain("/changelog/");
    expect(locs).toContain("/ar/");
    expect(locs).toContain("/ar/changelog/");
    for (const l of locs) expect(fs.existsSync(path.join(DIST, l, "index.html")), l).toBe(true);
  });

  it("there is a 404 page in each language", () => {
    expect(read("404.html")).toContain(`<h1>${STRINGS.en["404.title"]}</h1>`);
    expect(read("ar/404.html")).toContain(`<h1>${STRINGS.ar["404.title"]}</h1>`);
    // shown at whatever address was asked for: it names no address, and is never listed
    for (const f of ["404.html", "ar/404.html"]) {
      expect(read(f), f).toContain('<meta name="robots" content="noindex">');
      expect(read(f), f).not.toMatch(/rel="canonical"|hreflang="x-default"|og:url/);
    }
  });
});

// ---- the Apps pages ---------------------------------------------------------------------

type Text = { en: string; ar: string };
type Shot = { file: string; kind: string; alt: Text; page?: string };
type AppPage = {
  slug: string;
  title: Text;
  sections: { h: Text; blocks: { shots?: Shot[] }[] }[];
};
const PAGES = APPS as AppPage[];
const ARABIC_SCRIPT = /[؀-ۿ]/;

/** The screenshots of a built Apps page: each <img> in its article, with its attributes. */
function appImages(rel: string) {
  const doc = parse(read(rel));
  const article = elements(doc).find((e) => e.tagName === "article" && attr(e, "class") === "apps");
  expect(article, `${rel}: the Apps article`).toBeTruthy();
  return elements(article!)
    .filter((e) => e.tagName === "img")
    .map((e) => ({
      src: attr(e, "src") ?? "",
      alt: attr(e, "alt") ?? "",
      width: Number(attr(e, "width")),
      height: Number(attr(e, "height")),
    }));
}
const appRel = (lang: "en" | "ar", slugName: string) =>
  `${lang === "ar" ? "ar/" : ""}${appPath(slugName).slice(1)}index.html`;

describe("the Apps pages", () => {
  it("lists every app: the overview, then Player, Remote, TV, the server and the web app", () => {
    expect(PAGES.map((p) => p.slug)).toEqual(["", "player", "remote", "tv", "server", "web"]);
  });

  it("each page is built in English and in Arabic, with its lang, dir and title", () => {
    for (const pg of PAGES) {
      const en = read(appRel("en", pg.slug));
      const ar = read(appRel("ar", pg.slug));
      expect(en, pg.slug).toContain('<html lang="en" dir="ltr">');
      expect(ar, pg.slug).toContain('<html lang="ar" dir="rtl">');
      expect(en).toContain(`<h1>${pg.title.en.replace(/'/g, "&#39;")}</h1>`);
      expect(ar).toContain(`<h1>${pg.title.ar}</h1>`);
      // each links the other, and the Arabic page's links stay in Arabic
      expect(en).toMatch(new RegExp(`id="lang-switch"[^>]*href="/ar${appPath(pg.slug)}"`));
      expect(ar).toMatch(new RegExp(`id="lang-switch"[^>]*href="${appPath(pg.slug)}"`));
      for (const other of PAGES) expect(ar).toContain(`href="/ar${appPath(other.slug)}"`);
    }
  });

  it("the Arabic pages are Arabic, not only their headings", () => {
    for (const pg of PAGES) {
      const prose = htmlProse(read(appRel("ar", pg.slug)));
      expect(latinShare(prose), pg.slug).toBeLessThan(MAX_LATIN_SHARE);
      // whole paragraphs: far more Arabic than the headings and the navigation alone
      expect((prose.match(/[؀-ۿ]/g) ?? []).length, pg.slug).toBeGreaterThan(800);
    }
  });

  it("every image a page shows exists, as a WebP of the size the page says", () => {
    let count = 0;
    for (const pg of PAGES) {
      for (const lang of ["en", "ar"] as const) {
        const imgs = appImages(appRel(lang, pg.slug));
        const shots = pg.sections.flatMap((s) => s.blocks.flatMap((b) => b.shots ?? []));
        expect(imgs.length, `${lang} ${pg.slug}`).toBe(shots.length);
        for (const img of imgs) {
          expect(img.src).toMatch(/^\/assets\/apps\/[a-z0-9-]+-(?:en|ar)\.webp$/);
          const file = path.join(DIST, img.src);
          expect(fs.existsSync(file), img.src).toBe(true);
          expect(webpSize(fs.readFileSync(file)), img.src).toEqual({ w: img.width, h: img.height });
          count++;
        }
      }
    }
    expect(count).toBeGreaterThan(40);
  });

  it("a page shows its own language's screenshot where there is one", () => {
    for (const sh of appShots() as Shot[]) {
      for (const lang of ["en", "ar"] as const) {
        if (fs.existsSync(path.join(APP_IMAGES, `${sh.file}-${lang}.webp`)))
          expect(appImage(sh.file, lang)).toBe(`/assets/apps/${sh.file}-${lang}.webp`);
      }
    }
  });

  it("the alt text is in each page's language", () => {
    for (const pg of PAGES) {
      for (const img of appImages(appRel("en", pg.slug))) {
        expect(img.alt.length, img.src).toBeGreaterThan(15);
        expect(ARABIC_SCRIPT.test(img.alt), `${img.src}: ${img.alt}`).toBe(false);
      }
      for (const img of appImages(appRel("ar", pg.slug))) {
        expect(img.alt.length, img.src).toBeGreaterThan(15);
        expect(latinShare(img.alt), `${img.src}: ${img.alt}`).toBeLessThan(0.5);
      }
    }
  });

  it("the screenshots are light: WebP only, none over 100 KB, each built and shown", () => {
    const shots = fs.readdirSync(APP_IMAGES);
    expect(shots.length).toBeGreaterThan(0);
    for (const f of shots) {
      expect(f).toMatch(/^[a-z0-9-]+-(?:en|ar)\.webp$/);
      expect(fs.statSync(path.join(APP_IMAGES, f)).size, f).toBeLessThan(100 * 1024);
      expect(fs.existsSync(path.join(DIST, "assets/apps", f)), f).toBe(true);
    }
    // no stray image is published: each one is on some page
    const shown = new Set(
      PAGES.flatMap((pg) =>
        (["en", "ar"] as const).flatMap((l) =>
          appImages(appRel(l, pg.slug)).map((i) => path.basename(i.src))
        )
      )
    );
    expect([...shots].sort()).toEqual([...shown].sort());
  });

  it("is in the navigation, on the landing page and in the sitemap, in both languages", () => {
    for (const lang of ["en", "ar"] as const) {
      const pre = lang === "ar" ? "/ar" : "";
      const home = read(lang === "ar" ? "ar/index.html" : "index.html");
      expect(home).toContain(`href="${pre}/apps/">${STRINGS[lang]["nav.apps"]}</a>`);
      expect(home).toContain(`<strong>${STRINGS[lang]["card.apps.title"]}</strong>`);
    }
    const xml = read("sitemap.xml");
    for (const pg of PAGES)
      for (const pre of ["", "/ar"])
        expect(xml).toContain(`<loc>https://maktaba.dev${pre}${appPath(pg.slug)}</loc>`);
  });

  it("keeps words whole, and its tables fit a phone", () => {
    const css = read("assets/portal.css");
    const cells = css.match(/\.apps th,\s*\.apps td\s*\{([^}]*)\}/);
    expect(cells, "the .apps th, .apps td rule").not.toBeNull();
    expect(cells![1]).toMatch(/overflow-wrap:\s*break-word/);
    expect(css).toMatch(/\.apps\s*\{[^}]*overflow-wrap:\s*break-word/);
    // under 600 px a table's rows become cards, each cell under its column's name
    expect(css).toMatch(
      /@media \(max-width: 600px\)\s*\{[^@]*table\.stack td::before\s*\{[^}]*attr\(data-label\)/
    );
    for (const pg of PAGES) {
      const doc = parse(read(appRel("ar", pg.slug)));
      for (const td of elements(doc).filter((e) => e.tagName === "td"))
        expect(attr(td, "data-label"), pg.slug).toBeTruthy();
    }
  });

  it("the parity check fails a missing or English Arabic, Arabic in the English, a missing image", () => {
    const page = (title: Text, file = "player-iphone-home") => [
      {
        slug: "x",
        title,
        card: { en: "Card", ar: "بطاقة" },
        lead: { en: "Lead", ar: "مقدمة" },
        sections: [
          {
            h: { en: "H", ar: "عنوان" },
            blocks: [{ shots: [{ file, kind: "phone", alt: { en: "Alt", ar: "نص بديل" } }] }],
          },
        ],
      },
    ];
    const run = (pages: unknown[]) =>
      (checkApps(pages, appShots(pages), appImage) as string[]).join("\n");
    expect(run(page({ en: "Player", ar: "المشغّل" }))).toBe("");
    expect(run(page({ en: "Player", ar: "" }))).toMatch(/no Arabic/);
    expect(run(page({ en: "Player", ar: "The Player" }))).toMatch(/the Arabic is not Arabic/);
    expect(run(page({ en: "المشغّل", ar: "المشغّل" }))).toMatch(/Arabic script in the English/);
    // the same key or product name in both may stay as it is (a right-to-left mark aside)
    expect(run(page({ en: "TestFlight", ar: "‏TestFlight" }))).toBe("");
    const missing = run(page({ en: "Player", ar: "المشغّل" }, "no-such-shot"));
    expect(missing).toMatch(/no-such-shot has no image for en/);
    expect(missing).toMatch(/no-such-shot has no image for ar/);
    // and the real pages pass
    expect(checkApps(APPS, appShots(), appImage)).toEqual([]);
  });
});

describe("the public-safety scan: images and file names", () => {
  const riff = (chunks: [string, Buffer][]) => {
    const body = Buffer.concat(
      chunks.map(([id, data]) => {
        const head = Buffer.alloc(8);
        head.write(id, 0, "ascii");
        head.writeUInt32LE(data.length, 4);
        return Buffer.concat([head, data, Buffer.alloc(data.length % 2)]);
      })
    );
    const head = Buffer.alloc(12);
    head.write("RIFF", 0, "ascii");
    head.writeUInt32LE(body.length + 4, 4);
    head.write("WEBP", 8, "ascii");
    return Buffer.concat([head, body]);
  };
  const png = (chunks: [string, Buffer][]) =>
    Buffer.concat([
      Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]),
      ...[...chunks, ["IEND", Buffer.alloc(0)] as [string, Buffer]].map(([id, data]) => {
        const head = Buffer.alloc(8);
        head.writeUInt32BE(data.length, 0);
        head.write(id, 4, "ascii");
        return Buffer.concat([head, data, Buffer.alloc(4)]);
      }),
    ]);
  const rules = (text: string) => scanText(text).map((f: { rule: string }) => f.rule);

  it("a WebP's EXIF or XMP is metadata, and its text is scanned", () => {
    expect(imageMetadata(riff([["VP8 ", Buffer.alloc(20)]]))).toEqual({ blocks: [], text: "" });
    const exif = imageMetadata(
      riff([
        ["VP8 ", Buffer.alloc(20)],
        ["EXIF", Buffer.from("Owner /Users/someone")],
      ])
    );
    expect(exif.blocks).toEqual(["EXIF"]);
    expect(rules(exif.text)).toContain("home-path");
    expect(imageMetadata(riff([["XMP ", Buffer.from("<x/>")]])).blocks).toEqual(["XMP"]);
  });

  it("a PNG's text chunks are scanned, its EXIF refused", () => {
    const text = imageMetadata(png([["tEXt", Buffer.from("Comment\0taken on 192.168.1.20")]]));
    expect(text.blocks).toEqual([]);
    expect(rules(text.text)).toContain("private-ip");
    const z = imageMetadata(
      png([
        ["zTXt", Buffer.concat([Buffer.from("Comment\0\0"), zlib.deflateSync("/Users/someone")])],
      ])
    );
    expect(rules(z.text)).toContain("home-path");
    expect(imageMetadata(png([["eXIf", Buffer.from("MM")]])).blocks).toEqual(["eXIf"]);
  });

  it("flags an image's metadata, and a file name that is not plain, in a built folder", () => {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), "devportal-scan-"));
    try {
      fs.writeFileSync(
        path.join(dir, "shot.webp"),
        riff([
          ["VP8 ", Buffer.alloc(20)],
          ["EXIF", Buffer.from("x")],
        ])
      );
      fs.writeFileSync(path.join(dir, "Screen Shot 1.webp"), riff([["VP8 ", Buffer.alloc(20)]]));
      fs.writeFileSync(path.join(dir, "notes-192.168.1.20.txt"), "nothing");
      const found = scanDir(dir).map((f: { file: string; rule: string }) => `${f.file}: ${f.rule}`);
      expect(found).toContain("shot.webp: image-metadata");
      expect(found).toContain("Screen Shot 1.webp: file-name");
      expect(found).toContain("notes-192.168.1.20.txt: file-name:private-ip");
    } finally {
      fs.rmSync(dir, { recursive: true, force: true });
    }
  });

  it("no image on the site carries metadata, and the app screenshots no text at all", () => {
    for (const f of files(DIST).filter((f) => /\.(png|webp|jpe?g)$/i.test(f))) {
      const meta = imageMetadata(fs.readFileSync(path.join(DIST, f)));
      expect(meta.blocks, f).toEqual([]);
      if (f.startsWith("assets/apps/")) expect(meta.text, f).toBe("");
    }
  });
});

describe("the plugin reference (scripts/plugins.mjs)", () => {
  const src = readPluginSources(REPO);

  it("explains every source on main: no finding", () => {
    expect(pluginFindings(src)).toEqual([]);
  });

  it("fails when the API gains a refusal code, a WIT comment changes or a limit goes", () => {
    const api = { ...src.api, CodeNew: "plugin_new_code" };
    delete (api as Record<string, unknown>).MaxFrames;
    const variants = src.wit.variants.map((v: { name: string; doc: string }) =>
      v.name === "rate" ? { ...v, doc: "too many calls, said otherwise" } : v
    );
    const found = pluginFindings({ ...src, api, wit: { ...src.wit, variants } });
    expect(found.some((f: string) => f.includes("plugin_new_code"))).toBe(true);
    expect(found.some((f: string) => f.includes("call-error rate changed"))).toBe(true);
    expect(found.some((f: string) => f.includes("MaxFrames"))).toBe(true);
  });

  it("fails when a capability has no words in one language", () => {
    const ar = { ...src.i18n.ar };
    delete ar["plugins.capability.library_read.title"];
    const found = pluginFindings({ ...src, i18n: { ...src.i18n, ar } });
    expect(found).toEqual([
      "plugins.mjs: web/src/i18n/ar.json has no plugins.capability.library_read.title (capability library.read)",
    ]);
  });

  it("reads the TOML lists and the Go constants it is given, and refuses other TOML", () => {
    expect(parseTables('schema = 1\n[[event]]\nname = "a.b"  # x\ntrigger = false\n', "t")).toEqual(
      {
        event: [{ name: "a.b", trigger: false }],
      }
    );
    expect(() => parseTables("[event]\n", "t")).toThrow(/not read/);
    expect(
      goConsts(
        'const (\n\tA = 8 << 20\n\tB = 10 * 60 * 1000\n\tC = "c_word" // x\n\tD = 2 * time.Minute\n)'
      )
    ).toEqual({
      A: 8 << 20,
      B: 600000,
      C: "c_word",
    });
  });

  it("lists every capability, event, interface and refusal code, in both languages", () => {
    for (const lang of ["en", "ar"] as const) {
      const md = pluginReference(src, lang);
      for (const c of src.capabilities) expect(md).toContain("`" + c.name + "`");
      for (const e of src.events) expect(md).toContain("`" + e.name + "`");
      for (const i of src.wit.ifaces) expect(md).toContain("`" + i.name + "`");
      expect(md).toContain("`plugin_scope`");
      expect(md).toContain(src.i18n[lang]["plugins.capability.media_audio.title"]);
    }
    // media.info answers to library.read (server.go), not to a media capability
    expect(pluginReference(src, "en")).toMatch(/`media` \| `info: func[^|]*\| `library\.read`/);
  });

  it("is published in both languages, with the schema at its $id", () => {
    expect(read("plugins/reference/index.html")).toContain("Plugin reference");
    expect(read("ar/plugins/reference/index.html")).toContain("مرجع الإضافات");
    const schema = JSON.parse(read("plugins/manifest.schema.json"));
    expect(schema.$id).toBe("https://maktaba.dev/plugins/manifest.schema.json");
  });
});
