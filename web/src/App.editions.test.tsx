// Epic 42.5: the editions (VITE_MAKTABA_EDITION, lib/edition.ts), each with the real
// App route tree and shell. The edition is read when the modules load, so each test
// stubs the variable, resets the module registry and imports App afresh.
import { describe, it, expect, vi, beforeAll, beforeEach, afterEach } from "vitest";
import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { Edition } from "./lib/edition";
import en from "./i18n/en.json";

const { get, post } = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn() }));
vi.mock("./lib/api", async () => {
  const actual = await vi.importActual<typeof import("./lib/api")>("./lib/api");
  return { ...actual, api: { ...actual.api, get, post } };
});

const admin = { id: "u1", username: "root", is_admin: true };
const viewer = { id: "u2", username: "amal", is_admin: false };

// The server pages an admin's Manage menu leads to (and its Overview lists)
const SERVER_NAV = [
  en["nav.queue"],
  en["nav.transcription"],
  en["nav.settings"],
  en["nav.admin.users"],
  en["nav.admin.health"],
  en["nav.billing"],
  en["nav.cloudStatus"],
];
// what a viewer of the full edition has in the account menu, and no player has
const SERVER_ACCOUNT = [en["nav.billing"], en["nav.cloudStatus"]];

async function open(
  edition: Edition | undefined,
  path: string,
  user: typeof admin,
  cloudScope?: "play" | "manage"
) {
  vi.resetModules();
  if (edition) vi.stubEnv("VITE_MAKTABA_EDITION", edition);
  get.mockImplementation((p: string) => {
    if (p === "/api/auth/me") return Promise.resolve({ user, cloud_scope: cloudScope });
    if (p === "/api/cluster/self") return Promise.reject(new Error("no cluster"));
    if (p.startsWith("/api/notifications")) return Promise.resolve({ items: [], unread: 0 });
    return Promise.resolve({ items: [], libraries: [], users: [], next_cursor: null });
  });
  const { App } = await import("./App");
  window.history.pushState({}, "", path);
  return render(<App />);
}

async function sidebar() {
  await screen.findByRole("button", { name: /^Account menu/ });
  return screen.getAllByRole("navigation", { name: en["nav.primary"] })[0]!;
}

const manageSwitch = () => screen.queryByRole("link", { name: en["nav.admin"] });

async function accountMenu() {
  await userEvent.setup().click(await screen.findByRole("button", { name: /^Account menu/ }));
  return screen.getByRole("menu");
}

// The first import of App transforms its whole module graph, and each lazy server page
// transforms on its first visit: seconds of one-time work that, under load, ran out the
// first test's 5 s and a page's 1 s findBy (#697). Done once here, in a hook with its own
// budget; each test's fresh import after resetModules then only evaluates cached code.
beforeAll(async () => {
  // one at a time: modules evaluated at once could each see another half-made
  await import("./App");
  await import("./pages/Settings");
  await import("./pages/Admin/Users");
}, 60_000);

beforeEach(() => {
  vi.spyOn(window, "scrollTo").mockImplementation(() => {});
  get.mockReset();
  post.mockReset();
  post.mockResolvedValue({});
});

afterEach(() => {
  vi.unstubAllEnvs();
  vi.restoreAllMocks();
  window.history.replaceState({}, "", "/");
});

describe("full edition (the default the server ships)", () => {
  it("is the default: Home at /, the server pages in one Manage area for admins", async () => {
    await open(undefined, "/", admin);
    const side = await sidebar();
    expect(within(side).getAllByRole("link", { name: en["nav.home"] })[0]).toHaveAttribute(
      "href",
      "/"
    );
    expect(manageSwitch()).toHaveTextContent("Manage");
    await userEvent.setup().click(manageSwitch()!);
    expect(
      await screen.findByRole("heading", { level: 1, name: en["nav.overview"] })
    ).toBeVisible();
    const page = within(screen.getByRole("main"));
    for (const name of SERVER_NAV) {
      expect(page.getByRole("link", { name })).toBeInTheDocument();
    }
  });

  it("loads a server page on demand", async () => {
    await open("full", "/admin/users", admin);
    expect(
      await screen.findByRole("heading", { level: 1, name: en["admin.users.title"] })
    ).toBeVisible();
  });

  // Epic 50 story 50.26: who may watch the home's broadcast channels. Broadcasting is off by
  // default (2026-11-24): without the licence's broadcast flag the page is not there.
  it("has no Broadcast access page while broadcasting is off", async () => {
    await open("full", "/admin/broadcast-access", admin);
    expect(await screen.findByTestId("not-found")).toBeVisible();
    expect(
      screen.queryByRole("heading", { level: 1, name: en["broadcastAccess.title"] })
    ).not.toBeInTheDocument();
  });

  it("hides the Manage area from a viewer", async () => {
    await open("full", "/", viewer);
    await sidebar();
    expect(manageSwitch()).toBeNull();
    expect(screen.queryByRole("link", { name: en["nav.queue"] })).not.toBeInTheDocument();
    // what a viewer may read of the server stays in reach
    const menu = await accountMenu();
    for (const name of SERVER_ACCOUNT) {
      expect(within(menu).getByRole("menuitem", { name })).toBeVisible();
    }
  });
});

describe("player edition", () => {
  it("shows an admin only the viewer items", async () => {
    await open("player", "/", admin);
    const side = await sidebar();
    for (const key of ["nav.home", "nav.libraries", "nav.guide", "nav.search"]) {
      expect(within(side).getByRole("link", { name: en[key as "nav.home"] })).toBeVisible();
    }
    expect(manageSwitch()).toBeNull();
    const menu = await accountMenu();
    expect(within(menu).getByRole("menuitem", { name: en["nav.help"] })).toBeVisible();
    for (const name of SERVER_NAV) {
      expect(screen.queryByRole("link", { name })).not.toBeInTheDocument();
      expect(within(menu).queryByRole("menuitem", { name })).not.toBeInTheDocument();
    }
  });

  it.each([
    "/manage",
    "/queue",
    "/transcription",
    "/review/studio",
    "/review/similar",
    "/review/rules",
    "/settings/privacy",
    "/admin/users",
    "/billing",
    "/admin/broadcast-access",
  ])("has no route %s, even for an admin", async (path) => {
    await open("player", path, admin);
    expect(
      await screen.findByRole("heading", { level: 1, name: en["notFound.title"] })
    ).toBeVisible();
  });

  it("keeps the viewer routes", async () => {
    await open("player", "/help", viewer);
    expect(await screen.findByRole("heading", { level: 1, name: en["help.title"] })).toBeVisible();
  });

  // The player has no Settings: a viewer's own choices are Preferences, an account page
  it("has Preferences in the account menu, with the viewer's appearance, privacy and account", async () => {
    await open("player", "/", viewer);
    expect(
      within(await accountMenu()).getByRole("menuitem", { name: en["nav.preferences"] })
    ).toHaveAttribute("href", "/account/preferences");
  });

  it.each([
    ["/account/preferences", en["settings.theme"]],
    ["/account/preferences/privacy", en["settings.privacy.title"]],
    ["/account/preferences/account", en["settings.signOutEverywhere"]],
  ])("opens %s", async (path, text) => {
    await open("player", path, admin);
    expect(
      await screen.findByRole("heading", { level: 1, name: en["nav.preferences"] })
    ).toBeVisible();
    expect((await screen.findAllByText(text))[0]).toBeVisible();
    // an admin's server parts stay out of the player: the home's name, the server's usage data
    expect(screen.queryByText(en["settings.homeName.title"])).not.toBeInTheDocument();
    expect(screen.queryByText(en["telemetry.server.title"])).not.toBeInTheDocument();
  });
});

describe("remote edition", () => {
  it("opens on the home's status, with the server pages and watching in the nav", async () => {
    await open("remote", "/", admin);
    expect(
      await screen.findByRole("heading", { level: 1, name: en["remote.title"] })
    ).toBeVisible();
    const side = await sidebar();
    expect(within(side).getByRole("link", { name: en["nav.status"] })).toHaveAttribute(
      "aria-current",
      "page"
    );
    expect(within(side).getByRole("link", { name: en["nav.libraries"] })).toBeVisible();
    expect(manageSwitch()).toHaveAttribute("href", "/manage");
    expect(screen.getByRole("link", { name: en["remote.attention"] })).toHaveAttribute(
      "href",
      "/queue/failures"
    );
    expect(get).toHaveBeenCalledWith("/api/admin/system/status");
  });

  // through Maktaba Cloud on a watch-only link the home makes even an admin a viewer (42.7)
  it("tells a watch-only cloud sign-in why it cannot manage here", async () => {
    await open("remote", "/", viewer, "play");
    expect(await screen.findByText(en["remote.cloudPlay"])).toBeVisible();
    expect(screen.queryByText(en["remote.notAdmin.desc"])).not.toBeInTheDocument();
  });

  it("tells a viewer it is for the home's admins, with the way to watch", async () => {
    await open("remote", "/", viewer);
    expect(await screen.findByText(en["remote.notAdmin.title"])).toBeVisible();
    expect(screen.getByRole("link", { name: en["remote.notAdmin.watch"] })).toHaveAttribute(
      "href",
      "/library"
    );
    expect(get).not.toHaveBeenCalledWith("/api/admin/system/status");
  });

  it("has the server routes", async () => {
    await open("remote", "/admin/users", admin);
    expect(
      await screen.findByRole("heading", { level: 1, name: en["admin.users.title"] })
    ).toBeVisible();
  });
});

describe("Preferences in the full edition", () => {
  // In full, Settings is under Manage: a viewer reaches their own choices here instead
  it("is in a viewer's account menu", async () => {
    await open("full", "/", viewer);
    expect(
      within(await accountMenu()).getByRole("menuitem", { name: en["nav.preferences"] })
    ).toBeVisible();
  });

  it("shows an admin the home's name in Settings, not in Preferences", async () => {
    await open("full", "/settings", admin);
    expect(await screen.findByText(en["settings.homeName.title"])).toBeVisible();
  });
});
