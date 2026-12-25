// The review plugin's own screens in a real browser, in English and Arabic (Epic 62 story
// 62.08's test plan): the queue, an evaluation set, the rules and the vocabulary's import
// and export. The screen documents, words and action table are the plugin's
// (plugins/first-party/review); the home is stood in for by page.route, answering the
// actions as the review host ops do. Test data only.
import { readFileSync } from "node:fs";
import { expect, test, type Page } from "@playwright/test";

type Lang = "en" | "ar";
const ROOT = "../plugins/first-party/review"; // playwright runs in web/
const PLUGIN = "tv.maktaba.review";
const LIB = "11111111-1111-4111-8111-111111111111";
const TOKEN = "a".repeat(32);

const read = (path: string): unknown => JSON.parse(readFileSync(`${ROOT}/${path}`, "utf8"));
const WORDS: Record<Lang, Record<string, string>> = {
  en: read("i18n/en.json") as Record<string, string>,
  ar: read("i18n/ar.json") as Record<string, string>,
};

/** The manifest's [[trusted.action]] tables: each action's undo and confirm. */
function actionTable(): Record<string, { undo?: string; confirm?: string }> {
  const out: Record<string, { undo?: string; confirm?: string }> = {};
  const manifest = readFileSync(`${ROOT}/manifest.toml`, "utf8");
  for (const table of manifest.split(/^\[\[trusted\.action\]\]\s*$/m).slice(1)) {
    const body = table.split(/^\[/m)[0]!;
    const get = (k: string) => new RegExp(`^${k}\\s*=\\s*"([^"]*)"`, "m").exec(body)?.[1];
    const name = get("name");
    if (!name) continue;
    out[name] = {};
    const undo = get("undo");
    const confirm = get("confirm");
    if (undo) out[name].undo = undo;
    if (confirm) out[name].confirm = confirm;
  }
  return out;
}
const ACTIONS = actionTable();

const SCREENS: Record<string, string> = {
  queue: "/review",
  eval: "/review/eval/:setId",
  rules: "/review/rules",
  vocabulary: "/review/vocabulary",
};

const entries = () =>
  Object.entries(SCREENS).map(([id, path]) => ({
    plugin: PLUGIN,
    name: "Review & correct",
    id,
    path,
    apps: ["web"],
    role: "reviewer",
    db: "any",
    version: "1.0.0",
    state: "on",
  }));

const flag = (id: string, extra: Record<string, unknown> = {}) => ({
  id,
  video_id: "v1",
  video_title: "درس",
  library_id: LIB,
  original: "الصلوة",
  context: "قال الصلوة خير",
  direction: "rtl",
  span: { char_start: 4, char_len: 6, reasons: ["not_in_dictionary"] },
  candidates: [
    { text: "الصلوات", source: "dictionary" },
    { text: "الصلاة", source: "dictionary" },
  ],
  ...extra,
});

const evalItem = (id: string, seq: number, text: string, status = "pending") => ({
  id,
  video_id: "v1",
  video_title: "درس",
  segment_seq: seq,
  start_sec: seq * 5,
  end_sec: seq * 5 + 5,
  current_text: text,
  direction: "rtl",
  status,
});

/** What each review action answers, as the door wraps the op's result. */
function answer(name: string, args: Record<string, unknown>): unknown {
  switch (name) {
    case "flags.list":
      return {
        result: {
          items: [flag("a"), flag("b", { original: "teh", context: "teh cat", direction: "ltr" })],
          next_cursor: null,
        },
      };
    case "flags.resolve":
      return { result: { status: "corrected", edit_id: "e1" }, undo_args: { edit_id: "e1" } };
    case "summary":
      return { result: { open: 2, libraries: [], languages: {} } };
    case "flags.get":
      return { result: { before: "", after: "", verse: null } };
    case "eval.items":
      return {
        result: {
          items: [evalItem("i1", 0, "قال الشيخ رحمه الله"), evalItem("i2", 1, "الحمد لله")],
        },
      };
    case "eval.verify":
      return {
        result: { status: "verified", edit_id: null },
        undo_args: { set: args.set, item: args.item },
      };
    case "rules.list":
      return {
        result: {
          items: [
            {
              id: "r1",
              scope: "library",
              scope_id: LIB,
              wrong: "البخارى",
              right_text: "البخاري",
              action: "auto_apply",
              hits: 4,
            },
          ],
        },
      };
    case "rules.create":
      return { result: { id: "r2" }, undo_args: { id: "r2" } };
    case "vocabulary.list":
      return {
        result: { items: [{ id: "w1", term: "تيمية", kind: "name", language: "ar", uses: 3 }] },
      };
    case "vocabulary.import":
      return { result: { imported: 1, skipped: 0 } };
    case "vocabulary.export":
      return { result: { url: `/api/plugins/${PLUGIN}/downloads/${TOKEN}` } };
    case "clip.segment":
    case "flags.clip":
      return { result: { url: "/stream/clip/v1?sig=x", start: 0, end: 3, expires_at: "" } };
    default:
      return { result: {} };
  }
}

interface Calls {
  actions: Array<{ name: string; args: Record<string, unknown> }>;
  uploads: number;
  downloads: number;
}

async function open(page: Page, lang: Lang, path: string): Promise<Calls> {
  const calls: Calls = { actions: [], uploads: 0, downloads: 0 };
  await page.addInitScript((l) => localStorage.setItem("mkt:locale", l), lang);
  await page.route("**/api/**", async (route) => {
    const url = new URL(route.request().url());
    const p = url.pathname;
    if (p === "/api/auth/me")
      return route.fulfill({
        json: { user: { id: "u2", username: "rev", is_admin: false, rights: ["review"] } },
      });
    if (p === "/api/capabilities")
      return route.fulfill({ json: { features: {}, plugin_screens: "on" } });
    if (p === "/api/plugin-screens") return route.fulfill({ json: { screens: entries() } });
    if (p === "/api/libraries/summary")
      return route.fulfill({
        json: { items: [{ id: LIB, name: "Lessons", poster_video_ids: [] }] },
      });
    const scr = /^\/api\/plugins\/[^/]+\/screens\/([^/]+)$/.exec(p);
    if (scr) {
      const id = decodeURIComponent(scr[1]!);
      const l: Lang = url.searchParams.get("lang") === "ar" ? "ar" : "en";
      return route.fulfill({
        json: {
          plugin: PLUGIN,
          name: "Review & correct",
          id,
          path: SCREENS[id],
          role: "reviewer",
          version: "1.0.0",
          state: "on",
          lang: l,
          dir: l === "ar" ? "rtl" : "ltr",
          document: read(`ui/screens/${id}.json`),
          strings: WORDS[l],
          actions: ACTIONS,
        },
      });
    }
    if (/^\/api\/plugins\/[^/]+\/uploads$/.test(p)) {
      calls.uploads++;
      return route.fulfill({ json: { upload_id: "u".repeat(32) } });
    }
    if (p.endsWith(`/downloads/${TOKEN}`)) {
      calls.downloads++;
      // one use: the second read is gone
      return calls.downloads === 1
        ? route.fulfill({
            status: 200,
            headers: {
              "Content-Type": "text/csv",
              "Content-Disposition": 'attachment; filename="vocabulary.csv"',
            },
            body: "term,kind,language,variants\nتيمية,name,ar,\n",
          })
        : route.fulfill({ status: 404, json: { title: "gone", status: 404 } });
    }
    const act = /^\/api\/plugins\/[^/]+\/actions\/([^/]+)$/.exec(p);
    if (act) {
      const name = decodeURIComponent(act[1]!);
      const args = (route.request().postDataJSON() ?? {}) as Record<string, unknown>;
      calls.actions.push({ name, args });
      return route.fulfill({ json: answer(name, args) });
    }
    return route.fulfill({ status: 404, json: { title: "not found", status: 404 } });
  });
  await page.route("**/stream/**", (route) => route.fulfill({ status: 404, body: "" }));
  await page.goto(path);
  return calls;
}

/** A field's label: its words first (a select's name goes on with its options' words). */
const starts = (w: string) => new RegExp(`^${w.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")}`);

const argsOf = (calls: Calls, name: string) => () =>
  calls.actions.find((c) => c.name === name)?.args;

for (const lang of ["en", "ar"] as const) {
  const words = WORDS[lang];

  test(`the queue: 2 picks a candidate, Enter saves, U undoes (${lang})`, async ({ page }) => {
    const calls = await open(page, lang, "/review");
    await expect(page.getByRole("heading", { level: 1 })).toHaveText(words["screen.queue.title"]!);
    await expect(page.locator("html")).toHaveAttribute("dir", lang === "ar" ? "rtl" : "ltr");
    const line = page.locator("textarea[data-screen-line]");
    await expect(line).toHaveValue("قال الصلوة خير");
    await page.keyboard.press("Digit2");
    await expect(line).toHaveValue("قال الصلاة خير");
    await page.keyboard.press("Enter");
    await expect.poll(argsOf(calls, "flags.resolve")).toEqual({ id: "a", line: "قال الصلاة خير" });
    await expect(line).toHaveValue("teh cat");
    await page.keyboard.press("KeyU");
    await expect.poll(argsOf(calls, "transcript.undo")).toEqual({ edit_id: "e1" });
  });

  test(`an evaluation set opens on its first pending clip and Enter verifies it (${lang})`, async ({
    page,
  }) => {
    const calls = await open(page, lang, "/review/eval/es1");
    await expect(page.getByRole("heading", { level: 1 })).toHaveText(words["screen.eval.title"]!);
    const line = page.locator("textarea[data-screen-line]");
    await expect(line).toHaveValue("قال الشيخ رحمه الله");
    await expect(line).toHaveAttribute("dir", "rtl");
    await expect
      .poll(argsOf(calls, "eval.items"))
      .toEqual(expect.objectContaining({ set: "es1", pending_first: true }));
    await expect
      .poll(argsOf(calls, "clip.segment"))
      .toEqual({ video: "v1", seq: 0, start: 0, end: 5 });
    await page.keyboard.press("Enter");
    await expect
      .poll(argsOf(calls, "eval.verify"))
      .toEqual(expect.objectContaining({ set: "es1", item: "i1", action: "verify" }));
    await expect(line).toHaveValue("الحمد لله");
    await page.keyboard.press("KeyU");
    await expect.poll(argsOf(calls, "eval.undo")).toEqual({ set: "es1", item: "i1" });
  });

  test(`the rules: a reviewer lists and adds a library rule (${lang})`, async ({ page }) => {
    const calls = await open(page, lang, "/review/rules");
    await expect(page.getByRole("heading", { level: 1 })).toHaveText(words["screen.rules.title"]!);
    await expect(page.getByText("البخارى")).toBeVisible();
    const form = page.locator("[data-screen-form=add]");
    // a reviewer is offered library rules only
    await expect(form.getByLabel(starts(words["field.scope"]!)).locator("option")).toHaveCount(1);
    await form.getByLabel(starts(words["field.wrong"]!)).fill("الصلوة");
    await form.getByLabel(starts(words["field.right"]!)).fill("الصلاة");
    await form.getByLabel(starts(words["field.library"]!)).selectOption(LIB);
    await form.getByLabel(starts(words["field.language"]!)).selectOption("ar");
    await form.getByRole("button", { name: words["action.rule_add"] }).click();
    await expect.poll(argsOf(calls, "rules.create")).toEqual({
      form: expect.objectContaining({
        wrong: "الصلوة",
        right_text: "الصلاة",
        scope: "library",
        scope_id: LIB,
        language: "ar",
      }),
    });
  });

  test(`the vocabulary imports a CSV through an upload and exports once (${lang})`, async ({
    page,
  }) => {
    const calls = await open(page, lang, "/review/vocabulary");
    await expect(page.getByRole("heading", { level: 1 })).toHaveText(
      words["screen.vocabulary.title"]!
    );
    await expect(page.getByText("تيمية")).toBeVisible();
    const form = page.locator("[data-screen-form=import]");
    await form.locator("input[type=file]").setInputFiles({
      name: "words.csv",
      mimeType: "text/csv",
      buffer: Buffer.from("term,kind,language,variants\nتيمية,name,ar,\n"),
    });
    await form.getByRole("button", { name: words["action.vocab_import"] }).click();
    await expect.poll(() => calls.uploads).toBe(1);
    await expect
      .poll(argsOf(calls, "vocabulary.import"))
      .toEqual({ form: expect.objectContaining({ upload_id: "u".repeat(32) }) });

    const download = page.waitForEvent("download");
    await page.getByRole("button", { name: words["action.vocab_export"] }).click();
    expect((await download).suggestedFilename()).toMatch(/\.csv$|download/);
    await expect.poll(() => calls.downloads).toBe(1);
  });
}
