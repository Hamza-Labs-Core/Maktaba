// Epic 57: what the shell links to under parental controls. The home refuses a
// restricted account a personal access token (403 restricted), so its pages carry no
// link to that page; a guardian who is not an admin gets the way to the time rules.
import { describe, it, expect, vi, beforeEach } from "vitest";
import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router-dom";
import { ToastProvider } from "@ds/components/Toast/Toast";

const { get } = vi.hoisted(() => ({ get: vi.fn() }));
vi.mock("../lib/api", async () => {
  const actual = await vi.importActual<typeof import("../lib/api")>("../lib/api");
  return { ...actual, api: { ...actual.api, get } };
});

import { AppShell } from "./AppShell";
import { MoreMenu } from "./shell/MoreMenu";
import { accountEntries } from "../nav/entries";
import { ShellNavProvider } from "../nav/ShellNav";
import { I18nProvider } from "../lib/i18n";
import { ShortcutProvider } from "../lib/keyboard/shortcuts";
import { ParentalFixture, type MyParental } from "../lib/parental";
import { renderPage, memberUser, adminUser, TestAuth } from "../test/pageHarness";
import type { User } from "../lib/auth";
import { APITokens } from "../pages/Profile/APITokens";
import { errorText, restrictedText } from "../lib/errorText";
import { ApiError } from "../lib/api";
import en from "../i18n/en.json";
import ar from "../i18n/ar.json";

const child = { id: "u1", username: "sara", maxTier: 9 };
const hrefs = (p: Pick<MyParental, "restricted" | "children">, manage: boolean) =>
  accountEntries({
    manage,
    restricted: p.restricted,
    guardian: p.children.length > 0,
    broadcast: false,
    guide: true,
  }).map((i) => i.to);

function more(value: Partial<MyParental>, user: User = memberUser, locale: "en" | "ar" = "en") {
  localStorage.setItem("mkt:locale", locale);
  return renderPage(
    <ParentalFixture value={value}>
      <ShellNavProvider>
        <MoreMenu />
      </ShellNavProvider>
    </ParentalFixture>,
    { path: "/more", user }
  );
}

beforeEach(() => {
  get.mockReset();
  get.mockResolvedValue({ items: [] });
  localStorage.clear();
});

describe("the account's entries", () => {
  it("is everyone's list for an account with no part in parental controls", () => {
    const list = hrefs({ restricted: false, children: [] }, false);
    expect(list).toContain("/account/tokens");
    expect(list).not.toContain("/family");
  });

  it("a restricted account gets no link to API tokens, and none to the time rules", () => {
    const list = hrefs({ restricted: true, children: [] }, false);
    expect(list).not.toContain("/account/tokens");
    expect(list).not.toContain("/family");
    // everything else stays: the account page, history, help
    expect(list).toEqual(expect.arrayContaining(["/account", "/account/history", "/help"]));
  });

  it("a guardian who is not an admin gets Family, after their own pages", () => {
    const list = hrefs({ restricted: false, children: [child] }, false);
    expect(list.indexOf("/family")).toBe(list.indexOf("/account/preferences") + 1);
    expect(list.at(-1)).toBe("/help");
  });

  it("an admin has it in the Manage menu instead", () => {
    expect(hrefs({ restricted: false, children: [child] }, true)).not.toContain("/family");
  });
});

describe("the More page", () => {
  it("a restricted account sees no API tokens link and no admin link", () => {
    more({ restricted: true, maxTier: 9 });
    expect(screen.queryByRole("link", { name: en["nav.tokens"] })).toBeNull();
    expect(screen.queryByRole("link", { name: en["nav.family"] })).toBeNull();
    expect(document.querySelector('a[href^="/admin/"]')).toBeNull();
    expect(document.querySelector('a[href="/parental/review"]')).toBeNull();
    expect(screen.getByRole("link", { name: en["nav.history"] })).toBeInTheDocument();
  });

  it("a guardian sees Family; a viewer does not", () => {
    const { unmount } = more({ children: [child] });
    expect(screen.getByRole("link", { name: "Family" })).toHaveAttribute("href", "/family");
    unmount();
    more({});
    expect(screen.queryByRole("link", { name: "Family" })).toBeNull();
  });

  it("an admin's Family is behind Manage, whose link counts the requests", () => {
    more({ children: [child], pendingRequests: 3 }, adminUser);
    expect(screen.queryByRole("link", { name: "Family" })).toBeNull();
    const manage = screen.getByRole("link", { name: /^Manage/ });
    expect(manage).toHaveAttribute("href", "/manage");
    expect(within(manage).getByLabelText("Waiting for you: 3")).toHaveTextContent("3");
  });

  it("shows how many requests wait, beside Family", () => {
    more({ children: [child], pendingRequests: 4 });
    const link = screen.getByRole("link", { name: /Family/ });
    expect(within(link).getByLabelText("Requests waiting: 4")).toHaveTextContent("4");
  });

  it("counts them in Western digits in Arabic, to the eye and to a screen reader", () => {
    more({ children: [child], pendingRequests: 4 }, memberUser, "ar");
    const link = screen.getByRole("link", { name: new RegExp(ar["nav.family"]) });
    const count = within(link).getByLabelText("طلبات بالانتظار: 4");
    expect(count).toHaveTextContent("4");
    expect(count.textContent).not.toMatch(/[٠-٩]/);
  });

  it("past ninety-nine says so in Western digits in Arabic", () => {
    const { unmount } = more({ children: [child], pendingRequests: 120 }, memberUser, "ar");
    expect(screen.getByLabelText("طلبات بالانتظار: 120")).toHaveTextContent("99+");
    unmount();
    more({ children: [child], pendingRequests: 120 });
    expect(screen.getByLabelText("Requests waiting: 120")).toHaveTextContent("99+");
  });

  it("names them in Arabic", () => {
    more({ children: [child] }, memberUser, "ar");
    expect(screen.getByRole("link", { name: ar["nav.family"] })).toBeInTheDocument();
  });
});

describe("the account menu's Family count", () => {
  function shell(pendingRequests: number, locale: "en" | "ar") {
    localStorage.setItem("mkt:locale", locale);
    return render(
      <MemoryRouter>
        <I18nProvider>
          <ToastProvider>
            <TestAuth user={memberUser}>
              <ShortcutProvider>
                <ParentalFixture value={{ children: [child], pendingRequests }}>
                  <AppShell />
                </ParentalFixture>
              </ShortcutProvider>
            </TestAuth>
          </ToastProvider>
        </I18nProvider>
      </MemoryRouter>
    );
  }

  it("is Western digits in Arabic, to the eye and to a screen reader", async () => {
    shell(4, "ar");
    await userEvent.setup().click(screen.getByRole("button", { name: /^قائمة الحساب/ }));
    const count = await screen.findByTestId("family-count");
    expect(count).toHaveTextContent("4");
    expect(count).toHaveAttribute("aria-label", "طلبات بالانتظار: 4");
  });

  it("is Western digits in English", async () => {
    shell(4, "en");
    // the button carries a dot, and says it to a screen reader
    const button = screen.getByRole("button", { name: /^Account menu/ });
    expect(button).toHaveAccessibleName("Account menu: member (Waiting for you: 4)");
    await userEvent.setup().click(button);
    const count = await screen.findByTestId("family-count");
    expect(count).toHaveTextContent("4");
    expect(count).toHaveAttribute("aria-label", "Requests waiting: 4");
  });
});

describe("the API tokens page for a restricted account", () => {
  it("offers no way to make a token, and says why", async () => {
    renderPage(
      <ParentalFixture value={{ restricted: true, maxTier: 9 }}>
        <APITokens />
      </ParentalFixture>,
      { path: "/account/tokens", user: memberUser }
    );
    expect(await screen.findByTestId("tokens-restricted")).toHaveTextContent(
      "This isn't available for your account."
    );
    expect(screen.queryByRole("button", { name: en["tokens.create"] })).toBeNull();
  });

  it("is unchanged for anyone else", async () => {
    renderPage(<APITokens />, { path: "/account/tokens", user: memberUser });
    expect(await screen.findByRole("button", { name: en["tokens.create"] })).toBeInTheDocument();
    expect(screen.queryByTestId("tokens-restricted")).toBeNull();
  });
});

describe("the home's 403 restricted, in the app's words", () => {
  const t = (k: string) => (en as Record<string, string>)[k] ?? k;
  const refusal = new ApiError({
    type: "https://maktaba.tv/problems/restricted",
    title: "a restricted account cannot do this",
    status: 403,
    code: "restricted",
  });

  it("says it is not available for the account, never the home's own title", () => {
    expect(restrictedText(refusal, t)).toBe("This isn't available for your account.");
    expect(errorText(refusal, t)).toBe("This isn't available for your account.");
  });

  it("leaves every other refusal as it was", () => {
    const plain = new ApiError({ type: "about:blank", title: "forbidden", status: 403 });
    expect(restrictedText(plain, t)).toBeNull();
    expect(errorText(plain, t)).toBe(en["error.kind.noAccess"]);
  });
});
