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
const ARCH = `<svg class="arch" data-nomirror viewBox="0 0 360 460" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true" focusable="false"><defs><radialGradient id="lamp" cx="180" cy="282" r="185" gradientUnits="userSpaceOnUse"><stop offset="0" stop-color="#E3B252" stop-opacity="0.22"/><stop offset="0.55" stop-color="#E3B252" stop-opacity="0.05"/><stop offset="1" stop-color="#E3B252" stop-opacity="0"/></radialGradient></defs><path d="M42 460V220C42 164 90 136 138 112C164 99 177 80 180 60C183 80 196 99 222 112C270 136 318 164 318 220V460Z" fill="url(#lamp)"/><path class="line" d="M24 460V214C24 150 76 118 128 92C158 77 176 52 180 22C184 52 202 77 232 92C284 118 336 150 336 214V460"/><path class="line soft" d="M42 460V220C42 164 90 136 138 112C164 99 177 80 180 60C183 80 196 99 222 112C270 136 318 164 318 220V460"/><path class="line soft" d="M180 60V140M193 151A74 74 0 0 1 253 211M253 237A74 74 0 0 1 193 297M167 297A74 74 0 0 1 107 237M107 211A74 74 0 0 1 167 151M180 200L204 224L180 248L156 224ZM163 207H197V241H163Z"/><path class="line" d="M138 182H222V266H138ZM180 164L240 224L180 284L120 224ZM180 218L186 224L180 230L174 224ZM180 144L186 150L180 156L174 150ZM180 292L186 298L180 304L174 298ZM106 218L112 224L106 230L100 224ZM254 218L260 224L254 230L248 224Z"/><path class="line" d="M108 356C136 350 164 358 180 374C196 358 224 350 252 356L256 398C226 392 196 400 180 414C164 400 134 392 104 398ZM180 374V414M107 368L97 370L93 408C128 403 160 410 180 424C200 410 232 403 267 408L263 370L253 368"/><path class="line soft" d="M121 371C141 368 159 373 171 383M119 384C139 381 159 386 171 396M239 371C219 368 201 373 189 383M241 384C221 381 201 386 189 396M180 414V424"/></svg>`;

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
.arch .line{fill:none;stroke:#E3B252;stroke-width:2.5;opacity:.72}.arch .soft{opacity:.32}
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
