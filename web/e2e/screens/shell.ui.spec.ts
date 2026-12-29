// The navigation at every width (Epic 11 story 11.15), in English and Arabic: nothing is cut
// off or pushes the page sideways, the menu is on the reading side, and a touch screen's
// targets are 44 px. What the menu holds is src/nav/*.test.*; this is what needs a layout.
import { expect, test, type Page } from "@playwright/test";
import { mockHome } from "../tv/mockHome";

const ADMIN: Record<string, unknown> = {
  "/api/auth/me": { user: { id: "u1", username: "admin", is_admin: true } },
  "/api/admin/errors": {
    groups: Array.from({ length: 120 }, (_, i) => ({ fingerprint: `f${i}`, status: "new" })),
  },
  "/api/notifications": { items: [], unread: 120 },
};

async function open(page: Page, path: string, lang: string) {
  await mockHome(page);
  await page.route("**/api/**", (route) => {
    const { pathname } = new URL(route.request().url());
    return pathname in ADMIN ? route.fulfill({ json: ADMIN[pathname] }) : route.fallback();
  });
  await page.addInitScript((locale) => {
    localStorage.setItem("mkt:locale", locale);
    localStorage.setItem("mkt:theme", "dark");
    localStorage.setItem("mkt:usage:consent", '{"granted":false}');
    localStorage.setItem("mkt:crash-reports", "off");
  }, lang);
  await page.goto(path);
  await page.evaluate(() => document.fonts.ready);
}

const sideways = (page: Page) =>
  page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth);

/** The words cut off by their own box, of everything `selector` finds. */
const cut = (page: Page, selector: string) =>
  page
    .locator(selector)
    .evaluateAll((els) =>
      els.filter((e) => e.scrollWidth > e.clientWidth + 1).map((e) => e.textContent)
    );

for (const lang of ["en", "ar"]) {
  for (const width of [1440, 960, 700]) {
    test(`the Manage menu at ${width} px (${lang})`, async ({ page }) => {
      await page.setViewportSize({ width, height: 900 });
      await open(page, "/manage", lang);
      const side = page.locator(".mkt-shell__nav");
      await expect(side).toBeVisible();
      // from the last up: opening one moves those under it
      for (const group of (await side.locator(`button[aria-expanded="false"]`).all()).reverse())
        await group.click();
      await expect(side.locator('button[aria-expanded="false"]')).toHaveCount(0);
      expect(await sideways(page)).toBeLessThanOrEqual(0);
      expect(await cut(page, ".mkt-shell__nav a, .mkt-shell__nav button")).toEqual([]);
      const box = (await side.boundingBox())!;
      if (lang === "ar") expect(Math.round(box.x + box.width)).toBe(width);
      else expect(box.x).toBe(0);
    });
  }

  test.describe(`a phone (${lang})`, () => {
    test.use({ viewport: { width: 375, height: 812 }, hasTouch: true, isMobile: true });
    for (const path of ["/more", "/manage"]) {
      test(`${path} (${lang})`, async ({ page }) => {
        await open(page, path, lang);
        await expect(page.locator(".mkt-shell__nav")).toBeHidden();
        const tabs = page.locator(".mkt-shell__tabbar");
        await expect(tabs.getByRole("link")).toHaveCount(5);
        expect(await sideways(page)).toBeLessThanOrEqual(0);
        // the titles' help link is 24 px on every page, touch or not
        const low = await page
          .locator("main a, main button, .mkt-shell__tabbar a, header button, header a")
          .evaluateAll((els) =>
            els
              .filter((e) => e.getClientRects().length > 0 && !e.closest("p, h1, .mkt-helpicon"))
              .filter((e) => e.getBoundingClientRect().height < 43.5)
              .map((e) => `${e.textContent} ${e.getBoundingClientRect().height}`)
          );
        expect(low).toEqual([]);
      });
    }
  });
}
