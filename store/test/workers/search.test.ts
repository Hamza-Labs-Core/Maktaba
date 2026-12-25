// What a search engine reads of the store: robots.txt, the sitemap with every listed plugin in
// both languages, one address for each page, and a real 404 where there is no page.
import { env, exports } from "cloudflare:workers";
import { describe, expect, it } from "vitest";
import { countersign } from "../../web/publish";
import { E, buildPackage, developer, submit } from "./helpers";

const ORIGIN = "https://plugins.maktaba.tv";
const get = (path: string, method = "GET") =>
  (exports as unknown as { default: Fetcher }).default.fetch(`${ORIGIN}${path}`, {
    method,
    redirect: "manual",
    headers: { "Sec-Fetch-Mode": "navigate", Accept: "text/html" },
  });

describe("the store for search engines", () => {
  it("robots.txt lets every crawler in and names the sitemap", async () => {
    const res = await get("/robots.txt");
    expect(res.status).toBe(200);
    expect(res.headers.get("Content-Type")).toContain("text/plain");
    expect(await res.text()).toBe(`User-agent: *\nAllow: /\nDisallow: /v1/\n\nSitemap: ${ORIGIN}/sitemap.xml\n`);
  });

  it("the sitemap has the front page and each listed plugin, in both languages, each one a page", async () => {
    const dev = await developer();
    const id = `${dev.prefix}.mapped`;
    const sid = await submit(dev, id, "1.0.0", await buildPackage(id, "1.0.0", dev.key, { capabilities: { optional: ["tags.write"] } }));
    const before = await (await get("/sitemap.xml")).text();
    expect(before).not.toContain(id);
    await countersign(env as never, sid, "reviewed");
    await E.CATALOG_WRITER.get(E.CATALOG_WRITER.idFromName("main")).regenerate();

    const res = await get("/sitemap.xml");
    expect(res.headers.get("Content-Type")).toContain("application/xml");
    const xml = await res.text();
    const locs = [...xml.matchAll(/<loc>([^<]+)<\/loc>/g)].map((m) => m[1]!);
    expect(locs).toEqual(expect.arrayContaining([`${ORIGIN}/`, `${ORIGIN}/ar`, `${ORIGIN}/p/${id}`, `${ORIGIN}/ar/p/${id}`]));
    expect(new Set(locs).size).toBe(locs.length);
    expect(xml).toMatch(/<lastmod>\d{4}-\d\d-\d\d<\/lastmod>/);
    for (const loc of locs) {
      const page = await get(loc.slice(ORIGIN.length));
      expect(page.status, loc).toBe(200);
      const html = await page.text();
      expect(html, loc).toContain(`<link rel="canonical" href="${loc}">`);
      // the alternates the map gives are the page's own
      const entry = xml.slice(xml.indexOf(`<loc>${loc}</loc>`), xml.indexOf("</url>", xml.indexOf(`<loc>${loc}</loc>`)));
      for (const [, lang, href] of entry.matchAll(/hreflang="([^"]+)" href="([^"]+)"/g))
        expect(html, loc).toContain(`<link rel="alternate" hreflang="${lang}" href="${href}">`);
    }
  });

  it.each([
    ["/ar/", "/ar"],
    ["/p/dev.example.x/", "/p/dev.example.x"],
    ["/ar/p/dev.example.x/?a=1", "/ar/p/dev.example.x?a=1"],
  ])("%s goes to %s for good", async (from, to) => {
    const res = await get(from);
    expect(res.status).toBe(301);
    expect(res.headers.get("Location")).toBe(`${ORIGIN}${to}`);
  });

  it.each([
    ["/no-such-page", "en"],
    ["/developers/no-such-page", "en"],
    ["/p/dev.example.none", "en"],
    ["/ar/no-such-page", "ar"],
    ["/ar/p/dev.example.none", "ar"],
  ])("%s is a 404 that says so", async (path, lang) => {
    const res = await get(path);
    expect(res.status).toBe(404);
    expect(res.headers.get("Cache-Control")).toBe("no-store");
    const html = await res.text();
    expect(html).toContain(`<html lang="${lang}"`);
    expect(html).toContain(lang === "ar" ? "<h1>الصفحة غير موجودة</h1>" : "<h1>Page not found</h1>");
    expect(html).toContain('<meta name="robots" content="noindex">');
    expect(html).not.toContain('rel="canonical"');
  });

  it("a HEAD of a page answers as its GET does", async () => {
    for (const path of ["/", "/ar", "/robots.txt", "/sitemap.xml", "/no-such-page"]) {
      const [head, whole] = [await get(path, "HEAD"), await get(path)];
      expect(head.status, path).toBe(path === "/no-such-page" ? 404 : 200);
      expect(head.status, path).toBe(whole.status);
      for (const h of ["Content-Type", "Cache-Control", "X-Robots-Tag"])
        expect(head.headers.get(h), `${path} ${h}`).toBe(whole.headers.get(h));
      expect(await head.text(), path).toBe("");
      await whole.text();
    }
  });

  it("the console's sign-in pages stay out of search results", async () => {
    const res = await get("/signin");
    expect(res.status).toBe(200);
    expect(res.headers.get("X-Robots-Tag")).toBe("noindex");
  });
});
