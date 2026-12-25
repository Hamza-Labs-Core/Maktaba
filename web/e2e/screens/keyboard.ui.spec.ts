// A fixture plugin's screen worked by keyboard alone, with undo, in English and Arabic (Epic
// 62 story 62.04's test plan). The home is stood in for by page.route: a reviewer who is no
// admin, plugin screens on, the review plugin's queue at /review in place of the core page,
// and its actions. Test data only.
import { expect, test, type Page } from "@playwright/test";
import {
  ENTRY,
  EVERY_BLOCK,
  answerAction,
  screenAnswer,
} from "../../src/test/fixtures/pluginScreen";

type Lang = "en" | "ar";

interface Call {
  name: string;
  args: Record<string, unknown>;
}

async function open(page: Page, lang: Lang): Promise<Call[]> {
  const calls: Call[] = [];
  await page.addInitScript((l) => localStorage.setItem("mkt:locale", l), lang);
  await page.route("**/api/**", async (route) => {
    const url = new URL(route.request().url());
    const path = url.pathname;
    if (path === "/api/auth/me")
      return route.fulfill({
        json: { user: { id: "u2", username: "rev", is_admin: false, rights: ["review"] } },
      });
    if (path === "/api/capabilities")
      return route.fulfill({ json: { features: {}, plugin_screens: "on" } });
    if (path === "/api/plugin-screens") return route.fulfill({ json: { screens: [ENTRY] } });
    if (/^\/api\/plugins\/[^/]+\/screens\//.test(path))
      return route.fulfill({
        json: screenAnswer(url.searchParams.get("lang") === "ar" ? "ar" : "en", EVERY_BLOCK),
      });
    const act = /^\/api\/plugins\/[^/]+\/actions\/([^/]+)$/.exec(path);
    if (act) {
      const name = decodeURIComponent(act[1]!);
      const args = (route.request().postDataJSON() ?? {}) as Record<string, unknown>;
      calls.push({ name, args });
      return route.fulfill({ json: answerAction(name, args) });
    }
    return route.fulfill({ status: 404, json: { title: "not found", status: 404 } });
  });
  await page.route("**/stream/**", (route) => route.fulfill({ status: 404, body: "" }));
  await page.goto("/review");
  return calls;
}

for (const lang of ["en", "ar"] as const) {
  test(`a reviewer corrects, accepts and undoes by keyboard (${lang})`, async ({ page }) => {
    const calls = await open(page, lang);
    const words = screenAnswer(lang).strings;
    await expect(page.getByRole("heading", { level: 1 })).toHaveText(words["screen.queue.title"]!);
    await expect(page.locator("html")).toHaveAttribute("dir", lang === "ar" ? "rtl" : "ltr");
    const queue = page.getByRole("listbox", { name: words["screen.queue.title"] });
    await expect(queue).toHaveAttribute("aria-activedescendant", "pscreen-q-opt-0");

    // J and K move through the queue (the physical keys, whatever the layout types)
    await page.keyboard.press("KeyJ");
    await expect(queue).toHaveAttribute("aria-activedescendant", "pscreen-q-opt-1");
    await page.keyboard.press("KeyK");
    await expect(queue).toHaveAttribute("aria-activedescendant", "pscreen-q-opt-0");

    // 1 puts the first candidate in the line; what changed shows under it
    await page.keyboard.press("Digit1");
    const line = page.locator("textarea[data-screen-line]");
    await expect(line).toHaveValue("قال ابن تيمية رحمه الله");
    await expect(page.locator(".mkt-pscreen-changes")).toContainText("تيمية");

    // E edits the line, Esc leaves it, Enter accepts
    await page.keyboard.press("KeyE");
    await expect(line).toBeFocused();
    await page.keyboard.press("Escape");
    await expect(line).not.toBeFocused();
    await page.keyboard.press("Enter");
    await expect
      .poll(() => calls.find((c) => c.name === "flags.resolve")?.args)
      .toEqual({
        flag: "f1",
        text: "قال ابن تيمية رحمه الله",
        changed: [{ before: "تيميه", after: "تيمية", char_start: 8, char_len: 5 }],
      });
    // the item left the queue
    await expect(queue.getByRole("option")).toHaveCount(1);

    // U undoes it
    await page.keyboard.press("KeyU");
    await expect
      .poll(() => calls.find((c) => c.name === "flags.reopen")?.args)
      .toEqual({ flag: "f1" });

    // ? lists the keys, Esc closes the sheet
    await page.keyboard.press("Shift+Slash");
    await expect(page.getByRole("dialog")).toBeVisible();
    await page.keyboard.press("Escape");
    await expect(page.getByRole("dialog")).toHaveCount(0);
  });
}
