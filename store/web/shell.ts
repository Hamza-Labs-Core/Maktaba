// The listing pages' shell: maktaba.tv's look on plugins.maktaba.tv. The header is the site's
// (web/packages/website/scripts/shell.mjs, part B): the wordmark, which goes to maktaba.tv, with
// the store's name after it, then Plugins, Developers, Help and Download, the Sign in action and
// the language switch; the footer is the site's four groups and the line to the other language. The stylesheet, the
// fonts, the icon and the social cards are /brand/ (brand/build.mjs, published with the
// console's assets), so the page itself stays small and its CSP names only 'self'.
//
// No script: without one the nav stays a row, wrapped under the wordmark on a phone (the
// site's html:not(.js) rule), so the header needs no Menu button.
//
// The listing pages are cached publicly (listing.ts, max-age=300), so the header never knows
// who is signed in: it always offers Sign in, and /signin (the console) shows a signed-in
// visitor their account instead of the form.

export type Lang = "en" | "ar";

export const TV = "https://maktaba.tv";
export const DEV = "https://maktaba.dev";
export const GITHUB = "https://github.com/Hamza-Labs-Core/Maktaba";

/** The fonts each language preloads (brand/build.mjs, PRELOAD). */
const PRELOAD: Record<Lang, string[]> = {
  en: ["maktaba-text-400-latin", "maktaba-text-600-latin"],
  ar: ["maktaba-text-400-arabic", "maktaba-text-600-arabic", "maktaba-text-400-latin", "maktaba-text-600-latin"],
};

/** The CSP of a listing page: everything from this origin, the catalogue's images from the CDN,
 * inline style for a plugin's flow chart, and a script only by its hash (`script`). */
export function listingCsp(script?: string): string {
  return [
    "default-src 'none'",
    "style-src 'self' 'unsafe-inline'",
    "font-src 'self'",
    "img-src 'self' https://plugins-cdn.maktaba.tv",
    "base-uri 'none'",
    "frame-ancestors 'none'",
    "form-action 'none'",
    ...(script ? [`script-src ${script}`] : []),
  ].join("; ");
}

/** HTML-escapes text: a plugin's words and reviews are shown as text, never as markup. */
export function esc(s: unknown): string {
  return String(s ?? "").replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[c]!);
}

const tv = (lang: Lang, p: string) => `${TV}${lang === "ar" ? "/ar" : ""}${p}`;

export const SHELL = {
  en: {
    name: "Maktaba",
    store: "Plugins",
    title: "Maktaba Plugins",
    homeName: "Maktaba, on maktaba.tv",
    skip: "Skip to the page",
    nav: "Main",
    plugins: "Plugins",
    developers: "Developers",
    signin: "Sign in",
    help: "Help",
    download: "Download",
    other: { lang: "ar", dir: "rtl", label: "العربية" },
    readIn: "اقرأ هذه الصفحة بالعربية",
    footerNav: "Site",
    footerAbout:
      "The plugin store for Maktaba, which keeps a household’s films and series on its own computer. Every plugin here is checked and signed, and runs at home.",
    groups: (): [string, [string, string][]][] => [
      [
        "Plugins",
        [
          ["All plugins", "/"],
          ["Sign in", "/signin"],
          ["Developer console", "/developers"],
        ],
      ],
      [
        "Maktaba",
        [
          ["maktaba.tv", `${TV}/`],
          ["Download", tv("en", "/download/")],
          ["Help topics", tv("en", "/help/")],
        ],
      ],
      [
        "For developers",
        [
          ["Writing a plugin, on maktaba.dev", `${DEV}/plugins/`],
          ["Source on GitHub", GITHUB],
        ],
      ],
      [
        "Legal",
        [
          ["Privacy", tv("en", "/legal/privacy/")],
          ["Terms", tv("en", "/legal/terms/")],
        ],
      ],
    ],
    copyright: "© 2026 Hamza Labs",
  },
  ar: {
    name: "مكتبة",
    store: "الإضافات",
    title: "إضافات مكتبة",
    homeName: "مكتبة، على maktaba.tv",
    skip: "الانتقال إلى محتوى الصفحة",
    nav: "الرئيسية",
    plugins: "الإضافات",
    developers: "المطوّرون",
    signin: "تسجيل الدخول",
    help: "المساعدة",
    download: "التنزيل",
    other: { lang: "en", dir: "ltr", label: "English" },
    readIn: "Read this page in English",
    footerNav: "روابط الموقع",
    footerAbout:
      "متجر الإضافات لبرنامج مكتبة، الذي يحفظ أفلام البيت ومسلسلاته على حاسوبه الخاص. كل إضافة هنا مفحوصة وموقَّعة، وتعمل في البيت.",
    groups: (): [string, [string, string][]][] => [
      [
        "الإضافات",
        [
          ["كل الإضافات", "/ar"],
          ["تسجيل الدخول", "/signin"],
          ["لوحة المطوّرين", "/developers"],
        ],
      ],
      [
        "مكتبة",
        [
          ["maktaba.tv", `${TV}/ar/`],
          ["التنزيل", tv("ar", "/download/")],
          ["مواضيع المساعدة", tv("ar", "/help/")],
        ],
      ],
      [
        "للمطوّرين",
        [
          ["كتابة إضافة، على maktaba.dev", `${DEV}/ar/plugins/`],
          ["الشيفرة المصدرية على GitHub", GITHUB],
        ],
      ],
      [
        "الشؤون القانونية",
        [
          ["الخصوصية", tv("ar", "/legal/privacy/")],
          ["شروط الاستخدام", tv("ar", "/legal/terms/")],
        ],
      ],
    ],
    copyright: "© 2026 Hamza Labs",
  },
} as const;

/** The icons the shell draws (maktaba.tv's: a 24-unit grid at 20 px, currentColor). */
const svg = (body: string, mirror = false) =>
  `<svg${mirror ? ' class="dir-icon"' : ""} width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true" focusable="false">${body}</svg>`;
export const ICONS = {
  out: svg('<path d="M14 5h5v5M19 5l-8 8M18 14v4a1 1 0 0 1-1 1H6a1 1 0 0 1-1-1V7a1 1 0 0 1 1-1h4"/>', true),
  lang: svg(
    '<circle cx="12" cy="12" r="8.5"/><path d="M3.5 12h17M12 3.5c2.6 2.6 3.6 5.6 3.6 8.5s-1 5.9-3.6 8.5c-2.6-2.6-3.6-5.6-3.6-8.5s1-5.9 3.6-8.5z"/>',
  ),
  onward: svg('<path d="M5 12h14M13 6l6 6-6 6"/>', true),
};

/** The arch of the app's icon, the front door's one decoration (maktaba.tv's ARCH), with
 * a geometric modular star motif above the open book for Maktaba Plugins. */
export const ARCH = `<svg class="arch" data-nomirror viewBox="0 0 360 460" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true" focusable="false"><defs><radialGradient id="lamp" cx="180" cy="282" r="185" gradientUnits="userSpaceOnUse"><stop offset="0" stop-opacity="0.22"/><stop offset="0.55" stop-opacity="0.05"/><stop offset="1" stop-opacity="0"/></radialGradient></defs><path d="M42 460V220C42 164 90 136 138 112C164 99 177 80 180 60C183 80 196 99 222 112C270 136 318 164 318 220V460Z" fill="url(#lamp)"/><path class="line" d="M24 460V214C24 150 76 118 128 92C158 77 176 52 180 22C184 52 202 77 232 92C284 118 336 150 336 214V460"/><path class="line soft" d="M42 460V220C42 164 90 136 138 112C164 99 177 80 180 60C183 80 196 99 222 112C270 136 318 164 318 220V460"/><path class="line soft" d="M180 60V140M193 151A74 74 0 0 1 253 211M253 237A74 74 0 0 1 193 297M167 297A74 74 0 0 1 107 237M107 211A74 74 0 0 1 167 151M180 200L204 224L180 248L156 224ZM163 207H197V241H163Z"/><path class="line" d="M138 182H222V266H138ZM180 164L240 224L180 284L120 224ZM180 218L186 224L180 230L174 224ZM180 144L186 150L180 156L174 150ZM180 292L186 298L180 304L174 298ZM106 218L112 224L106 230L100 224ZM254 218L260 224L254 230L248 224Z"/><path class="line" d="M108 356C136 350 164 358 180 374C196 358 224 350 252 356L256 398C226 392 196 400 180 414C164 400 134 392 104 398ZM180 374V414M107 368L97 370L93 408C128 403 160 410 180 424C200 410 232 403 267 408L263 370L253 368"/><path class="line soft" d="M121 371C141 368 159 373 171 383M119 384C139 381 159 386 171 396M239 371C219 368 201 373 189 383M241 384C221 381 201 386 189 396M180 414V424"/></svg>`;

/** The lockup: the app icon, the name in the display face, the rule, and the store's name. */
export function wordmark(lang: Lang, size: 28 | 32 = 32): string {
  const t = SHELL[lang];
  return `<span class="wordmark${size === 28 ? " wm-28" : ""}"><img src="/brand/icon.svg" width="${size}" height="${size}" alt=""><span class="wm-name">${esc(t.name)}</span><span class="wm-rule"></span><span class="wm-store">${esc(t.store)}</span></span>`;
}

const external = (href: string) => /^https?:/.test(href);

/** The store path's twin in the other language. */
export function twinOf(lang: Lang, path: string): string {
  if (lang === "ar") return path.replace(/^\/ar(?=\/|$)/, "") || "/";
  return path === "/" ? "/ar" : `/ar${path}`;
}

export function header(lang: Lang, path: string, current: "plugins" | null = null): string {
  const t = SHELL[lang];
  const o = t.other;
  const item = (key: "plugins" | "developers" | "help" | "download", href: string) =>
    `<li><a href="${href}"${current === key ? ' aria-current="page"' : ""}>${esc(t[key])}${external(href) ? ` ${ICONS.out}` : ""}</a></li>`;
  return `<a class="skip" href="#main">${esc(t.skip)}</a>
<header class="site-header">
  <div class="frame bar">
    <a class="mark" href="${tv(lang, "/")}" aria-label="${esc(t.homeName)}">${wordmark(lang)}</a>
    <nav class="nav" id="site-nav" aria-label="${esc(t.nav)}">
      <ul>
        ${item("plugins", lang === "ar" ? "/ar" : "/")}
        ${item("developers", "/developers")}
        ${item("help", tv(lang, "/help/"))}
        ${item("download", tv(lang, "/download/"))}
      </ul>
    </nav>
    <a class="button quiet signin" href="/signin">${esc(t.signin)}</a>
    <a class="lang-switch" href="${twinOf(lang, path)}" hreflang="${o.lang}" lang="${o.lang}" dir="${o.dir}">${ICONS.lang}<span>${esc(o.label)}</span></a>
  </div>
</header>`;
}

export function footer(lang: Lang, path: string): string {
  const t = SHELL[lang];
  const o = t.other;
  const groups = t
    .groups()
    .map(
      ([title, links]) =>
        `<div><h2>${esc(title)}</h2><ul>${links
          .map(([text, href]) => `<li><a href="${href}">${esc(text)}${external(href) ? ` ${ICONS.out}` : ""}</a></li>`)
          .join("")}</ul></div>`,
    )
    .join("\n    ");
  return `<footer class="site-footer">
  <nav class="frame cols" aria-label="${esc(t.footerNav)}">
    <div class="about"><a class="mark" href="${tv(lang, "/")}" aria-label="${esc(t.homeName)}">${wordmark(lang, 28)}</a><p>${esc(t.footerAbout)}</p></div>
    ${groups}
  </nav>
  <div class="frame"><div class="base"><p><span dir="ltr">${esc(t.copyright)}</span></p><a href="${twinOf(lang, path)}" hreflang="${o.lang}" lang="${o.lang}" dir="${o.dir}">${esc(t.readIn)}</a></div></div>
</footer>`;
}

/** The <head>'s shared part: fonts, stylesheet, icons, theme colours and the social card. */
export function head(lang: Lang, opts: { title: string; description: string; path: string; origin: string }): string {
  const en = `${opts.origin}${lang === "ar" ? twinOf("ar", opts.path) : opts.path}`;
  const ar = `${opts.origin}${lang === "ar" ? opts.path : twinOf("en", opts.path)}`;
  const url = `${opts.origin}${opts.path}`;
  const card = `${opts.origin}/brand/card-${lang}.png`;
  return `<meta name="color-scheme" content="dark light">
<meta name="theme-color" content="#0B111C" media="(prefers-color-scheme: dark)">
<meta name="theme-color" content="#FFFFFF" media="(prefers-color-scheme: light)">
<title>${esc(opts.title)}</title>
<meta name="description" content="${esc(opts.description)}">
<link rel="canonical" href="${esc(url)}">
<link rel="alternate" hreflang="en" href="${esc(en)}">
<link rel="alternate" hreflang="ar" href="${esc(ar)}">
<link rel="alternate" hreflang="x-default" href="${esc(en)}">
${PRELOAD[lang].map((f) => `<link rel="preload" href="/brand/fonts/${f}.woff2" as="font" type="font/woff2" crossorigin>`).join("\n")}
<link rel="stylesheet" href="/brand/brand.css">
<link rel="icon" href="/brand/icon.svg" type="image/svg+xml">
<meta property="og:type" content="website">
<meta property="og:site_name" content="${esc(SHELL[lang].title)}">
<meta property="og:title" content="${esc(opts.title)}">
<meta property="og:description" content="${esc(opts.description)}">
<meta property="og:url" content="${esc(url)}">
<meta property="og:locale" content="${lang === "ar" ? "ar_AR" : "en_US"}">
<meta property="og:image" content="${esc(card)}">
<meta property="og:image:width" content="1200">
<meta property="og:image:height" content="630">
<meta name="twitter:card" content="summary_large_image">`;
}
