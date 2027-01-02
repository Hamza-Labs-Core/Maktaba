// The front page at / (the branded shell): a signed-out visitor sees what Maktaba Cloud is, with
// Create an account and Sign in; a signed-in person goes to their homes. Both languages, and
// Arabic turns the document right to left.
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { setAccessToken } from "../shared/api";
import { renderAt, session, signedOut, stubFetch, user } from "../test/harness";
import en from "../i18n/en.json";
import ar from "../i18n/ar.json";

beforeEach(() => {
  setAccessToken(null);
  localStorage.clear();
});
afterEach(() => {
  vi.unstubAllGlobals();
  localStorage.clear();
});

/** The shell's header (a page's own <header> is a banner to jsdom too). */
const topbar = () => screen.getAllByRole("banner")[0];

const signedOutCloud = () =>
  stubFetch({
    "POST /v1/auth/refresh": signedOut,
    "GET /v1/auth/providers": [200, { google: false, apple: false }],
  });

describe("the front page", () => {
  it("shows a signed-out visitor what Maktaba Cloud is, with both actions", async () => {
    signedOutCloud();
    renderAt("/");
    expect(
      await screen.findByRole("heading", { level: 1, name: en["landing.headline"] })
    ).toBeInTheDocument();
    const main = screen.getByRole("main");
    expect(within(main).getAllByRole("link", { name: "Create an account" })[0]).toHaveAttribute(
      "href",
      "/register"
    );
    expect(within(main).getByRole("link", { name: "Sign in" })).toHaveAttribute("href", "/sign-in");
    // the way to Maktaba itself, on maktaba.tv
    expect(within(main).getByRole("link", { name: /Download it on maktaba\.tv/ })).toHaveAttribute(
      "href",
      "https://maktaba.tv/download/"
    );
    for (const f of ["anywhere", "relay", "tv", "plans"]) {
      expect(
        screen.getByRole("heading", { name: en[`landing.${f}.title` as keyof typeof en] })
      ).toBeInTheDocument();
    }
    // the title is set in an effect after the first paint; wait for it rather than read it
    // in the same tick as the heading (it read empty on a slow runner)
    await waitFor(() => expect(document.title).toBe(en["landing.title"]));
    expect(document.documentElement.dir).toBe("ltr");
  });

  it("has the shell: the wordmark to maktaba.tv, Sign in and Create account, the footer", async () => {
    signedOutCloud();
    renderAt("/");
    const header = (await screen.findAllByRole("banner"))[0];
    expect(within(header).getByRole("link", { name: en["brand.siteLink"] })).toHaveAttribute(
      "href",
      "https://maktaba.tv/"
    );
    expect(within(header).getByRole("link", { name: en["brand.cloudHome"] })).toHaveAttribute(
      "href",
      "/"
    );
    expect(await within(header).findByRole("link", { name: "Sign in" })).toHaveAttribute(
      "href",
      "/sign-in"
    );
    expect(within(header).getByRole("link", { name: "Create account" })).toHaveAttribute(
      "href",
      "/register"
    );
    const footer = screen.getByRole("contentinfo");
    for (const [name, href] of [
      ["Privacy", "https://maktaba.tv/legal/privacy/"],
      ["Terms", "https://maktaba.tv/legal/terms/"],
      ["Help topics", "https://maktaba.tv/help/"],
      ["Download Maktaba", "https://maktaba.tv/download/"],
      ["Email support", "mailto:support@maktaba.tv"],
    ]) {
      expect(within(footer).getByRole("link", { name })).toHaveAttribute("href", href);
    }
    // the skip link goes to the page
    expect(screen.getByRole("link", { name: "Skip to the content" })).toHaveAttribute(
      "href",
      "#main"
    );
  });

  it.each([
    ["en", en, ["Manage → System → Cloud status", "Account → Linked accounts"]],
    ["ar", ar, ["الإدارة ← النظام ← حالة السحابة", "الحساب ← الحسابات المرتبطة"]],
  ] as const)(
    "the last step connects the home, then links the account (%s)",
    async (l, m, says) => {
      localStorage.setItem("mkt:cloud:locale", l);
      signedOutCloud();
      renderAt("/");
      const body = await screen.findByText(m["landing.step3.body"]);
      for (const s of says) expect(body).toHaveTextContent(s);
    }
  );

  it("is in Arabic, right to left, with maktaba.tv's Arabic pages", async () => {
    localStorage.setItem("mkt:cloud:locale", "ar");
    signedOutCloud();
    renderAt("/");
    expect(
      await screen.findByRole("heading", { level: 1, name: ar["landing.headline"] })
    ).toBeInTheDocument();
    expect(document.documentElement.dir).toBe("rtl");
    expect(document.documentElement.lang).toBe("ar");
    expect(screen.getByRole("link", { name: ar["brand.siteLink"] })).toHaveAttribute(
      "href",
      "https://maktaba.tv/ar/"
    );
    expect(
      within(screen.getByRole("contentinfo")).getByRole("link", { name: /الخصوصية/ })
    ).toHaveAttribute("href", "https://maktaba.tv/ar/legal/privacy/");
    // the title is set in an effect after the first paint; wait for it rather than read it
    // in the same tick as the heading (it read empty on a slow runner)
    await waitFor(() => expect(document.title).toBe(ar["landing.title"]));
  });

  it("switches language from the header and back", async () => {
    signedOutCloud();
    renderAt("/");
    await screen.findByRole("heading", { level: 1, name: en["landing.headline"] });
    const u = userEvent.setup();
    await u.click(within(topbar()).getByRole("button", { name: en["shell.switchLanguage"] }));
    expect(
      await screen.findByRole("heading", { level: 1, name: ar["landing.headline"] })
    ).toBeInTheDocument();
    expect(document.documentElement.dir).toBe("rtl");
    await u.click(within(topbar()).getByRole("button", { name: ar["shell.switchLanguage"] }));
    await waitFor(() => expect(document.documentElement.dir).toBe("ltr"));
  });

  it("sends a signed-in person to their homes", async () => {
    stubFetch({
      "POST /v1/auth/refresh": session(user()),
      "GET /v1/homes": [200, { homes: [] }],
    });
    renderAt("/");
    expect(
      await screen.findByRole("heading", { level: 1, name: "Your homes" })
    ).toBeInTheDocument();
    expect(screen.queryByRole("heading", { name: en["landing.headline"] })).toBeNull();
    // signed in: the nav, Sign out, and no Sign in or Create account
    const header = topbar();
    expect(within(header).getByRole("link", { name: "Homes" })).toBeInTheDocument();
    expect(within(header).getByRole("button", { name: "Sign out" })).toBeInTheDocument();
    expect(within(header).queryByRole("link", { name: "Sign in" })).toBeNull();
  });

  it("the sign-in page's header offers Create account but not Sign in again", async () => {
    signedOutCloud();
    renderAt("/sign-in");
    expect(
      await screen.findByRole("heading", { name: "Sign in to Maktaba Cloud" })
    ).toBeInTheDocument();
    const header = topbar();
    expect(within(header).getByRole("link", { name: "Create account" })).toBeInTheDocument();
    expect(within(header).queryByRole("link", { name: "Sign in" })).toBeNull();
  });
});
