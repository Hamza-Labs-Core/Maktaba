// The store's social cards (brand/card-en.png, brand/card-ar.png, 1200×630) and the developer
// site's (web/packages/devportal/static/assets/card-en.png and card-ar.png), drawn as
// maktaba.tv's part B card is (web/packages/website/scripts/cards.mjs): dark, the wordmark at
// the top, the line in the display face, the hero illustration at the inline end and the address at the
// foot. Rendered by a browser from brand/brand.css's own tokens and fonts, then committed: the
// builds only copy them.
//
//   node brand/cards.mjs [store|developers]   (both without a name; after npm ci in web/packages/website, for sharp, and with
//                           Playwright's chromium installed: npx playwright install chromium)
import fs from "node:fs";
import { createRequire } from "node:module";
import path from "node:path";
import { fileURLToPath } from "node:url";

const HERE = path.dirname(fileURLToPath(import.meta.url));
const WEBSITE = path.resolve(HERE, "../../web/packages/website");
// the site's sharp: a card is reduced to a 256-colour palette (dithered), well under the store's
// 250 KB for a card, which the illustration's soft light would pass in full colour
const { default: sharp } = await import(createRequire(path.join(WEBSITE, "package.json")).resolve("sharp"));
const pw = await import(process.env.PLAYWRIGHT ?? "playwright");
const chromium = pw.chromium ?? pw.default.chromium;

const font = (f) => `data:font/woff2;base64,${fs.readFileSync(path.join(WEBSITE, `static/fonts/${f}.woff2`)).toString("base64")}`;
const icon = `data:image/svg+xml;base64,${fs.readFileSync(path.join(WEBSITE, "static/icon.svg")).toString("base64")}`;
const art = `data:image/png;base64,${fs.readFileSync(path.join(WEBSITE, "design/art/arch-book-hero.png")).toString("base64")}`;

const SITES = {
  store: {
    out: HERE,
    address: "plugins.maktaba.tv",
    en: { name: "Maktaba", store: "Plugins", line: "Plugins for your Maktaba", sub: "Checked, signed, and run at home." },
    ar: { name: "مكتبة", store: "الإضافات", line: "إضافات لمكتبتكم", sub: "مفحوصة وموقَّعة، وتعمل في بيتكم." },
  },
  developers: {
    out: path.resolve(HERE, "../../web/packages/devportal/static/assets"),
    address: "maktaba.dev",
    en: { name: "Maktaba", store: "Developers", line: "Build with Maktaba", sub: "Plugins, the API, and the source." },
    ar: { name: "مكتبة", store: "المطوّرون", line: "ابنِ مع مكتبة", sub: "الإضافات والواجهة البرمجية والشيفرة المصدرية." },
  },
};

const html = (site, lang) => {
  const w = site[lang];
  return `<!doctype html><html lang="${lang}" dir="${lang === "ar" ? "rtl" : "ltr"}"><head><meta charset="utf-8"><style>
@font-face{font-family:T;font-weight:400;src:url(${font("maktaba-text-400-latin")})}
@font-face{font-family:T;font-weight:400;src:url(${font("maktaba-text-400-arabic")});unicode-range:U+0600-06FF,U+FB50-FDFF,U+FE70-FEFF}
@font-face{font-family:D;font-weight:700;src:url(${font("maktaba-display-700-latin")})}
@font-face{font-family:D;font-weight:700;src:url(${font("maktaba-display-700-arabic")});unicode-range:U+0600-06FF}
*{box-sizing:border-box}html,body{margin:0}
body{inline-size:1200px;block-size:630px;overflow:hidden;position:relative;color:#E8ECF3;font-family:T;
  background:#0B111C}
.top{position:absolute;inset-block-start:72px;inset-inline-start:80px;display:flex;align-items:center;gap:20px;font-family:D;font-weight:700;font-size:44px;line-height:1}
.top img{inline-size:64px;block-size:64px}.rule{inline-size:2px;block-size:44px;background:#E3B252;opacity:.6}
.top .store{font-family:T;font-weight:400;font-size:34px;color:#A9B3C4}
:lang(ar) .top .name{font-size:52px}
h1{position:absolute;inset-inline-start:80px;inset-block-start:230px;margin:0;max-inline-size:700px;font-family:D;font-weight:700;font-size:76px;line-height:1.15}
:lang(ar) h1{font-size:84px;line-height:1.4}
.sub{position:absolute;inset-inline-start:80px;inset-block-start:${lang === "ar" ? 400 : 420}px;margin:0;font-size:32px;color:#A9B3C4}
.foot{position:absolute;inset-inline-start:80px;inset-block-end:56px;font-size:26px;color:#E3B252}
.stage{position:absolute;inset:0;overflow:hidden}
.stage img{position:absolute;inset-block-start:0;inset-inline-end:-100px;block-size:630px;inline-size:840px;
  mask-image:linear-gradient(90deg,transparent,#000 27%,#000 73%,transparent)}
</style></head><body>
<div class="stage"><img src="${art}" alt=""></div>
<div class="top"><img src="${icon}" alt=""><span class="name">${w.name}</span><span class="rule"></span><span class="store">${w.store}</span></div>
<h1>${w.line}</h1><p class="sub">${w.sub}</p><p class="foot"><span dir="ltr">${site.address}</span></p>
</body></html>`;
};

const browser = await chromium.launch();
const page = await browser.newPage({ viewport: { width: 1200, height: 630 } });
const asked = process.argv.slice(2);
for (const name of asked.length ? asked : Object.keys(SITES)) {
  const site = SITES[name];
  if (!site) throw new Error(`no site ${name}: ${Object.keys(SITES).join(", ")}`);
  for (const lang of ["en", "ar"]) {
    await page.setContent(html(site, lang));
    await page.evaluate(() => document.fonts.ready);
    const out = path.join(site.out, `card-${lang}.png`);
    await sharp(await page.screenshot()).removeAlpha().png({ palette: true, effort: 10 }).toFile(out);
    console.log(out, fs.statSync(out).size);
  }
}
await browser.close();
