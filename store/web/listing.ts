// The listing pages (story 54.18 §2): plugins.maktaba.tv and plugins.maktaba.tv/p/<id>, in
// English and in Arabic (/ar/…, right to left), rendered on the server from the signed
// catalog on the CDN so search engines read them. No sign-in to read. Each page offers "Open in
// my Maktaba" (maktaba://plugins/<id> in the installed apps, or the home's own address, asked
// once and remembered on this device only: no cloud hop) and "Download file" for an offline
// install. Every text is escaped: a plugin's words or a review are text, never markup.
import CAPS from "../checks/capabilities.json";
import type { Work } from "../checks/work";
import type { Env } from "./env";
import { flowSVG } from "./flowchart";
import { OPEN_SCRIPT, openScriptHash } from "./open-script";
import { DEV, HERO_ART, ICONS, type Lang, TV, esc, footer, head, header, listingCsp } from "./shell";

const W = {
  en: {
    title: "Maktaba Plugins",
    heading: "Plugins for your Maktaba",
    lead: "Plugins add new things to Maktaba. Each one runs on the computer at home and reaches only what you allow.",
    description:
      "Plugins add new things to Maktaba. Each one is checked and signed, runs on the computer at home, and reaches only what you allow.",
    what: "What a plugin is",
    facts: [
      ["At home", "A plugin runs on the computer that runs Maktaba, in a space of its own, sealed off from the rest."],
      ["Only what you allow", "Before you add one, Maktaba shows you what it can reach. It gets that and nothing more."],
      [
        "Checked and signed",
        "Every plugin is checked before it is listed here, and signed, so your home knows it arrived as the store sent it.",
      ],
    ],
    soon: "The catalogue opens soon",
    soonText: "We’re getting the first plugins ready. When they are listed, you’ll find them here, and add them from your Maktaba.",
    getMaktaba: "Download Maktaba",
    writePlugin: "Write a plugin",
    all: "All plugins",
    open: "Open in my Maktaba",
    download: "Download file",
    reviewed: "Reviewed",
    automated: "Automated checks",
    rating: "{avg} out of 5, {n} ratings",
    few: "Not enough ratings",
    capabilities: "What it can do",
    kind: {
      interactive: ["Fast response", "Someone waits for its answer, so your Maktaba keeps it ready."],
      background: ["Background", "It works through a queue, and nobody waits for it."],
    },
    versions: "Versions",
    by: "By {dev}",
    machine: "Arabic machine translated",
    reviews: "Reviews",
    home: "Your Maktaba's address (for example http://192.168.1.10:8096)",
    openAt: "No Maktaba app here? Open it at your Maktaba's address",
    go: "Open",
    bad: "Enter the address you open Maktaba at, starting with http:// or https://.",
    flow: "How it works with Maktaba and other plugins",
    flowAlt: "The flow {id}: its plugins' stages, the Maktaba events they start from and the events between them",
    events: "Events it publishes",
    subscriptions: "What it listens to",
    none2: "None",
    buy: "Buy",
    paid: "Paid plugin: buy it for one of your homes linked to a store account.",
    missing: "Page not found",
    missingText: "There is no page at this address. The plugin may have been removed, or the link may be mistyped.",
  },
  ar: {
    title: "إضافات مكتبة",
    heading: "إضافات لمكتبتكم",
    lead: "تضيف الإضافات إلى مكتبة أشياء جديدة. وكل إضافة تعمل على الحاسوب الذي في بيتكم، ولا تصل إلا إلى ما تسمحون لها به.",
    description:
      "تضيف الإضافات إلى مكتبة أشياء جديدة. وكل إضافة مفحوصة وموقَّعة، وتعمل على الحاسوب الذي في بيتكم، ولا تصل إلا إلى ما تسمحون لها به.",
    what: "ما الإضافة؟",
    facts: [
      ["في بيتكم", "تعمل الإضافة على الحاسوب الذي يشغّل مكتبة، في مساحة خاصة بها، معزولة عن غيرها."],
      ["بإذنكم وحده", "قبل أن تضيفوا إضافة، تعرض لكم مكتبة ما تستطيع الوصول إليه، ولا تصل إلى غيره."],
      ["مفحوصة وموقَّعة", "تُفحص كل إضافة قبل أن تُعرض هنا، وتُوقَّع ليعرف جهازكم أنها وصلت كما أرسلها المتجر."],
    ],
    soon: "المتجر يُفتح قريبًا",
    soonText: "نجهّز الإضافات الأولى الآن. وحين تُعرض، ستجدونها هنا، وتضيفونها من مكتبتكم.",
    getMaktaba: "تنزيل مكتبة",
    writePlugin: "كتابة إضافة",
    all: "كل الإضافات",
    open: "افتح في مكتبتي",
    download: "نزّل الملف",
    reviewed: "مراجَعة",
    automated: "فحوص آلية",
    rating: "{avg} من 5، {n} تقييمات",
    few: "التقييمات غير كافية",
    capabilities: "ما يمكنها فعله",
    kind: {
      interactive: ["استجابة سريعة", "هناك من ينتظر جوابها، فتبقيها مكتبة جاهزة."],
      background: ["في الخلفية", "تعمل على ما في قائمة الانتظار، ولا ينتظرها أحد."],
    },
    versions: "الإصدارات",
    by: "من {dev}",
    machine: "ترجمة آلية",
    reviews: "المراجعات",
    home: "عنوان مكتبتك (مثل http://192.168.1.10:8096)",
    openAt: "لا يوجد تطبيق مكتبة هنا؟ افتحها على عنوان مكتبتك",
    go: "افتح",
    bad: "أدخل العنوان الذي تفتح عليه مكتبة، ويبدأ بـ http:// أو https://.",
    flow: "كيف تعمل مع مكتبة ومع إضافات أخرى",
    flowAlt: "التدفق {id}: مراحل إضافاته، وأحداث مكتبة التي تبدأ منها، والأحداث بينها",
    events: "الأحداث التي تنشرها",
    subscriptions: "ما تستمع إليه",
    none2: "لا شيء",
    buy: "اشترِ",
    paid: "إضافة مدفوعة: اشترِها لأحد أجهزتك الرئيسية المرتبطة بحساب في المتجر.",
    missing: "الصفحة غير موجودة",
    missingText: "لا توجد صفحة على هذا العنوان. ربما أُزيلت الإضافة، أو كُتب الرابط خطأً.",
  },
} as const;

export { esc };

interface CatVersion {
  version: string;
  sha256: string;
  size: number;
  url: string;
  maktaba: string;
  capabilities: string[];
  review_level: string;
  released: string;
}
interface CatPlugin {
  id: string;
  developer: string;
  names: Record<string, string>;
  summaries: Record<string, string>;
  category: string;
  tags: string[];
  rating_avg_x100: number;
  rating_count: number;
  installs: number;
  machine_translated: string[];
  versions: CatVersion[];
  /** the product a paid plugin sells ("one_time" or "yearly"), or "free" (54.19 §4) */
  price?: string;
  extra?: { descriptions?: Record<string, string>; kinds?: Record<string, Work["response"]> };
}

async function catalog(env: Env): Promise<CatPlugin[]> {
  const obj = await env.BUCKET.get("catalog-1.json");
  if (!obj) return [];
  const env1 = JSON.parse(await obj.text()) as { signed?: { plugins?: CatPlugin[] } };
  return env1.signed?.plugins ?? [];
}

function capWords(name: string, lang: Lang): string {
  const c = (CAPS as { capabilities: { name: string; words: Record<Lang, string> }[] }).capabilities.find(
    (x) => x.name === name.split(":", 1)[0],
  );
  return c ? c.words[lang] : name;
}

const fill = (s: string, p: Record<string, string | number>) => s.replace(/\{(\w+)\}/g, (_, k: string) => String(p[k] ?? ""));

async function page(
  env: Env,
  lang: Lang,
  o: { title: string; description: string; body: string; path: string; current?: "plugins"; missing?: boolean },
): Promise<Response> {
  const script = o.body.includes('id="home-open"');
  const html = `<!doctype html>
<html lang="${lang}" dir="${lang === "ar" ? "rtl" : "ltr"}">
<head>
<meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
${head(lang, { title: o.title, description: o.description, path: o.path, origin: env.STORE_ORIGIN, missing: o.missing })}
</head>
<body>
${header(lang, o.path, o.current ?? null)}
<main id="main">${o.body}</main>
${footer(lang, o.path)}
${script ? `<script>${OPEN_SCRIPT}</script>` : ""}
</body>
</html>`;
  return new Response(html, {
    status: o.missing ? 404 : 200,
    headers: {
      "Content-Type": "text/html; charset=utf-8",
      "Content-Security-Policy": listingCsp(script ? await openScriptHash() : undefined),
      // a plugin that is not listed yet may be a minute from now
      "Cache-Control": o.missing ? "no-store" : "public, max-age=300",
      "X-Content-Type-Options": "nosniff",
    },
  });
}

function word(m: Record<string, string> | undefined, lang: Lang): string {
  return m?.[lang] || m?.en || "";
}

function newest(vs: CatVersion[]): CatVersion | undefined {
  return [...vs].sort((a, b) => (a.released < b.released ? 1 : -1))[0];
}

function ratingLine(p: CatPlugin, lang: Lang): string {
  const w = W[lang];
  return p.rating_count >= 5 ? fill(w.rating, { avg: (p.rating_avg_x100 / 100).toFixed(1), n: p.rating_count }) : w.few;
}

/** GET / and /ar: every listed plugin; while none is listed, what plugins are and that the
 * catalogue opens soon. */
export async function listPage(env: Env, lang: Lang): Promise<Response> {
  const w = W[lang];
  const plugins = await catalog(env);
  const at = lang === "ar" ? "/ar" : "";
  const items = plugins
    .map(
      (p) =>
        `<li><h3><a href="${at}/p/${esc(p.id)}">${esc(word(p.names, lang))}</a></h3><p class="muted">${esc(word(p.summaries, lang))}</p><p class="small muted">${esc(fill(w.by, { dev: p.developer }))} · ${esc(ratingLine(p, lang))}</p></li>`,
    )
    .join("");
  const facts = `<ul class="facts">${w.facts.map(([h, t]) => `<li><strong>${esc(h)}</strong><span>${esc(t)}</span></li>`).join("")}</ul>`;
  const empty = `<div class="opening" id="opening"><div><h2>${esc(w.soon)}</h2><p>${esc(w.soonText)}</p></div><div class="actions"><a class="button" href="${TV}${at}/download/">${esc(w.getMaktaba)}</a><a class="button quiet" href="${DEV}${at}/plugins/">${esc(w.writePlugin)} ${ICONS.onward}</a></div></div>`;
  const body = `<section class="page-head with-art"><div class="frame"><div>
<p class="kicker">${esc(w.title)}</p>
<h1 class="display">${esc(w.heading)}</h1>
<p class="lead">${esc(w.lead)}</p>
</div>${HERO_ART}</div></section>
<section class="band"><div class="frame">
${
  plugins.length
    ? `<h2 class="section-title">${esc(w.all)}</h2><ul class="plugins">${items}</ul>`
    : `<h2 class="section-title">${esc(w.what)}</h2>${facts}${empty}`
}
</div></section>`;
  return page(env, lang, { title: w.title, description: w.description, body, path: lang === "ar" ? "/ar" : "/", current: "plugins" });
}

/** GET /p/<id> and /ar/p/<id>: one plugin. */
export async function pluginPage(env: Env, lang: Lang, id: string): Promise<Response> {
  const w = W[lang];
  const p = (await catalog(env)).find((x) => x.id === id);
  if (!p) return notFoundPage(env, lang);
  const v = newest(p.versions);
  const reviews = await env.DB_CATALOG.prepare(
    "SELECT author, stars, text, reply FROM ratings WHERE plugin = ? AND hidden_at IS NULL ORDER BY updated DESC LIMIT 20",
  )
    .bind(id)
    .all<{ author: string; stars: number; text: string; reply: string }>()
    .then((r) => r.results)
    .catch(() => []);
  // the plugin's flow (54.16 C12's record of the approved flow it is in): the whole flow
  // drawn, this plugin's stages outlined, and its own published events and subscriptions
  const flow = await env.DB_CATALOG.prepare(
    "SELECT f.id, f.graph, f.events, f.subscriptions FROM flow_members m JOIN flows f ON f.id = m.flow_id AND f.version = m.version WHERE m.plugin = ? ORDER BY f.approved_at DESC LIMIT 1",
  )
    .bind(id)
    .first<{ id: string; graph: string; events: string; subscriptions: string }>()
    .catch(() => null);
  const mine = (l: string[], at: (x: string) => string) => l.filter((x) => at(x).includes(id + "/") || at(x) === id);
  const events = flow ? mine(JSON.parse(flow.events) as string[], (x) => x) : [];
  const subs = flow ? mine(JSON.parse(flow.subscriptions) as string[], (x) => x.split(" -> ")[1] ?? "") : [];
  const list = (l: string[]) =>
    l.length ? `<ul dir="ltr">${l.map((x) => `<li><code>${esc(x)}</code></li>`).join("")}</ul>` : `<p class="muted">${esc(w.none2)}</p>`;
  const flowHTML = flow
    ? `<h2>${esc(w.flow)}</h2><figure style="overflow-x:auto;margin:0">${flowSVG(JSON.parse(flow.graph), { title: fill(w.flowAlt, { id: flow.id }), highlight: id, lang })}</figure>
<h3>${esc(w.events)}</h3>${list(events)}<h3>${esc(w.subscriptions)}</h3>${list(subs)}`
    : "";
  const caps = (v?.capabilities ?? []).map((c) => `<li>${esc(capWords(c, lang))}</li>`).join("");
  const machine = lang === "ar" && p.machine_translated.includes("ar") ? ` <span class="badge">${esc(w.machine)}</span>` : "";
  const level = v?.review_level === "reviewed" ? w.reviewed : w.automated;
  const desc = word(p.extra?.descriptions, lang);
  const kind = v && p.extra?.kinds?.[v.version] ? w.kind[p.extra.kinds[v.version]!] : undefined;
  const at = lang === "ar" ? "/ar" : "";
  const name = word(p.names, lang);
  const summary = word(p.summaries, lang);
  const side = `<aside class="side">
${p.price && p.price !== "free" ? `<p class="muted small">${esc(w.paid)}</p><a class="button" href="/buy/${esc(p.id)}/home${lang === "ar" ? "?lang=ar" : ""}">${esc(w.buy)}</a>` : ""}
<a class="button${p.price && p.price !== "free" ? " quiet" : ""}" href="maktaba://plugins/${esc(p.id)}">${esc(w.open)}</a>
${v ? `<a class="button quiet" href="${esc(v.url)}" download>${esc(w.download)} <span class="muted" dir="ltr">${esc(v.version)}</span></a>` : ""}
<details><summary>${esc(w.openAt)}</summary><form id="home-open" data-plugin="${esc(p.id)}"><label>${esc(w.home)} <input id="home-addr" type="url" required dir="ltr" placeholder="http://192.168.1.10:8096"></label> <button type="submit">${esc(w.go)}</button> <span id="home-bad" class="muted" hidden>${esc(w.bad)}</span></form></details>
</aside>`;
  const body = `<section class="page-head compact"><div class="frame">
<p class="kicker"><a href="${at || "/"}">${esc(w.all)}</a></p>
<h1>${esc(name)}</h1>
<p class="lead">${esc(summary)}${machine}</p>
<p class="meta">${esc(fill(w.by, { dev: p.developer }))} · <span class="badge mark">${esc(level)}</span>${kind ? ` <span class="badge">${esc(kind[0])}</span>` : ""} · ${esc(ratingLine(p, lang))}</p>
</div></section>
<section class="band"><div class="frame plugin-page">
<div>
${desc ? `<p style="white-space:pre-line">${esc(desc)}</p>` : ""}
<h2>${esc(w.capabilities)}</h2><ul>${caps}</ul>
${kind ? `<p class="muted small">${esc(kind[0])}: ${esc(kind[1])}</p>` : ""}
${flowHTML}
<h2>${esc(w.versions)}</h2><ul>${p.versions.map((x) => `<li dir="ltr">${esc(x.version)} · ${esc(x.maktaba)}</li>`).join("")}</ul>
<h2>${esc(w.reviews)}</h2><ul class="reviews">${reviews
    .map(
      (r) =>
        `<li><span class="stars">${"★".repeat(r.stars)}${"☆".repeat(5 - r.stars)}</span> <bdi>${esc(r.author)}</bdi><p style="white-space:pre-line">${esc(r.text)}</p>${r.reply ? `<blockquote>${esc(r.reply)}</blockquote>` : ""}</li>`,
    )
    .join("")}</ul>
</div>
${side}
</div></section>`;
  return page(env, lang, { title: `${name} · ${w.title}`, description: summary || w.description, body, path: `${at}/p/${id}` });
}

/** Any address the store has no page at: a 404 that says so, with the way to the plugins. */
export async function notFoundPage(env: Env, lang: Lang): Promise<Response> {
  const w = W[lang];
  const home = lang === "ar" ? "/ar" : "/";
  const body = `<section class="page-head compact"><div class="frame">
<h1>${esc(w.missing)}</h1>
<p class="lead">${esc(w.missingText)}</p>
<p><a class="button" href="${home}">${esc(w.all)}</a></p>
</div></section>`;
  return page(env, lang, { title: `${w.missing} · ${w.title}`, description: w.missingText, body, path: home, missing: true });
}

/** GET /sitemap.xml: the front page and every listed plugin's page, each in both languages and
 * naming the other. The console, the buy pages and /admin are for signed-in people: not here. */
export async function sitemap(env: Env): Promise<Response> {
  const at = (path: string) => esc(env.STORE_ORIGIN + path);
  const entry = (en: string, ar: string, released?: string) =>
    [en, ar]
      .map(
        (path) => `  <url>
    <loc>${at(path)}</loc>${released ? `\n    <lastmod>${esc(released)}</lastmod>` : ""}
    <xhtml:link rel="alternate" hreflang="en" href="${at(en)}"/>
    <xhtml:link rel="alternate" hreflang="ar" href="${at(ar)}"/>
    <xhtml:link rel="alternate" hreflang="x-default" href="${at(en)}"/>
  </url>`,
      )
      .join("\n");
  const urls = [
    entry("/", "/ar"),
    ...(await catalog(env)).map((p) => entry(`/p/${p.id}`, `/ar/p/${p.id}`, newest(p.versions)?.released.slice(0, 10))),
  ];
  return new Response(
    `<?xml version="1.0" encoding="UTF-8"?>
<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9" xmlns:xhtml="http://www.w3.org/1999/xhtml">
${urls.join("\n")}
</urlset>
`,
    { headers: { "Content-Type": "application/xml; charset=utf-8", "Cache-Control": "public, max-age=300" } },
  );
}

/** GET /robots.txt: the pages are open to every crawler; the API is not a page. */
export function robots(env: Env): Response {
  return new Response(`User-agent: *\nAllow: /\nDisallow: /v1/\n\nSitemap: ${env.STORE_ORIGIN}/sitemap.xml\n`, {
    headers: { "Content-Type": "text/plain; charset=utf-8", "Cache-Control": "public, max-age=3600" },
  });
}
