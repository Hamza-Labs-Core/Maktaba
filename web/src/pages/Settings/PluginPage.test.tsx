// Story 62.06: a plugin's page against a mocked API. Removing never deletes: there is no
// purge button, and the remove dialog says what stays and links to the Data page. A rollback
// that must clear the plugin's stored data counts it first (a preview, polled), shows the exact
// count, and sends that deletion's id and one-time token with the rollback.
import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";

const { get, post, put, del } = vi.hoisted(() => ({
  get: vi.fn(),
  post: vi.fn(),
  put: vi.fn(),
  del: vi.fn(),
}));
vi.mock("../../lib/api", async () => {
  const actual = await vi.importActual<typeof import("../../lib/api")>("../../lib/api");
  return { ...actual, api: { ...actual.api, get, post, put, delete: del } };
});

import en from "../../i18n/en.json";
import ar from "../../i18n/ar.json";
import { ApiError } from "../../lib/api";
import type { Deletion } from "../../lib/pluginDataApi";
import type { PluginDetail } from "../../lib/pluginsApi";
import { renderPage } from "../../test/pageHarness";
import { PluginsSection } from "./PluginsSection";

const EN = en as Record<string, string>;
const AR = ar as Record<string, string>;
const ID = "dev.example.tagger";

const tagger: PluginDetail = {
  id: ID,
  component: `plugin.${ID}`,
  version: "1.0.0",
  previous_version: "0.9.0",
  digest: "d",
  names: { name: { en: "Tagger", ar: "الواسم" }, summary: { en: "Adds tags.", ar: "" } },
  review_level: "none",
  rating: 4,
  installed_at: "2026-11-06T10:00:00Z",
  want: "enabled",
  generation: 3,
  phase: "running",
  grants: { capabilities: [], libraries: [], all_libraries: false, generation: 1 },
  required: ["media.read"],
  optional: [],
  health: { tripped: false, jobs_done: 12, jobs_failed: 1, recent: [] },
  publisher: { id: "", verified: false },
  source: "file",
  manifest: { maktaba: ">=0.3.0" },
  stages: [],
  writes: 40,
  writes_revertible: 33,
  writes_changed: 7,
  data_rows: 12,
  data_bytes: 0,
  data_mb: 50,
  response: "background",
  starts: ["work"],
  gives: ["metadata", "files"],
} as PluginDetail;

function deletion(over: Partial<Deletion>): Deletion {
  return {
    id: "del-1",
    plugin: ID,
    state: "counting",
    items: [{ category: "stored_data" }],
    counted: null,
    deleted: null,
    cursor: null,
    requested_by: "admin",
    requested_at: "2026-12-07T10:00:00Z",
    previewed_at: null,
    confirmed_at: null,
    finished_at: null,
    error: null,
    waiting: false,
    ...over,
  };
}

/** The page's reads; `polls` answers the deletion's reads in turn (the last one repeats). */
function routes(polls: Deletion[] = []) {
  let i = 0;
  get.mockImplementation(async (path: string) => {
    if (path === "/api/plugins?release=true")
      return { plugins: [tagger], policy: { allow_unreviewed: false } };
    if (path === `/api/plugins/${ID}`) return structuredClone(tagger);
    if (path === `/api/plugins/${ID}/data/deletions/del-1`) {
      const d = polls[Math.min(i, polls.length - 1)];
      i++;
      // a fresh object each read, as the network would give
      return structuredClone(d);
    }
    if (path.includes("/writes")) return { writes: [] };
    if (path.endsWith("/settings")) return { schema: null, values: {}, strings: {} };
    if (path.endsWith("/downstream"))
      return { stages: [], also: [], processes: [], loops: [], features: [] };
    if (path.endsWith("/flow"))
      return { id: ID, version: "1", name: "", graph: { nodes: [], edges: [] }, missing: [] };
    if (path.endsWith("/graph")) return { graph: { nodes: [], edges: [] }, findings: [] };
    if (path === "/api/plugins/trust")
      return {
        store_keys: false,
        revoked_version: 0,
        revoked_expired: false,
        catalog_version: 0,
        catalog_expired: false,
        store_installs_ok: false,
      };
    if (path === "/api/plugins/store-account")
      return { linked: false, store: "https://plugins.maktaba.tv" };
    if (path === "/api/libraries/summary") return { items: [] };
    if (path.startsWith("/api/plugins/data-kept")) return { plugins: [] };
    throw new Error("unexpected " + path);
  });
}

const open = () =>
  renderPage(<PluginsSection />, { path: `/settings/plugins/${ID}`, route: "/settings/plugins/*" });

beforeEach(() => {
  localStorage.removeItem("mkt:locale");
  for (const f of [get, post, put, del]) f.mockReset();
});
afterEach(() => localStorage.removeItem("mkt:locale"));

describe("a plugin's page (story 62.06)", () => {
  it("says whether someone waits on it, what starts it and what it gives (54.54)", async () => {
    routes();
    open();
    const kind = await screen.findByTestId("plugin-kind");
    for (const k of ["usage.response.background", "starts.work", "gives.metadata", "gives.files"])
      expect(kind).toHaveTextContent(EN[`plugins.${k}`]!);
  });

  it("has no purge: removing says what stays and links to its Data page", async () => {
    routes();
    del.mockResolvedValue({
      id: ID,
      queued_jobs_dropped: 0,
      data_page: `/settings/plugins/${ID}/data`,
    });
    open();
    const remove = await screen.findByRole("button", { name: EN["plugins.action.remove"] });
    // one destructive way out, and it deletes nothing
    expect(screen.queryByRole("button", { name: /clear what it wrote/i })).toBeNull();
    await userEvent.click(remove);
    const dialog = await screen.findByRole("dialog");
    expect(within(dialog).getByTestId("remove-keeps")).toHaveTextContent(
      "Its data, what it changed and its settings stay. You can see and delete them, item by item, on its Data page."
    );
    expect(
      within(dialog).getByRole("link", { name: EN["plugins.remove.data_link"] })
    ).toHaveAttribute("href", `/settings/plugins/${ID}/data`);
    // the page's own link to the Data page is there too
    expect(screen.getByTestId("plugin-data-link")).toHaveAttribute(
      "href",
      `/settings/plugins/${ID}/data`
    );
    await userEvent.click(
      within(dialog).getByRole("button", { name: EN["plugins.action.remove"] })
    );
    await waitFor(() => expect(del).toHaveBeenCalledTimes(1));
    // no purge flag rides along
    expect(del.mock.calls[0][0]).toBe(`/api/plugins/${ID}`);
    expect(AR["plugins.remove.keep_data"]).toBeTruthy();
    expect(AR["plugins.remove.data_link"]).toBeTruthy();
  });

  it("a rollback that must clear counts it exactly first, then sends the deletion and its token", async () => {
    routes([
      deletion({ state: "counting" }),
      deletion({
        state: "previewed",
        counted: { stored_data: { plugin_data: 40, plugin_kv: 2 } },
        token: "tok-1",
      }),
    ]);
    post.mockImplementation(async (path: string) => {
      if (path === `/api/plugins/${ID}/rollback`)
        throw new ApiError({
          type: "x",
          title: "plugin_data_newer",
          status: 409,
          detail: "plugin_data_newer",
          code: "plugin_data_newer",
        } as never);
      if (path === `/api/plugins/${ID}/data/deletions`) return { deletion_id: "del-1" };
      if (path === `/api/plugins/${ID}/rollback?clear_data=true`) return structuredClone(tagger);
      throw new Error("unexpected post " + path);
    });
    open();
    await userEvent.click(
      await screen.findByRole("button", {
        name: EN["plugins.versions.rollback"].replace("{version}", "0.9.0"),
      })
    );
    const dialog = await screen.findByRole("dialog");
    expect(dialog).toHaveTextContent(EN["plugins.versions.clear_title"]);
    // what is cleared is the plugin's stored data, counted by the queue
    await waitFor(() =>
      expect(post).toHaveBeenCalledWith(`/api/plugins/${ID}/data/deletions`, {
        items: [{ category: "stored_data" }],
      })
    );
    const confirm = within(dialog).getByRole("button", {
      name: EN["plugins.versions.clear_confirm"],
    });
    // the exact count, once the queue counted it; the button waits for it
    expect(
      await within(dialog).findByText(/Clearing deletes exactly 42 rows/, {}, { timeout: 4000 })
    ).toBeInTheDocument();
    expect(confirm).toBeEnabled();
    await userEvent.click(confirm);
    await waitFor(() =>
      expect(post).toHaveBeenCalledWith(`/api/plugins/${ID}/rollback?clear_data=true`, {
        deletion_id: "del-1",
        token: "tok-1",
      })
    );
    expect(await screen.findByText(EN["plugins.versions.rolled_back"])).toBeInTheDocument();
  });

  it("the clear's confirm stays off while counting, and a failed count says so", async () => {
    routes([deletion({ state: "failed", error: "boom" })]);
    post.mockImplementation(async (path: string) => {
      if (path === `/api/plugins/${ID}/rollback`)
        throw new ApiError({
          type: "x",
          title: "plugin_data_newer",
          status: 409,
          detail: "plugin_data_newer",
          code: "plugin_data_newer",
        } as never);
      if (path === `/api/plugins/${ID}/data/deletions`) return { deletion_id: "del-1" };
      throw new Error("unexpected post " + path);
    });
    open();
    await userEvent.click(
      await screen.findByRole("button", {
        name: EN["plugins.versions.rollback"].replace("{version}", "0.9.0"),
      })
    );
    const dialog = await screen.findByRole("dialog");
    expect(
      await within(dialog).findByText(EN["plugins.versions.clear_failed"])
    ).toBeInTheDocument();
    expect(
      within(dialog).getByRole("button", { name: EN["plugins.versions.clear_confirm"] })
    ).toBeDisabled();
    expect(post).not.toHaveBeenCalledWith(
      `/api/plugins/${ID}/rollback?clear_data=true`,
      expect.anything()
    );
    for (const k of ["clear_counting", "clear_count", "clear_failed"])
      expect(AR[`plugins.versions.${k}`]).toBeTruthy();
  });
});

describe("Settings → Plugins: Removed, data kept (story 62.06)", () => {
  it("lists the removed plugins that left data, each linked to its Data page", async () => {
    routes();
    const base = get.getMockImplementation()!;
    get.mockImplementation(async (path: string) =>
      path === "/api/plugins/data-kept?lang=en"
        ? { plugins: [{ id: "dev.example.gone", label: "Gone plugin" }] }
        : base(path)
    );
    renderPage(<PluginsSection />, { path: "/settings/plugins", route: "/settings/plugins/*" });
    const kept = await screen.findByTestId("plugins-kept");
    expect(
      within(kept).getByRole("heading", { name: EN["plugins.kept.title"] })
    ).toBeInTheDocument();
    expect(kept).toHaveTextContent("Gone plugin");
    expect(within(kept).getByRole("link", { name: EN["plugins.kept.open"] })).toHaveAttribute(
      "href",
      "/settings/plugins/dev.example.gone/data"
    );
    expect(AR["plugins.kept.title"]).toBeTruthy();
  });

  it("is hidden when none is kept, and when the list cannot be read", async () => {
    routes();
    renderPage(<PluginsSection />, { path: "/settings/plugins", route: "/settings/plugins/*" });
    expect(await screen.findByRole("heading", { name: /Tagger/ })).toBeInTheDocument();
    await waitFor(() => expect(get).toHaveBeenCalledWith("/api/plugins/data-kept?lang=en"));
    expect(screen.queryByTestId("plugins-kept")).toBeNull();
  });

  it("an error reading the list is quiet", async () => {
    routes();
    const base = get.getMockImplementation()!;
    get.mockImplementation(async (path: string) => {
      if (path.startsWith("/api/plugins/data-kept")) throw new Error("down");
      return base(path);
    });
    renderPage(<PluginsSection />, { path: "/settings/plugins", route: "/settings/plugins/*" });
    expect(await screen.findByRole("heading", { name: /Tagger/ })).toBeInTheDocument();
    await waitFor(() => expect(get).toHaveBeenCalledWith("/api/plugins/data-kept?lang=en"));
    expect(screen.queryByTestId("plugins-kept")).toBeNull();
    expect(screen.queryByRole("alert")).toBeNull();
  });
});
