// Story 62.05 §6: a plugin's data page against a mocked API: estimates say "about", Count
// exactly → Counting… → the confirm dialog with the exact rows and a typed name over 10,000
// rows → confirm with the token; Waiting behind another deletion; Cancel; a failed deletion
// whose plugin role is unusable says why and offers Try again; Arabic plural forms.
import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";

const { get, post } = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn() }));
vi.mock("../../lib/api", async () => {
  const actual = await vi.importActual<typeof import("../../lib/api")>("../../lib/api");
  return { ...actual, api: { ...actual.api, get, post } };
});

import en from "../../i18n/en.json";
import ar from "../../i18n/ar.json";
import type { Deletion, PluginData as Inventory } from "../../lib/pluginDataApi";
import { renderPage } from "../../test/pageHarness";
import { PluginData } from "./PluginData";
import { pluralKey } from "../../lib/plural";

const EN = en as Record<string, string>;
const AR = ar as Record<string, string>;
const ID = "tv.maktaba.review";

const INV: Inventory = {
  plugin: ID,
  state: "enabled",
  label: "Review",
  categories: [
    {
      id: "eval_sets",
      label: "Eval sets",
      what: "Held-out sets of segments.",
      on_delete: "The sets and their runs are gone.",
      rows_about: 2912,
      bytes_about: 1468006,
      tables: [
        { table: "eval_sets", rows_about: 2, bytes_about: 8192 },
        { table: "eval_items", rows_about: 2909, bytes_about: 1400000 },
        { table: "eval_runs", rows_about: 2, bytes_about: 8192 },
      ],
      examples: [{ title: "ar-eval-v1", detail: "2,909 pending", at: "2026-12-01T10:00:00Z" }],
      examples_complete: false,
      groups: [
        { group: "g1", label: "ar-eval-v1" },
        { group: "g2", label: "ar-eval-v2" },
      ],
    },
  ],
  builtin: [{ id: "action_records", rows: 3, oldest: null, newest: null }],
};

function deletion(over: Partial<Deletion> = {}): Deletion {
  return {
    id: "d1",
    plugin: ID,
    state: "counting",
    items: [{ category: "eval_sets", group: "g1" }],
    counted: null,
    deleted: {},
    cursor: null,
    requested_by: "u-admin",
    requested_at: "2026-12-07T10:00:00Z",
    previewed_at: null,
    confirmed_at: null,
    finished_at: null,
    error: null,
    waiting: false,
    ...over,
  };
}

let list: Deletion[] = [];
let record: Deletion = deletion();

// every answer is a fresh copy, as from the network: the page's polls run on each answer's
// identity, and a test that changes list or record mid-way must not stop them
function routes() {
  get.mockImplementation((path: string) => {
    if (path.startsWith(`/api/plugins/${ID}/data?`)) return Promise.resolve(INV);
    if (path === `/api/plugins/${ID}/data/deletions`)
      return Promise.resolve({ deletions: structuredClone(list) });
    if (path.startsWith(`/api/plugins/${ID}/data/deletions/`))
      return Promise.resolve(structuredClone(record));
    return Promise.reject(new Error(`unexpected GET ${path}`));
  });
}

function open() {
  renderPage(<PluginData pollMs={5} />, {
    path: `/settings/plugins/${ID}/data`,
    route: "/settings/plugins/:id/data",
  });
}

beforeEach(() => {
  list = [];
  record = deletion();
  routes();
  post.mockReset();
  localStorage.setItem("mkt:locale", "en");
});
afterEach(() => {
  get.mockReset();
  localStorage.clear();
});

describe("PluginData", () => {
  it("labels every estimate about, with examples and groups, nothing ticked", async () => {
    open();
    const card = await screen.findByTestId("data-category-eval_sets");
    expect(within(card).getByTestId("category-about")).toHaveTextContent("About 2,912 rows");
    expect(within(card).getByText("About 2,909 rows")).toBeInTheDocument();
    expect(within(card).getByText(/ar-eval-v1/, { selector: "strong" })).toBeInTheDocument();
    expect(within(card).getByTestId("examples-incomplete")).toBeInTheDocument();
    for (const cb of screen.getAllByRole("checkbox")) expect(cb).not.toBeChecked();
    expect(screen.getByRole("button", { name: EN["pluginData.countExactly"] })).toBeDisabled();
    expect(screen.getByTestId("data-builtin-action_records")).toHaveTextContent("3 rows");
  });

  it("counts, shows the exact rows and asks for the name over 10,000 rows before deleting", async () => {
    const user = userEvent.setup();
    open();
    await user.click(await screen.findByRole("checkbox", { name: /ar-eval-v1/ }));
    post.mockResolvedValueOnce({ deletion_id: "d1" });
    record = deletion();
    await user.click(screen.getByRole("button", { name: EN["pluginData.countExactly"] }));
    expect(post).toHaveBeenCalledWith(`/api/plugins/${ID}/data/deletions`, {
      items: [{ category: "eval_sets", group: "g1" }],
    });
    expect(await screen.findByTestId("preview-status")).toHaveTextContent(
      EN["pluginData.counting"]!
    );
    record = deletion({
      state: "previewed",
      counted: { "eval_sets:g1": { eval_items: 12909, eval_runs: 2, eval_sets: 1 } },
      token: "tok",
    });
    const dialog = await screen.findByTestId("confirm-dialog", {}, { timeout: 5000 });
    expect(dialog).toHaveTextContent("12,909 rows");
    expect(dialog).toHaveTextContent("eval_runs: 2 rows");
    expect(dialog).toHaveTextContent("eval_sets: 1 row");
    expect(dialog).toHaveTextContent(INV.categories![0]!.on_delete);
    const del = screen.getByTestId("confirm-delete");
    expect(del).toBeDisabled();
    await user.type(within(dialog).getByRole("textbox"), "ar-eval-v");
    expect(del).toBeDisabled();
    await user.type(within(dialog).getByRole("textbox"), "1");
    expect(del).toBeEnabled();
    post.mockResolvedValueOnce(deletion({ state: "queued" }));
    await user.click(del);
    expect(post).toHaveBeenLastCalledWith(`/api/plugins/${ID}/data/deletions/d1/confirm`, {
      token: "tok",
    });
  });

  it("deletes a small item without a typed name", async () => {
    const user = userEvent.setup();
    open();
    await user.click(await screen.findByRole("checkbox", { name: /ar-eval-v2/ }));
    post.mockResolvedValueOnce({ deletion_id: "d1" });
    record = deletion({
      state: "previewed",
      items: [{ category: "eval_sets", group: "g2" }],
      counted: { "eval_sets:g2": { eval_items: 5, eval_runs: 0, eval_sets: 1 } },
      token: "t2",
    });
    await user.click(screen.getByRole("button", { name: EN["pluginData.countExactly"] }));
    const dialog = await screen.findByTestId("confirm-dialog");
    expect(within(dialog).queryByRole("textbox")).toBeNull();
    expect(screen.getByTestId("confirm-delete")).toBeEnabled();
  });

  it("says Waiting while another deletion runs first", async () => {
    const user = userEvent.setup();
    open();
    await user.click(await screen.findByRole("checkbox", { name: /Eval sets/ }));
    post.mockResolvedValueOnce({ deletion_id: "d1" });
    record = deletion({ waiting: true });
    await user.click(screen.getByRole("button", { name: EN["pluginData.countExactly"] }));
    await waitFor(() =>
      expect(screen.getByTestId("preview-status")).toHaveTextContent(EN["pluginData.waiting"]!)
    );
  });

  it("shows running deletions with progress and cancels them", async () => {
    const user = userEvent.setup();
    list = [
      deletion({
        id: "r1",
        state: "running",
        counted: { "eval_sets:g1": { eval_items: 100 } },
        deleted: { "eval_sets:g1": { eval_items: 40 } },
      }),
    ];
    open();
    const row = await screen.findByTestId("deletion-r1");
    expect(row).toHaveTextContent("40 of 100 rows deleted");
    // the list turns cancelled only once the cancel is posted: a poll before the click would
    // otherwise take the Cancel button away under it
    post.mockImplementationOnce(() => {
      list = [
        deletion({ id: "r1", state: "cancelled", deleted: { "eval_sets:g1": { eval_items: 40 } } }),
      ];
      return Promise.resolve(deletion({ id: "r1", state: "cancelled" }));
    });
    await user.click(
      within(await screen.findByTestId("deletion-r1")).getByRole("button", {
        name: EN["pluginData.cancel"],
      })
    );
    await waitFor(() =>
      expect(post).toHaveBeenCalledWith(`/api/plugins/${ID}/data/deletions/r1/cancel`)
    );
    await waitFor(() =>
      expect(screen.getByTestId("deletion-r1")).toHaveTextContent(
        EN["pluginData.dstate.cancelled"]!
      )
    );
  });

  it("explains an unusable plugin role and tries again with the same items", async () => {
    const user = userEvent.setup();
    list = [deletion({ id: "f1", state: "failed", error: "plugin_role_unusable" })];
    open();
    const row = await screen.findByTestId("deletion-f1");
    expect(row).toHaveTextContent(EN["pluginData.error.plugin_role_unusable"]!);
    post.mockResolvedValueOnce({ deletion_id: "d2" });
    await user.click(within(row).getByRole("button", { name: EN["pluginData.tryAgain"] }));
    expect(post).toHaveBeenCalledWith(`/api/plugins/${ID}/data/deletions`, {
      items: [{ category: "eval_sets", group: "g1" }],
    });
  });

  it("speaks Arabic with its plural forms, right to left", async () => {
    localStorage.setItem("mkt:locale", "ar");
    open();
    const card = await screen.findByTestId("data-category-eval_sets");
    expect(document.documentElement.dir).toBe("rtl");
    expect(within(card).getByTestId("category-about")).toHaveTextContent("نحو 2,912 صف");
    expect(screen.getByTestId("data-builtin-action_records")).toHaveTextContent("3 صفوف");
    expect(AR[pluralKey("ar", "pluginData.rows", 2)]).toBe("صفّان");
    expect(AR[pluralKey("ar", "pluginData.rows", 11)]).toBe("{count} صفًّا");
    expect(AR[pluralKey("ar", "pluginData.rows", 0)]).toBe("لا صفوف");
  });
});

// Story 62.06: a third-party plugin's page lists every built-in category, item by item
const TP = "dev.example.tagger";
const TP_INV: Inventory = {
  plugin: TP,
  state: "enabled",
  label: "Tagger",
  categories: [],
  builtin: [
    {
      id: "stored_data",
      rows: 12,
      oldest: "2026-11-01T10:00:00Z",
      newest: "2026-12-01T10:00:00Z",
      parts: [{ name: "video", rows: 12, bytes: 4096 }],
      groups: [{ group: "kind:video", label: "video", rows: 12 }],
      deletable: true,
    },
    {
      id: "files",
      rows: 2,
      bytes: 2048,
      oldest: null,
      newest: null,
      parts: [{ name: "poster", rows: 2, bytes: 2048 }],
      groups: [{ group: "unused", label: "", rows: 1 }],
      used_files: [
        {
          path: "plugins/dev.example.tagger/poster-1.jpg",
          kind: "poster",
          bytes: 1024,
          write: 41,
          target: "videos",
          subject: "v1",
        },
      ],
      deletable: true,
    },
    {
      id: "writes",
      rows: 40,
      oldest: null,
      newest: null,
      writes: { revertible: 33, changed: 7, undone: 0 },
      parts: [{ name: "video_tags", rows: 40, revertible: 33, changed: 7, undone: 0 }],
      groups: [{ group: "changed", label: "", rows: 7 }],
      deletable: true,
    },
    {
      id: "settings",
      rows: 2,
      oldest: null,
      newest: null,
      settings: [
        { section: "tagger", key: "threshold", name: "threshold", value: 0.8 },
        { section: "tagger", key: "mode", name: "mode", value: "fast" },
      ],
      deletable: true,
    },
    {
      id: "grants",
      rows: 1,
      oldest: null,
      newest: null,
      grants: { capabilities: ["tags.write"], libraries: ["lib-1"], all_libraries: false },
      deletable: false,
      note: "installed",
    },
    { id: "action_records", rows: 0, oldest: null, newest: null, deletable: false },
  ],
};

function openThird() {
  get.mockImplementation((path: string) => {
    if (path.startsWith(`/api/plugins/${TP}/data?`))
      return Promise.resolve(structuredClone(TP_INV));
    if (path === `/api/plugins/${TP}/data/deletions`) return Promise.resolve({ deletions: [] });
    return Promise.reject(new Error(`unexpected GET ${path}`));
  });
  renderPage(<PluginData pollMs={5} />, {
    path: `/settings/plugins/${TP}/data`,
    route: "/settings/plugins/:id/data",
  });
}

describe("PluginData: a third-party plugin (story 62.06)", () => {
  it("shows its changes split, 33 undoable and 7 changed since, and Undo posts all", async () => {
    const user = userEvent.setup();
    openThird();
    const card = await screen.findByTestId("data-builtin-writes");
    expect(within(card).getByTestId("writes-revertible")).toHaveTextContent(
      "33 changes can still be undone"
    );
    expect(within(card).getByTestId("writes-changed")).toHaveTextContent(
      "7 changed since by someone else"
    );
    expect(card).toHaveTextContent("33 can be undone, 7 changed since, 0 undone");
    // a deletion may name the records of changes someone changed since, alone
    expect(
      within(card).getByRole("checkbox", { name: /Records of changes someone changed since \(7\)/ })
    ).toBeInTheDocument();
    post.mockResolvedValueOnce({ reverted: 33 });
    await user.click(within(card).getByTestId("writes-undo"));
    await waitFor(() =>
      expect(post).toHaveBeenCalledWith(`/api/plugins/${TP}/writes/revert`, { all: true })
    );
    expect(
      await within(await screen.findByTestId("data-builtin-writes")).findByRole("status")
    ).toHaveTextContent("33 changes undone");
  });

  it("lists every built-in category: settings with their values, grants, a used file", async () => {
    openThird();
    for (const id of ["stored_data", "files", "writes", "settings", "grants", "action_records"])
      expect(await screen.findByTestId(`data-builtin-${id}`)).toBeInTheDocument();
    const settings = screen.getByTestId("data-builtin-settings");
    expect(within(settings).getByTestId("builtin-rows")).toHaveTextContent(
      "2 settings differ from the defaults"
    );
    const values = within(settings).getByTestId("builtin-settings");
    expect(values).toHaveTextContent("tagger.threshold: 0.8");
    expect(values).toHaveTextContent("tagger.mode: fast");
    // grants are shown, and cannot be deleted while the plugin is installed
    const grants = screen.getByTestId("data-builtin-grants");
    expect(within(grants).getByTestId("builtin-grants")).toHaveTextContent("tags.write");
    expect(within(grants).getByTestId("builtin-grants")).toHaveTextContent("lib-1");
    expect(within(grants).getByRole("checkbox")).toBeDisabled();
    expect(within(grants).getByTestId("builtin-note")).toHaveTextContent(
      EN["pluginData.note.installed"]!
    );
    // a file still in use is listed with the change that made it
    const files = screen.getByTestId("data-builtin-files");
    const used = within(files).getByTestId("builtin-used-files");
    expect(used).toHaveTextContent("plugins/dev.example.tagger/poster-1.jpg");
    expect(used).toHaveTextContent("used by change 41 (a video's poster)");
    expect(within(files).getByText(EN["pluginData.part.files.poster"]!)).toBeInTheDocument();
    expect(
      within(files).getByRole("checkbox", { name: /Files nothing uses \(1\)/ })
    ).toBeInTheDocument();
    // stored data by kind, deletable by group
    const stored = screen.getByTestId("data-builtin-stored_data");
    expect(within(stored).getByTestId("builtin-rows")).toHaveTextContent("12 rows");
    expect(within(stored).getByRole("checkbox", { name: /video\u2069? \(12\)/ })).toBeEnabled();
  });

  it("names a picked built-in group in its preview", async () => {
    const user = userEvent.setup();
    openThird();
    const stored = await screen.findByTestId("data-builtin-stored_data");
    await user.click(within(stored).getByRole("checkbox", { name: /video\u2069? \(12\)/ }));
    post.mockResolvedValueOnce({ deletion_id: "d1" });
    await user.click(screen.getByRole("button", { name: EN["pluginData.countExactly"] }));
    expect(post).toHaveBeenCalledWith(`/api/plugins/${TP}/data/deletions`, {
      items: [{ category: "stored_data", group: "kind:video" }],
    });
  });
});

describe("plugin data strings", () => {
  const ours = Object.keys(EN).filter(
    (k) => k.startsWith("pluginData.") || k.startsWith("plugins.data.")
  );
  it("are in both languages", () => {
    for (const k of ours) expect(AR[k], k).toBeTruthy();
    for (const k of Object.keys(AR).filter((k) => k.startsWith("pluginData.")))
      expect(EN[k], k).toBeTruthy();
  });
  it("count in Arabic's six forms", () => {
    for (const b of [
      "pluginData.rows",
      "pluginData.rowsAbout",
      "pluginData.deletedRows",
      "pluginData.files.n",
      "pluginData.settings.n",
      "pluginData.writes.revertible",
      "pluginData.writes.changed",
      "pluginData.writes.undone",
    ])
      for (const f of ["zero", "one", "two", "few", "many", "other"])
        expect(AR[`${b}.${f}`], `${b}.${f}`).toBeTruthy();
  });
});
