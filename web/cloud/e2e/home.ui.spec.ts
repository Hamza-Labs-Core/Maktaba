// The front page at / in a real browser: a signed-out visitor sees Maktaba Cloud's home in the
// website's shell, in English and in Arabic (right to left, the display face loaded), with no
// page-wide horizontal scroll at phone width; a signed-in person goes to their homes. The API is
// the test's own (page.route).
import { expect, test, type Page } from "@playwright/test";

const USER = {
  id: "u1",
  email: "sami@example.com",
  email_verified: true,
  display_name: "Sami",
  plan: "free",
  role: "user",
};
const json = (status: number, body: unknown) => ({
  status,
  contentType: "application/json",
  body: JSON.stringify(body),
});

async function cloud(page: Page, signedIn: boolean) {
  await page.route("**/v1/**", (route) => {
    const path = new URL(route.request().url()).pathname;
    if (path === "/v1/auth/refresh")
      return route.fulfill(
        signedIn
          ? json(200, { access_token: "t", expires_in: 900, user: USER })
          : json(401, { error: "no_session", message: "" })
      );
    if (path === "/v1/auth/providers")
      return route.fulfill(json(200, { google: false, apple: false }));
    if (path === "/v1/homes") return route.fulfill(json(200, { homes: [] }));
    return route.fulfill(json(404, { error: "not_found", message: "" }));
  });
  await page.route("https://status.maktaba.tv/**", (route) =>
    route.fulfill({ status: 404, body: "" })
  );
}

test("a signed-out visitor lands on the home page, in English", async ({ page }) => {
  await cloud(page, false);
  await page.goto("/");
  await expect(
    page.getByRole("heading", { level: 1, name: "Your home's library, from anywhere" })
  ).toBeVisible();
  await expect(page).toHaveTitle("Maktaba Cloud: your home's library, from anywhere");
  await expect(page.locator("html")).toHaveAttribute("dir", "ltr");
  await expect(page.getByRole("link", { name: "Maktaba, on maktaba.tv" })).toHaveAttribute(
    "href",
    "https://maktaba.tv/"
  );
  await page.getByRole("main").getByRole("link", { name: "Sign in" }).click();
  await expect(page).toHaveURL(/\/sign-in$/);
  await expect(page.getByRole("heading", { name: "Sign in to Maktaba Cloud" })).toBeVisible();
});

test("the home page in Arabic is right to left, in the display face", async ({ page }) => {
  await page.addInitScript(() => localStorage.setItem("mkt:cloud:locale", "ar"));
  await cloud(page, false);
  await page.goto("/");
  const h1 = page.getByRole("heading", { level: 1, name: "مكتبة بيتكم، من أي مكان" });
  await expect(h1).toBeVisible();
  await expect(page.locator("html")).toHaveAttribute("dir", "rtl");
  await expect(page.locator("html")).toHaveAttribute("lang", "ar");
  expect(await h1.evaluate((el) => getComputedStyle(el).fontFamily)).toContain("Maktaba Display");
  // the hero's text starts on the right
  const box = (await h1.boundingBox())!;
  const width = page.viewportSize()!.width;
  expect(box.x + box.width).toBeGreaterThan(width / 2);
  // an icon that means a direction mirrors; the app icon does not
  await expect(page.locator(".mkc-fine .mkc-dir-icon")).toHaveCSS("transform", /matrix\(-1/);
  await expect(page.locator(".mkc-wordmark .mkc-mark-icon")).toHaveCSS("transform", "none");
});

test("at phone width the page does not scroll sideways", async ({ page }) => {
  await page.setViewportSize({ width: 360, height: 780 });
  for (const locale of ["en", "ar"]) {
    await page.addInitScript((l) => localStorage.setItem("mkt:cloud:locale", l), locale);
    await cloud(page, false);
    await page.goto("/");
    await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
    const overflow = await page.evaluate(
      () => document.documentElement.scrollWidth - document.documentElement.clientWidth
    );
    expect([locale, overflow]).toEqual([locale, 0]);
  }
});

test("a signed-in person goes from / to their homes", async ({ page }) => {
  await cloud(page, true);
  await page.goto("/");
  await expect(page).toHaveURL(/\/homes$/);
  await expect(page.getByRole("heading", { level: 1, name: "Your homes" })).toBeVisible();
});
