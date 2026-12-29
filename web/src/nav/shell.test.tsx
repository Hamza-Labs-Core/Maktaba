// The Watch and Manage areas in the shell (story 11.15): the switch, the side menu's groups
// and filter, the breadcrumb and the Overview, for a person's whole visit.
import { beforeEach, describe, expect, it, vi } from "vitest";
import { act, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import {
  MemoryRouter,
  Navigate,
  Route,
  Routes,
  useNavigate,
  type NavigateFunction,
} from "react-router-dom";
import { ToastProvider } from "@ds/components/Toast/Toast";

const { get } = vi.hoisted(() => ({ get: vi.fn() }));
vi.mock("../lib/api", async () => {
  const actual = await vi.importActual<typeof import("../lib/api")>("../lib/api");
  return { ...actual, api: { ...actual.api, get, post: vi.fn() } };
});

import { AppShell } from "../components/AppShell";
import { MoreMenu } from "../components/shell/MoreMenu";
import type { User } from "../lib/auth";
import { I18nProvider } from "../lib/i18n";
import { ShortcutProvider } from "../lib/keyboard/shortcuts";
import { ParentalFixture } from "../lib/parental";
import { STATUS_PATH, resetStatusStore } from "../lib/systemStatus";
import { resetUpdateStatusCache } from "../lib/updates";
import { ManageOverview } from "../pages/Admin/Overview";
import { TestAuth, adminUser, memberUser } from "../test/pageHarness";
import en from "../i18n/en.json";
import ar from "../i18n/ar.json";
import { resetVisit } from "./memory";

let go: NavigateFunction;
function Page() {
  go = useNavigate();
  return null;
}

interface Options {
  user?: User;
  requests?: number;
}
function open(path: string, { user = adminUser, requests = 0 }: Options = {}) {
  return render(
    <I18nProvider>
      <ToastProvider>
        <TestAuth user={user}>
          <ParentalFixture
            value={{
              children: [{ id: "c", username: "c", maxTier: 9 }],
              pendingRequests: requests,
            }}
          >
            <MemoryRouter initialEntries={[path]}>
              <ShortcutProvider>
                <Page />
                <Routes>
                  <Route element={<AppShell />}>
                    <Route path="/manage" element={<ManageOverview />} />
                    <Route path="/more" element={<MoreMenu />} />
                    <Route
                      path="/settings/appearance"
                      element={<Navigate to="/account/preferences" replace />}
                    />
                    <Route path="/settings/nope" element={<Navigate to="/settings" replace />} />
                    <Route path="*" element={<h1>a page</h1>} />
                  </Route>
                </Routes>
              </ShortcutProvider>
            </MemoryRouter>
          </ParentalFixture>
        </TestAuth>
      </ToastProvider>
    </I18nProvider>
  );
}

let answers: Record<string, unknown>;
beforeEach(() => {
  vi.spyOn(window, "scrollTo").mockImplementation(() => {});
  sessionStorage.clear();
  resetVisit();
  resetStatusStore();
  resetUpdateStatusCache();
  answers = {};
  get.mockReset();
  get.mockImplementation((p: string) => {
    const key = Object.keys(answers).find((k) => p.startsWith(k));
    return Promise.resolve(key ? answers[key] : { items: [] });
  });
});

const side = () => document.querySelector<HTMLElement>(".mkt-shell__nav")!;
const toggle = (name: string) =>
  within(side()).getByRole("button", { name: new RegExp(`^${name}`) });
const areaLink = (name: string) =>
  within(screen.getByRole("group", { name: en["nav.area"] })).getByRole("link", { name });
const current = () => [...document.querySelectorAll('[aria-current="page"]')];
const visit = (path: string) => act(async () => void go(path));

describe("the areas", () => {
  it("a deep link shows its own area's menu, with one entry current", () => {
    const { unmount } = open("/admin/errors/abc");
    expect(areaLink("Manage")).toHaveAttribute("aria-current", "true");
    expect(current().map((a) => a.textContent)).toEqual([en["nav.admin.errors"]]);
    expect(toggle(en["nav.group.logs"])).toHaveAttribute("aria-expanded", "true");
    unmount();
    open("/library/l1");
    expect(areaLink("Watch")).toHaveAttribute("aria-current", "true");
    // the side menu's and the phone's tab bar's
    expect(current().map((a) => a.textContent)).toEqual(["Libraries", "Libraries"]);
  });

  it("the switch goes back to where the person was in each area", async () => {
    open("/search?q=x");
    expect(areaLink("Manage")).toHaveAttribute("href", "/manage");
    await visit("/admin/logs?level=error");
    expect(areaLink("Watch")).toHaveAttribute("href", "/search?q=x");
    // the area on screen: its first page
    expect(areaLink("Manage")).toHaveAttribute("href", "/manage");
    await userEvent.setup().click(areaLink("Watch"));
    expect(areaLink("Watch")).toHaveAttribute("aria-current", "true");
    expect(areaLink("Manage")).toHaveAttribute("href", "/admin/logs?level=error");
  });

  it("the account's pages and help stay in the area the person was in", async () => {
    open("/admin/logs");
    await visit("/account/history");
    expect(areaLink("Manage")).toHaveAttribute("aria-current", "true");
    expect(toggle(en["nav.group.logs"])).toBeInTheDocument();
    expect(within(side()).queryByRole("link", { current: "page" })).toBeNull();
    await visit("/library");
    await visit("/help");
    expect(areaLink("Watch")).toHaveAttribute("aria-current", "true");
  });

  it("a redirect is no place to go back to", async () => {
    open("/library/l1");
    // an old link, out of the watching pages: the account opens, still in Watch
    await visit("/settings/appearance");
    expect(areaLink("Watch")).toHaveAttribute("aria-current", "true");
    expect(areaLink("Manage")).toHaveAttribute("href", "/manage");
    // the page of the area they were in is still the one before the redirect
    await visit("/admin/logs");
    await visit("/settings/appearance");
    expect(areaLink("Manage")).toHaveAttribute("aria-current", "true");
    await visit("/library");
    expect(areaLink("Manage")).toHaveAttribute("href", "/admin/logs");
    // one that ends on a Manage page: that page, not the redirect
    await visit("/settings/nope");
    await visit("/library");
    expect(areaLink("Manage")).toHaveAttribute("href", "/settings");
  });

  it("a redirect a visit starts with leaves the person in Watch", () => {
    open("/settings/appearance");
    expect(areaLink("Watch")).toHaveAttribute("aria-current", "true");
    expect(areaLink("Manage")).toHaveAttribute("href", "/manage");
    expect(sessionStorage.getItem("mkt:nav:area") ?? "null").toBe("null");
  });

  it("/manage/ is the Overview too", () => {
    open("/manage/");
    expect(areaLink("Manage")).toHaveAttribute("aria-current", "true");
    expect(current().map((a) => a.textContent)).toEqual([en["nav.overview"]]);
  });

  it("another account signing in starts afresh", () => {
    const { unmount } = open("/admin/logs");
    unmount();
    open("/account", { user: { ...adminUser, id: "someone-else" } });
    expect(areaLink("Watch")).toHaveAttribute("aria-current", "true");
    expect(areaLink("Manage")).toHaveAttribute("href", "/manage");
  });

  it("works with the storage blocked", async () => {
    const blocked = () => {
      throw new DOMException("blocked", "SecurityError");
    };
    const spies = [
      vi.spyOn(Storage.prototype, "getItem").mockImplementation(blocked),
      vi.spyOn(Storage.prototype, "setItem").mockImplementation(blocked),
    ];
    try {
      open("/admin/logs");
      await userEvent.setup().click(toggle(en["nav.group.people"]));
      expect(toggle(en["nav.group.people"])).toHaveAttribute("aria-expanded", "true");
      await visit("/library");
      expect(areaLink("Manage")).toHaveAttribute("href", "/admin/logs");
    } finally {
      spies.forEach((s) => s.mockRestore());
    }
  });

  it("someone with nothing to manage has no switch, and Manage pages keep the watching menu", () => {
    open("/account", { user: memberUser });
    expect(screen.queryByRole("group", { name: en["nav.area"] })).toBeNull();
    expect(within(side()).getByRole("link", { name: "Home" })).toBeInTheDocument();
  });
});

describe("the groups", () => {
  it("open and close, and are remembered in this browser", async () => {
    const user = userEvent.setup();
    const { unmount } = open("/manage");
    expect(within(side()).queryAllByRole("button", { expanded: true })).toHaveLength(0);
    await user.click(toggle(en["nav.group.people"]));
    expect(within(side()).getByRole("link", { name: "Users" })).toBeInTheDocument();
    unmount();
    open("/manage");
    expect(toggle(en["nav.group.people"])).toHaveAttribute("aria-expanded", "true");
    await user.click(toggle(en["nav.group.people"]));
    expect(within(side()).queryByRole("link", { name: "Users" })).toBeNull();
    expect(JSON.parse(localStorage.getItem("mkt:nav:groups")!)).toEqual({ people: false });
  });

  it("the page's own group opens by itself, whatever was remembered, and can be closed", async () => {
    localStorage.setItem("mkt:nav:groups", JSON.stringify({ system: false }));
    open("/admin/machines");
    expect(toggle(en["nav.group.system"])).toHaveAttribute("aria-expanded", "true");
    await userEvent.setup().click(toggle(en["nav.group.system"]));
    expect(toggle(en["nav.group.system"])).toHaveAttribute("aria-expanded", "false");
    await visit("/admin/audit");
    expect(toggle(en["nav.group.logs"])).toHaveAttribute("aria-expanded", "true");
    // opening by itself is not the person's choice: nothing is stored for it
    expect(JSON.parse(localStorage.getItem("mkt:nav:groups")!)).toEqual({ system: false });
  });

  it("a closed group opens again for another of its pages", async () => {
    open("/admin/logs");
    await userEvent.setup().click(toggle(en["nav.group.logs"]));
    expect(toggle(en["nav.group.logs"])).toHaveAttribute("aria-expanded", "false");
    // a filter of the same page is not another page
    await visit("/admin/logs?level=error");
    expect(toggle(en["nav.group.logs"])).toHaveAttribute("aria-expanded", "false");
    await visit("/admin/logs/settings");
    expect(within(side()).getByRole("link", { current: "page" })).toHaveTextContent(
      en["nav.admin.logs"]
    );
  });

  it("a stored value that is not ours is ignored", () => {
    localStorage.setItem("mkt:nav:groups", '["people"]');
    open("/manage");
    expect(within(side()).queryAllByRole("button", { expanded: true })).toHaveLength(0);
  });

  it("a closed group shows the sum of its counts; an open one shows them on its entries", async () => {
    answers["/api/admin/errors"] = { groups: [{}, {}, {}] };
    open("/manage", { requests: 2 });
    const logs = toggle(en["nav.group.logs"]);
    expect(await within(logs).findByLabelText("Waiting for you: 3")).toHaveTextContent("3");
    expect(within(toggle(en["nav.group.people"])).getByRole("img")).toHaveTextContent("2");
    await userEvent.setup().click(logs);
    expect(within(logs).queryByRole("img")).toBeNull();
    expect(within(side()).getByTestId("errors-count")).toHaveAccessibleName("3 new errors");
  });
});

describe("the filter", () => {
  it("opens what matches, says when nothing does, and Escape clears it", async () => {
    const user = userEvent.setup();
    open("/manage");
    const box = within(side()).getByRole("searchbox", { name: en["nav.filter"] });
    await user.type(box, "log");
    // the group's own label, and nothing else in the menu
    expect(
      within(side())
        .getAllByRole("button")
        .map((b) => b.textContent)
    ).toEqual([en["nav.group.logs"]]);
    expect(within(side()).getByRole("link", { name: "Audit log" })).toBeInTheDocument();
    expect(within(side()).getByRole("status")).toBeEmptyDOMElement();
    await user.clear(box);
    await user.type(box, "qqq");
    expect(within(side()).queryAllByRole("link")).toHaveLength(0);
    expect(within(side()).getByRole("status")).toHaveTextContent(
      "Nothing in Manage matches “qqq”."
    );
    await user.keyboard("{Escape}");
    expect(box).toHaveValue("");
    expect(within(side()).getAllByRole("button")).toHaveLength(7);
    // filtering opened the groups for itself only
    expect(within(side()).queryAllByRole("button", { expanded: true })).toHaveLength(0);
  });

  it("in Arabic it matches the Arabic labels", async () => {
    localStorage.setItem("mkt:locale", "ar");
    open("/manage");
    expect(document.documentElement).toHaveAttribute("dir", "rtl");
    const box = within(side()).getByRole("searchbox", { name: ar["nav.filter"] });
    await userEvent.setup().type(box, "التحديثات");
    expect(within(side()).getByRole("link", { name: ar["nav.admin.updates"] })).toHaveAttribute(
      "href",
      "/admin/updates"
    );
  });
});

describe("the breadcrumb", () => {
  it("names the group over a Manage page, with the way back to the Overview", async () => {
    open("/admin/live-tv/changes");
    const crumbs = screen.getByRole("navigation", { name: en["nav.breadcrumb"] });
    expect(
      within(crumbs)
        .getAllByRole("listitem")
        .map((i) => i.textContent)
    ).toEqual(["Manage", "Live TV"]);
    expect(within(crumbs).getByRole("link")).toHaveAttribute("href", "/manage");
    // none on the Overview, a watching page or an account page
    for (const path of ["/manage", "/library", "/account"]) {
      await visit(path);
      expect(screen.queryByRole("navigation", { name: en["nav.breadcrumb"] })).toBeNull();
    }
  });
});

describe("the Overview", () => {
  const main = () => within(screen.getByRole("main"));

  it("lists every page of the menu by group, and says when all is well", async () => {
    open("/manage");
    expect(main().getByRole("heading", { level: 1, name: "Overview" })).toBeInTheDocument();
    expect(main().getByText(en["overview.clear"])).toBeInTheDocument();
    const listed = [...document.querySelectorAll(".mkt-overview__groups a")].map((a) =>
      a.getAttribute("href")
    );
    for (const b of within(side()).getAllByRole("button")) await userEvent.setup().click(b);
    const menu = within(side())
      .getAllByRole("link")
      .map((a) => a.getAttribute("href"))
      .slice(1); // Overview itself
    expect(listed).toEqual(menu);
  });

  it("puts what needs attention first, the worst on top", async () => {
    answers["/api/admin/errors"] = { groups: [{}, {}] };
    answers[STATUS_PATH] = { status: "down", items: [] };
    answers["/api/system/updates"] = { available: true, latest_version: "2", current_version: "1" };
    open("/manage", { requests: 4 });
    const region = await screen.findByRole("region", { name: en["overview.attention"] });
    await within(region).findByText("2 new errors");
    expect(
      within(region)
        .getAllByRole("link")
        .map((a) => [a.textContent, a.getAttribute("href")])
    ).toEqual([
      [en["health.navDown"], "/admin/health"],
      ["2 new errors", "/admin/errors"],
      ["Requests waiting: 4", "/family/requests"],
      [en["update.badge"], "/admin/updates"],
    ]);
  });

  it("is an admin's or a reviewer's: anyone else is told so", () => {
    open("/manage", { user: memberUser });
    expect(main().getByText(en["common.forbidden.title"])).toBeInTheDocument();
    expect(main().queryByRole("heading", { level: 1, name: "Overview" })).toBeNull();
  });
});
