import { chromium } from "@playwright/test";
// The cloud user app's reference screenshots (web/screenshots/cloud-web/): the front page,
// sign-in and the homes list, in English and Arabic, at desktop and phone width, dark (and the
// front page light), against the test's own API (no cloud involved). With `pnpm dev:cloud` on
// :5174: node cloud/e2e/shots.mjs [out-dir]. Demo data: men's names only.
const out = process.argv[2] ?? new URL("../../screenshots/cloud-web/", import.meta.url).pathname;
const USER = {
  id: "u1",
  email: "sami@example.com",
  email_verified: true,
  display_name: "Sami",
  plan: "free",
  role: "user",
};
const HOMES = [
  {
    server_id: "0a1b2c3d-0000-4000-8000-000000000000",
    name: "Living room",
    slug: "living",
    online: true,
    linked: true,
    owned: true,
    relay_url: "https://living.relay.maktaba.tv",
    connections: [{ url: "https://living.relay.maktaba.tv", kind: "relay" }],
  },
  {
    server_id: "0a1b2c3d-0000-4000-8000-000000000001",
    name: "Grandpa's house",
    slug: "grandpa",
    online: false,
    linked: true,
    owned: false,
    relay_url: "https://grandpa.relay.maktaba.tv",
    connections: [],
  },
];
const b = await chromium.launch();
const shots = [
  ["home", "/", false],
  ["sign-in", "/sign-in", false],
  ["homes", "/homes", true],
];
for (const scheme of ["dark", "light"])
  for (const [name, path, signedIn] of shots)
    for (const locale of ["en", "ar"])
      for (const [vw, w, h] of [
        ["desktop", 1280, 860],
        ["phone", 390, 844],
      ]) {
        if (scheme === "light" && !(name === "home" && vw === "desktop")) continue;
        const p = await b.newPage({
          viewport: { width: w, height: h },
          colorScheme: scheme,
          deviceScaleFactor: 1,
        });
        await p.addInitScript((l) => localStorage.setItem("mkt:cloud:locale", l), locale);
        await p.route("**/v1/**", (r) => {
          const u = new URL(r.request().url()).pathname;
          const j = (s, body) =>
            r.fulfill({ status: s, contentType: "application/json", body: JSON.stringify(body) });
          if (u === "/v1/auth/refresh")
            return signedIn
              ? j(200, { access_token: "t", expires_in: 900, user: USER })
              : j(401, { error: "no_session" });
          if (u === "/v1/auth/providers") return j(200, { google: true, apple: true });
          if (u === "/v1/homes") return j(200, { homes: HOMES });
          return j(404, { error: "not_found", message: "" });
        });
        await p.route("https://status.maktaba.tv/**", (r) => r.fulfill({ status: 404, body: "" }));
        await p.goto("http://localhost:5174" + path, { waitUntil: "networkidle" });
        await p.evaluate(() => document.fonts.ready);
        await p.waitForTimeout(300);
        await p.screenshot({
          path: `${out}/${name}-${locale}-${vw}-${scheme}.png`,
          fullPage: true,
        });
        await p.close();
      }
await b.close();
