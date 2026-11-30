// The store's social cards (brand/card-en.png, brand/card-ar.png, 1200×630), drawn as
// maktaba.tv's part B card is (web/packages/website/scripts/cards.mjs): dark, the wordmark at
// the top, the line in the display face, the arch at the inline end and the address at the
// foot. Rendered by a browser from brand/brand.css's own tokens and fonts, then committed: the
// store's build only copies them.
//
//   node brand/cards.mjs   (with Playwright's chromium installed: npx playwright install chromium)
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

const HERE = path.dirname(fileURLToPath(import.meta.url));
const WEBSITE = path.resolve(HERE, "../../web/packages/website");
const pw = await import(process.env.PLAYWRIGHT ?? "playwright");
const chromium = pw.chromium ?? pw.default.chromium;

const font = (f) => `data:font/woff2;base64,${fs.readFileSync(path.join(WEBSITE, `static/fonts/${f}.woff2`)).toString("base64")}`;
const icon = `data:image/svg+xml;base64,${fs.readFileSync(path.join(WEBSITE, "static/icon.svg")).toString("base64")}`;
const ARCH = `<svg class="arch" viewBox="0 0 360 460"><defs><radialGradient id="lamp" cx="180" cy="372" r="190" gradientUnits="userSpaceOnUse"><stop offset="0" stop-color="#E3B252" stop-opacity="0.34"/><stop offset="0.55" stop-color="#E3B252" stop-opacity="0.08"/><stop offset="1" stop-color="#E3B252" stop-opacity="0"/></radialGradient></defs><path d="M42 460V220C42 164 90 136 138 112C164 99 177 80 180 60C183 80 196 99 222 112C270 136 318 164 318 220V460Z" fill="url(#lamp)"/><path class="line" d="M24 460V214C24 150 76 118 128 92C158 77 176 52 180 22C184 52 202 77 232 92C284 118 336 150 336 214V460"/><path class="line soft" d="M42 460V220C42 164 90 136 138 112C164 99 177 80 180 60C183 80 196 99 222 112C270 136 318 164 318 220V460"/><path class="line" d="M112 392C140 378 166 378 180 390C194 378 220 378 248 392M180 390V366M112 392V404C140 392 166 392 180 404C194 392 220 392 248 404V392"/></svg>`;

const WORDS = {
  en: { name: "Maktaba", store: "Plugins", line: "Plugins for your Maktaba", sub: "Checked, signed, and run at home." },
  ar: { name: "مكتبة", store: "الإضافات", line: "إضافات لمكتبتكم", sub: "مفحوصة وموقَّعة، وتعمل في بيتكم." },
};

const html = (lang) => {
  const w = WORDS[lang];
  return `<!doctype html><html lang="${lang}" dir="${lang === "ar" ? "rtl" : "ltr"}"><head><meta charset="utf-8"><style>
@font-face{font-family:T;font-weight:400;src:url(${font("maktaba-text-400-latin")})}
@font-face{font-family:T;font-weight:400;src:url(${font("maktaba-text-400-arabic")});unicode-range:U+0600-06FF,U+FB50-FDFF,U+FE70-FEFF}
@font-face{font-family:D;font-weight:700;src:url(${font("maktaba-display-700-latin")})}
@font-face{font-family:D;font-weight:700;src:url(${font("maktaba-display-700-arabic")});unicode-range:U+0600-06FF}
*{box-sizing:border-box}html,body{margin:0}
body{inline-size:1200px;block-size:630px;overflow:hidden;position:relative;color:#E8ECF3;font-family:T;
  background:radial-gradient(60% 70% at 78% 100%,rgba(227,178,82,.16),transparent 70%),#0B111C}
:root[dir=rtl] body{background:radial-gradient(60% 70% at 22% 100%,rgba(227,178,82,.16),transparent 70%),#0B111C}
.top{position:absolute;inset-block-start:72px;inset-inline-start:80px;display:flex;align-items:center;gap:20px;font-family:D;font-weight:700;font-size:44px;line-height:1}
.top img{inline-size:64px;block-size:64px}.rule{inline-size:2px;block-size:44px;background:#E3B252;opacity:.6}
.top .store{font-family:T;font-weight:400;font-size:34px;color:#A9B3C4}
:lang(ar) .top .name{font-size:52px}
h1{position:absolute;inset-inline-start:80px;inset-block-start:230px;margin:0;max-inline-size:700px;font-family:D;font-weight:700;font-size:76px;line-height:1.15}
:lang(ar) h1{font-size:84px;line-height:1.4}
.sub{position:absolute;inset-inline-start:80px;inset-block-start:${lang === "ar" ? 400 : 420}px;margin:0;font-size:32px;color:#A9B3C4}
.foot{position:absolute;inset-inline-start:80px;inset-block-end:56px;font-size:26px;color:#E3B252}
.arch{position:absolute;inset-block-end:-1px;inset-inline-end:90px;block-size:500px}
.arch .line{fill:none;stroke:#E3B252;stroke-width:3;opacity:.7}.arch .soft{opacity:.3}
</style></head><body>
<div class="top"><img src="${icon}" alt=""><span class="name">${w.name}</span><span class="rule"></span><span class="store">${w.store}</span></div>
<h1>${w.line}</h1><p class="sub">${w.sub}</p><p class="foot"><span dir="ltr">plugins.maktaba.tv</span></p>${ARCH}
</body></html>`;
};

const browser = await chromium.launch();
const page = await browser.newPage({ viewport: { width: 1200, height: 630 } });
for (const lang of ["en", "ar"]) {
  await page.setContent(html(lang));
  await page.evaluate(() => document.fonts.ready);
  const out = path.join(HERE, `card-${lang}.png`);
  await page.screenshot({ path: out });
  console.log(out, fs.statSync(out).size);
}
await browser.close();
