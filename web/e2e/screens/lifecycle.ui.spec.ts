// Review & correct turned off, removed and installed again, in a real browser, in English and
// Arabic (Epic 62 story 62.11's test plan). The home is stood in for by page.route: the
// plugin's state is a variable the walk changes, as the API's answers change with it
// (GET /api/plugin-screens lists an off plugin's screens to an admin with state "off", and
// its actions answer 409 plugin_off). The walk: on, the queue opens with its flags; removed,
// the nav entry is gone, every old /review URL says "Review & correct is off." with the data
// page, /review/languages opens the language packs under Settings, and the video page's word
// fix and its undo still work through the core's routes; installed again, the queue shows the
// same flags. Test data only.
import { readFileSync } from "node:fs";
import { expect, test, type Page } from "@playwright/test";

type Lang = "en" | "ar";
const ROOT = "../plugins/first-party/review"; // playwright runs in web/
const PLUGIN = "tv.maktaba.review";
const LIB = "11111111-1111-4111-8111-111111111111";

const json = (path: string): Record<string, string> =>
  JSON.parse(readFileSync(path, "utf8")) as Record<string, string>;
const PLUGIN_WORDS: Record<Lang, Record<string, string>> = {
  en: json(`${ROOT}/i18n/en.json`),
  ar: json(`${ROOT}/i18n/ar.json`),
};
const APP_WORDS: Record<Lang, Record<string, string>> = {
  en: json("src/i18n/en.json"),
  ar: json("src/i18n/ar.json"),
};

const SCREENS: Record<string, string> = {
  queue: "/review",
  studio: "/review/studio",
  rules: "/review/rules",
  history: "/review/history",
  vocabulary: "/review/vocabulary",
};

interface Home {
  on: boolean;
  actions: string[];
  fixes: Array<Record<string, unknown>>;
  undos: string[];
}

const flags = {
  items: [
    {
      id: "a",
      video_id: "v1",
      video_title: "Lesson",
      library_id: LIB,
      original: "teh",
      context: "teh cat sat",
      direction: "ltr",
      span: { char_start: 0, char_len: 3, reasons: ["not_in_dictionary"] },
      candidates: [{ text: "the", source: "dictionary" }],
    },
  ],
  next_cursor: null,
};

function entries(lang: Lang, on: boolean) {
  return Object.entries(SCREENS).map(([id, path]) => ({
    plugin: PLUGIN,
    name: PLUGIN_WORDS[lang]["fp.review.name"],
    id,
    path,
    apps: ["web"],
    role: id === "queue" ? "reviewer" : "admin",
    db: "any",
    version: "1.0.0",
    state: on ? "on" : "off",
    nav:
      id === "queue"
        ? {
            section: "manage",
            label: "screen.queue.nav",
            text: PLUGIN_WORDS[lang]["screen.queue.nav"],
            icon: "check",
            order: 10,
          }
        : undefined,
  }));
}

const off = {
  type: "https://maktaba.dev/problems/plugin-off",
  title: "plugin off",
  status: 409,
  code: "plugin_off",
  reason: "component_off:review.words",
  component: "review.words",
};

async function stand(page: Page, lang: Lang, home: Home): Promise<void> {
  await page.addInitScript((l) => localStorage.setItem("mkt:locale", l), lang);
  await page.route("**/api/**", async (route) => {
    const req = route.request();
    const url = new URL(req.url());
    const p = url.pathname;
    if (p === "/api/auth/me")
      return route.fulfill({
        json: { user: { id: "u1", username: "owner", is_admin: true, roles: [] } },
      });
    if (p === "/api/capabilities")
      return route.fulfill({ json: { features: {}, plugin_screens: "on" } });
    if (p === "/api/plugin-screens")
      return route.fulfill({ json: { screens: entries(lang, home.on) } });
    if (p === "/api/libraries/summary")
      return route.fulfill({
        json: { items: [{ id: LIB, name: "Lessons", poster_video_ids: [] }] },
      });
    const scr = /^\/api\/plugins\/[^/]+\/screens\/([^/]+)$/.exec(p);
    if (scr) {
      if (!home.on) return route.fulfill({ status: 409, json: off });
      const id = decodeURIComponent(scr[1]!);
      return route.fulfill({
        json: {
          plugin: PLUGIN,
          name: PLUGIN_WORDS[lang]["fp.review.name"],
          id,
          path: SCREENS[id],
          role: "reviewer",
          version: "1.0.0",
          state: "on",
          lang,
          dir: lang === "ar" ? "rtl" : "ltr",
          document: JSON.parse(readFileSync(`${ROOT}/ui/screens/${id}.json`, "utf8")) as unknown,
          strings: PLUGIN_WORDS[lang],
          actions: {},
        },
      });
    }
    const act = /^\/api\/plugins\/[^/]+\/actions\/([^/]+)$/.exec(p);
    if (act) {
      const name = decodeURIComponent(act[1]!);
      home.actions.push(name);
      if (!home.on) return route.fulfill({ status: 409, json: off });
      if (name === "flags.list") return route.fulfill({ json: { result: flags } });
      if (name === "summary")
        return route.fulfill({ json: { result: { open: 1, libraries: [], languages: {} } } });
      return route.fulfill({ json: { result: {} } });
    }
    // the review aliases answer plugin_off with the plugin off (the transcription page's line)
    if (p === "/api/review/summary") {
      if (!home.on) return route.fulfill({ status: 409, json: off });
      return route.fulfill({ json: { open: 1, libraries: [], languages: {} } });
    }
    // the core's own: the video page's fix and its undo, whatever the plugin's state
    if (p === "/api/videos/v1")
      return route.fulfill({
        json: {
          id: "v1",
          title: "Lesson",
          display_title: "Lesson",
          filename: "lesson.mp4",
          state: "ready",
          library_id: LIB,
          detected_language: "en",
        },
      });
    if (p === "/api/videos/v1/context")
      return route.fulfill({ json: { related_in_library: [], more_like_this: [] } });
    if (p === "/api/videos/v1/segments")
      return route.fulfill({
        json: {
          items: [
            { id: 1, seq: 1, start_sec: 0, end_sec: 4, text: "teh cat sat", raw: "teh cat sat" },
          ],
          can_review: true,
        },
      });
    if (p === "/api/videos/v1/transcript/words" && req.method() === "POST") {
      home.fixes.push(req.postDataJSON() as Record<string, unknown>);
      return route.fulfill({
        json: { segment_seq: 1, text: "the cat sat", flag_id: null, edit_id: "e1" },
      });
    }
    const undo = /^\/api\/review\/edits\/([^/]+)\/undo$/.exec(p);
    if (undo && req.method() === "POST") {
      home.undos.push(undo[1]!);
      return route.fulfill({ json: { undone: true } });
    }
    if (p === "/api/language-packs")
      return route.fulfill({
        json: {
          heard: { en: 3 },
          packs: [{ code: "en", state: "loaded", version: "1" }],
          components: [{ id: "lang.en", phase: "on" }],
        },
      });
    return route.fulfill({ status: 404, json: { title: "not found", status: 404 } });
  });
  await page.route("**/stream/**", (route) => route.fulfill({ status: 404, body: "" }));
  await page.route("**/ws/**", (route) => route.abort());
}

const plain = (s: string | null) => (s ?? "").replace(/[⁨⁩]/g, "");

for (const lang of ["en", "ar"] as const) {
  const pw = PLUGIN_WORDS[lang];
  const aw = APP_WORDS[lang];
  const offTitle = aw["pluginScreen.off.title"]!.replace("{name}", pw["fp.review.name"]!);

  test(`off, removed and installed again keeps the review and the video page's fix (${lang})`, async ({
    page,
  }) => {
    const home: Home = { on: true, actions: [], fixes: [], undos: [] };
    await stand(page, lang, home);

    // on: the queue opens with its flag, and Manage has the plugin's entry
    await page.goto("/review");
    await expect(page.getByRole("heading", { level: 1 })).toHaveText(pw["screen.queue.title"]!);
    await expect(page.locator("textarea[data-screen-line]")).toHaveValue("teh cat sat");
    await expect(page.locator('a[href="/review"]').first()).toBeAttached();

    // removed (and turned off: the API answers alike): the screens and the nav are gone
    home.on = false;
    for (const path of ["/review", "/review/rules", "/review/studio", "/review/history"]) {
      await page.goto(path);
      const offPage = page.getByTestId("screen-off");
      await expect(offPage).toBeVisible();
      expect(plain(await offPage.locator("h1").textContent())).toBe(offTitle);
      await expect(
        offPage.getByRole("link", { name: aw["pluginScreen.off.data"] })
      ).toHaveAttribute("href", `/settings/plugins/${PLUGIN}/data`);
    }
    await expect(page.locator('nav a[href="/review"]')).toHaveCount(0);

    // the language packs moved to Settings → Components; the old address still leads there
    await page.goto("/review/languages");
    await expect(page).toHaveURL(/\/settings\/components\/languages$/);
    await expect(page.getByRole("heading", { name: aw["wordReview.packs.title"] })).toBeVisible();

    // the video page's word fix and its undo are the core's: they work with the plugin off
    await page.goto("/videos/v1?tab=transcript");
    await page.getByRole("button", { name: aw["transcript.edit.toggle"] }).click();
    await page.getByRole("button", { name: "teh", exact: true }).click();
    const field = page
      .getByRole("group", { name: aw["transcript.edit.popover"] })
      .getByRole("textbox");
    await field.fill("the");
    await page.getByRole("button", { name: aw["transcript.edit.save"], exact: true }).click();
    await expect.poll(() => home.fixes.length).toBe(1);
    expect(home.fixes[0]).toEqual(expect.objectContaining({ before: "teh", text: "the" }));
    await page.getByRole("button", { name: aw["review.undo"], exact: true }).click();
    await expect.poll(() => home.undos).toEqual(["e1"]);

    // installed again and on: the queue shows the same flag
    home.on = true;
    await page.goto("/review");
    await expect(page.getByRole("heading", { level: 1 })).toHaveText(pw["screen.queue.title"]!);
    await expect(page.locator("textarea[data-screen-line]")).toHaveValue("teh cat sat");
    await expect(page.locator("html")).toHaveAttribute("dir", lang === "ar" ? "rtl" : "ltr");
  });
}
