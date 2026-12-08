// /admin/libraries/:id: every section of one library with its reads, the
// #section the address names, the queue actions, failing items linked to
// their items, the conversion settings saved inside the library's settings
// (other settings kept), the library's access saved as grants, an unknown
// library, a load error, the admins-only gate, Arabic and axe.
import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { act, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { Route } from "react-router-dom";

const { get, post, put, patch, del } = vi.hoisted(() => ({
  get: vi.fn(),
  post: vi.fn(),
  put: vi.fn(),
  patch: vi.fn(),
  del: vi.fn(),
}));
vi.mock("../../lib/api", async () => {
  const actual = await vi.importActual<typeof import("../../lib/api")>("../../lib/api");
  return { ...actual, api: { ...actual.api, get, post, put, patch, delete: del } };
});

import { ApiError } from "../../lib/api";
import { LibraryAdmin, LIBRARY_SECTIONS } from "./LibraryAdmin";
import { LIBRARIES_SLOW_MS, LIBRARIES_TIMEOUT_MS } from "../../components/libdash/useLibraryBoard";
import { convertSettings } from "./library/sections";
import { renderPage, memberUser } from "../../test/pageHarness";
import { routeGet } from "../../test/queueHarness";
import { axeViolations } from "../../test/axe";
import { librariesFixture, snapshotFixture } from "../../test/fixtures/queues";
import { source, summary } from "../../test/fixtures/offline";
import type { User } from "../../lib/auth";

const ID = "lib-1";
const LIB = {
  id: ID,
  name: "Islamic lectures",
  roots: [
    { path: "/media/lectures", local_path: "/media/lectures", reachable: true, problem: null },
    { path: "/media/old", local_path: "/media/old", reachable: false, problem: "not-found" },
  ],
  settings: { language: "ar", convert: { allow_reencode: false, keep: 1 } },
  created_at: "2026-10-17T09:00:00Z",
  updated_at: "2026-10-17T09:00:00Z",
  counts: { total: 1840, missing: 4, failed: 2, ready: 1834, processing: 0 },
  last_scan: null,
  scanning: false,
  conflicts: [],
};
const OTHER = { ...LIB, id: "lib-2", name: "قصة وآية", settings: {}, roots: [LIB.roots[0]] };
const failure = (i: number) => ({
  job_id: 100 + i,
  stage: "link",
  subject_kind: "video",
  subject_id: `v-${i}`,
  label: `Lecture ${i}`,
  path: null,
  library_id: ID,
  library_name: LIB.name,
  state: "failed",
  status: "failing",
  message: "no match on YouTube",
  signature: null,
  class: null,
  parked_on: null,
  reason: "",
  attempts: 3,
  max_attempts: 3,
  first_failed_at: null,
  last_failed_at: null,
  missing_confirmed_at: null,
  youtube_id: null,
});
const ACL = {
  users: [
    { id: "u-1", username: "sara" },
    { id: "u-2", username: "omar" },
  ],
  libraries: [{ id: ID, name: LIB.name }],
  grants: [
    { user_id: "u-1", library_id: ID, role: "read" },
    { user_id: "u-2", library_id: "lib-2", role: "admin" },
  ],
};

function open(over: Record<string, unknown> = {}, opts: { user?: User; path?: string } = {}) {
  routeGet(get, {
    "/api/libraries/manage": { items: [LIB, OTHER], conflict_groups: [] },
    "/api/queues/libraries": { items: librariesFixture },
    [`/api/libraries/${ID}/offline-summary`]: summary({ library_id: ID }),
    "/api/queues/libraries/activity": {
      days: ["2026-11-01", "2026-11-02"],
      items: [{ library_id: ID, done: [40, 2], failed: [3, 0] }],
    },
    "/api/queues/failures": {
      items: [failure(1), failure(2)],
      next: null,
      facets: {
        library: [{ value: ID, count: 8 }],
        stage: [],
        class: [],
        signature: [],
        status: [],
      },
    },
    "/api/queues": snapshotFixture,
    [`/api/libraries/${ID}/stats`]: {
      total_videos: 1840,
      total_duration_sec: 7200 * 3,
      source_size_bytes: 5 * 2 ** 30,
      derived_size_bytes: 2 ** 30,
    },
    [`/api/libraries/${ID}/series`]: { total: 12, items: [] },
    [`/api/libraries/${ID}/youtube/sources`]: { items: [source({ library_id: ID })] },
    "/api/admin/library-acl": ACL,
    ...over,
  });
  return renderPage(<LibraryAdmin />, {
    path: opts.path ?? `/admin/libraries/${ID}`,
    route: "/admin/libraries/:id",
    user: opts.user,
    extraRoutes: (
      <>
        <Route path="/admin/libraries" element={<p>manage page</p>} />
        <Route path="/queue/items/:kind/:id" element={<p>item page</p>} />
      </>
    ),
  });
}
const section = (name: string) => screen.getByRole("region", { name });
async function ready() {
  expect(
    await screen.findByRole("heading", { level: 1, name: /Islamic lectures/ })
  ).toBeInTheDocument();
}

beforeEach(() => {
  for (const f of [get, post, put, patch, del]) f.mockReset();
});
afterEach(() => vi.restoreAllMocks());

describe("LibraryAdmin", () => {
  it("shows every section, in the page's nav, with what it reads; no axe violations", async () => {
    const { container } = open();
    await ready();
    const nav = screen.getByRole("navigation", { name: "Sections of this library" });
    expect(
      within(nav)
        .getAllByRole("link")
        .map((a) => a.getAttribute("href"))
    ).toEqual(LIBRARY_SECTIONS.map((s) => `#${s}`));
    const overview = section("Overview");
    await waitFor(() => expect(within(overview).getByText("12")).toBeInTheDocument());
    expect(within(overview).getByText("1 folders not reachable")).toBeInTheDocument();
    expect(within(overview).getByText("5 GB")).toBeInTheDocument();
    expect(within(overview).getByText("6")).toBeInTheDocument(); // hours

    const queues = section("Queue status");
    expect(await within(queues).findByText("8 failed")).toBeInTheDocument();
    expect(within(queues).getByRole("link", { name: "All 8 in Failing items" })).toHaveAttribute(
      "href",
      `/queue/failures?library=${ID}`
    );
    expect(within(queues).getByRole("link", { name: "Lecture 1" })).toHaveAttribute(
      "href",
      "/queue/items/video/v-1"
    );
    expect(
      within(queues).getByRole("link", { name: "Every queue item of this library" })
    ).toHaveAttribute("href", `/queue/items/library/${ID}`);
    expect(
      within(queues).getByRole("img", {
        name: /jobs finished per day over 2 days, 42 done and 3 failed/,
      })
    ).toBeInTheDocument();

    // YouTube sources inline, not in a dialog
    expect(
      (await within(section("YouTube sources")).findAllByText(/UCaaaaaaaaaaaaaaaaaaaaaa/)).length
    ).toBeGreaterThan(0);
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(within(section("Conversion to MP4")).getByText("37")).toBeInTheDocument();
    expect(
      within(section("Duplicates")).getByRole("link", { name: "2 duplicates to review" })
    ).toHaveAttribute("href", `/queue/duplicates?library=${ID}`);
    // four files in the trash and four videos missing from disk
    expect(within(section("Trash")).getAllByText("4")).toHaveLength(2);
    expect(within(section("Settings")).getByText("language, convert")).toBeInTheDocument();
    expect(await within(section("Access")).findByRole("combobox", { name: /sara/ })).toHaveValue(
      "read"
    );
    expect(within(section("Access")).getByRole("combobox", { name: /omar/ })).toHaveValue("none");
    // story 62.11: the word review settings are Review & correct's screen, linked on this library
    expect(
      within(section("Word review")).getByRole("link", {
        name: "Open this library's word review settings",
      })
    ).toHaveAttribute("href", `/review/settings?library=${ID}`);
    expect(await axeViolations(container)).toEqual([]);
  });

  it("opens at the #section the address names", async () => {
    const scroll = vi.fn();
    Element.prototype.scrollIntoView = scroll;
    open({}, { path: `/admin/libraries/${ID}#convert` });
    await ready();
    await waitFor(() => expect(document.activeElement?.id).toBe("convert"));
    expect(scroll).toHaveBeenCalled();
  });

  it("runs the queue actions for this library", async () => {
    post.mockResolvedValue({ queued: 1, jobs: [], dry_run: true, items: [] });
    open();
    await ready();
    const queues = section("Queue status");
    await userEvent.click(within(queues).getByRole("button", { name: "Re-queue" }));
    const dlg = await screen.findByRole("dialog", { name: "Queue work" });
    expect(within(dlg).getByRole("checkbox", { name: /Islamic lectures/ })).toBeChecked();
    await userEvent.keyboard("{Escape}");
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    for (const name of ["Refresh from YouTube", "Convert to MP4", "Find duplicates"]) {
      await userEvent.click(within(queues).getByRole("button", { name }));
      const d = await screen.findByRole("dialog");
      expect(within(d).getByText(/Islamic lectures/)).toBeInTheDocument();
      await userEvent.keyboard("{Escape}");
      await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    }
  });

  it("Run now starts the library's work held for the quiet hours (Epic 59)", async () => {
    post.mockResolvedValue({ jobs: 3 });
    open();
    await ready();
    await userEvent.click(within(section("Queue status")).getByRole("button", { name: "Run now" }));
    expect(post).toHaveBeenCalledWith(`/api/libraries/${ID}/run-now`);
    expect(await screen.findByText("The library's waiting work starts now.")).toBeInTheDocument();
  });

  it("says so when Run now fails", async () => {
    post.mockRejectedValue(new Error("boom"));
    open();
    await ready();
    await userEvent.click(within(section("Queue status")).getByRole("button", { name: "Run now" }));
    expect(post).toHaveBeenCalledWith(`/api/libraries/${ID}/run-now`);
    // the Run now line (the folder access panel says its own, unanswered here)
    expect(
      await screen.findByText("Something went wrong.", { selector: "p[role=status]" })
    ).toBeInTheDocument();
  });

  it("saves the conversion settings inside the library's settings, keeping the rest", async () => {
    expect(convertSettings(undefined)).toEqual({ allow_reencode: false, auto: false });
    expect(convertSettings({ convert: [] })).toEqual({ allow_reencode: false, auto: false });
    patch.mockResolvedValue({ id: ID });
    open();
    await ready();
    const conv = section("Conversion to MP4");
    const save = within(conv).getByRole("button", { name: "Save conversion settings" });
    expect(save).toBeDisabled();
    await userEvent.click(
      within(conv).getByRole("switch", { name: "Re-encode video MP4 cannot hold" })
    );
    await userEvent.click(
      within(conv).getByRole("switch", { name: "Convert new files after each scan" })
    );
    await userEvent.click(save);
    await waitFor(() =>
      expect(patch).toHaveBeenCalledWith(`/api/libraries/${ID}`, {
        settings: { language: "ar", convert: { allow_reencode: true, keep: 1, auto: true } },
      })
    );
    expect(await screen.findByText("Conversion settings saved.")).toBeInTheDocument();
  });

  it("shows the API's refusal when the settings do not save", async () => {
    patch.mockRejectedValue(
      new ApiError({ type: "about:blank", title: "Forbidden", status: 403, detail: "admins only" })
    );
    open();
    await ready();
    const conv = section("Conversion to MP4");
    await userEvent.click(
      within(conv).getByRole("switch", { name: "Convert new files after each scan" })
    );
    await userEvent.click(within(conv).getByRole("button", { name: "Save conversion settings" }));
    expect(await screen.findByText(/admins only/)).toBeInTheDocument();
  });

  it("saves only the changed access, as grants on this library", async () => {
    put.mockResolvedValue({});
    open();
    await ready();
    const access = section("Access");
    const omar = await within(access).findByRole("combobox", { name: /omar/ });
    const save = within(access).getByRole("button", { name: /Save/ });
    expect(save).toBeDisabled();
    await userEvent.selectOptions(omar, "write");
    await userEvent.click(within(access).getByRole("button", { name: /Save/ }));
    await waitFor(() =>
      expect(put).toHaveBeenCalledWith("/api/admin/library-acl", {
        grants: [{ user_id: "u-2", library_id: ID, role: "write" }],
      })
    );
  });

  it("the settings open the library's edit, merge and remove", async () => {
    open();
    await ready();
    const settings = section("Settings");
    await userEvent.click(within(settings).getByRole("button", { name: "Edit" }));
    expect(await screen.findByRole("dialog")).toBeInTheDocument();
    await userEvent.keyboard("{Escape}");
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    await userEvent.click(within(settings).getByRole("button", { name: /Remove/ }));
    expect(await screen.findByRole("dialog")).toBeInTheDocument();
  });

  it("an unknown library says so and links back to Manage libraries", async () => {
    open({}, { path: "/admin/libraries/nope" });
    expect(await screen.findByText("Library not found")).toBeInTheDocument();
    await userEvent.click(screen.getByRole("link", { name: "Manage libraries" }));
    expect(await screen.findByText("manage page")).toBeInTheDocument();
  });

  it("a load error offers to try again; the queue reads failing leave the rest", async () => {
    let fail = true;
    open({
      "/api/libraries/manage": () =>
        fail ? Promise.reject(new Error("500")) : { items: [LIB], conflict_groups: [] },
      "/api/queues/libraries": Promise.reject(new Error("500")),
      "/api/queues/failures": Promise.reject(new Error("500")),
    });
    await userEvent.click(await screen.findByRole("button", { name: "Try again" }));
    fail = false;
    await userEvent.click(await screen.findByRole("button", { name: "Try again" }));
    await ready();
    // the queue numbers failed: said so, with Try again, never an endless Loading
    const queues = section("Queue status");
    expect(within(queues).getByText("The queue numbers could not be read.")).toBeInTheDocument();
    expect(within(queues).getByRole("button", { name: "Try again" })).toBeInTheDocument();
  });

  it("queue numbers that never answer end in Try again, not an endless Loading", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      let answer = false;
      open({
        "/api/queues/libraries": () =>
          answer ? { items: librariesFixture } : new Promise(() => {}), // never settles
      });
      await ready();
      const queues = () => section("Queue status");
      expect(within(queues()).getByText("Loading…")).toBeInTheDocument();
      await act(async () => {
        await vi.advanceTimersByTimeAsync(LIBRARIES_SLOW_MS + 100);
      });
      expect(within(queues()).getByText(/This is taking longer than usual\./)).toBeInTheDocument();
      await act(async () => {
        await vi.advanceTimersByTimeAsync(LIBRARIES_TIMEOUT_MS);
      });
      expect(
        within(queues()).getByText(/The queue numbers could not be read\./)
      ).toBeInTheDocument();
      answer = true;
      await act(async () => {
        within(queues()).getByRole("button", { name: "Try again" }).click();
      });
      await waitFor(() => expect(within(queues()).queryByText(/could not be read/)).toBeNull());
      expect(within(queues()).queryByText("Loading…")).toBeNull();
    } finally {
      vi.useRealTimers();
    }
  });

  it("is the admins' page: a member sees the admins-only message and nothing is read", async () => {
    open({}, { user: memberUser });
    expect(
      await screen.findByText("You need administrator access to view this page.")
    ).toBeInTheDocument();
    expect(get).not.toHaveBeenCalled();
  });

  it("in Arabic names the sections in Arabic, right to left", async () => {
    localStorage.setItem("mkt:locale", "ar");
    try {
      open();
      await ready();
      expect(document.documentElement.getAttribute("dir")).toBe("rtl");
      expect(screen.getByRole("navigation", { name: "أقسام هذه المكتبة" })).toBeInTheDocument();
      expect(screen.getByRole("region", { name: "نظرة عامة" })).toBeInTheDocument();
      // the queues' stage titles in Arabic, never the API's English label
      await waitFor(() => expect(screen.getAllByText("الربط").length).toBeGreaterThan(0));
      expect(screen.queryByText("Link")).toBeNull();
    } finally {
      localStorage.removeItem("mkt:locale");
    }
  });
});

// Story 59.03 (T09): what Maktaba itself may do in the library's folders.
const RO_ACCESS = {
  library_id: ID,
  access: "ro",
  partial: true,
  checked_at: "2026-11-09T10:00:00Z",
  roots: [
    {
      path: "/volume1/Movies",
      access: "ro",
      partial: true,
      unreadable: ["/volume1/Movies/a.mkv"],
      mount_read_only: true,
      fix: {
        key: "library.fix.dsm",
        params: {
          share: "Movies",
          name: "maktaba",
          uid: "1026",
          path: "/volume1/Movies",
          dataset: "",
        },
      },
    },
  ],
  write_failures: [{ path: "/volume1/Movies/x.en.srt", at: "2026-11-09T09:00:00Z" }],
  runs_as: { uid: 1026, gid: 100, name: "maktaba" },
  platform: "dsm",
};
const DSM_FIX =
  "In Control Panel → Shared Folder → Movies → Edit → Permissions, give the user maktaba Read/Write (or Read only if you prefer).";

describe("LibraryAdmin, folder access (story 59.03)", () => {
  it("a read-only library shows Read only, the fix, and its actions off with the reason", async () => {
    open({
      "/api/libraries/manage": {
        items: [{ ...LIB, access: "ro", access_partial: true }, OTHER],
        conflict_groups: [],
      },
      [`/api/libraries/${ID}/access`]: RO_ACCESS,
    });
    await ready();
    const folders = section("Folder access");
    expect(await within(folders).findAllByText("Read only")).not.toHaveLength(0);
    expect(within(folders).getAllByText("Some files can't be read")).not.toHaveLength(0);
    expect(within(folders).getByText("Maktaba runs as user 1026, group 100")).toBeInTheDocument();
    expect(within(folders).getByText(DSM_FIX)).toBeInTheDocument();
    expect(
      within(folders).getByText("The folder is mounted read-only in the container.")
    ).toBeInTheDocument();
    expect(within(folders).getByText("/volume1/Movies/a.mkv")).toBeInTheDocument();
    expect(within(folders).getByText("/volume1/Movies/x.en.srt")).toBeInTheDocument();

    const reason = `This library is read-only for Maktaba. ${DSM_FIX}`;
    const convert = within(section("Conversion to MP4")).getAllByRole("button", {
      name: "Convert to MP4",
    })[0];
    expect(convert).toBeDisabled();
    expect(convert).toHaveAttribute("title", reason);
    const dedup = within(section("Duplicates")).getAllByRole("button", {
      name: "Find duplicates",
    })[0];
    expect(dedup).toBeDisabled();
    expect(dedup).toHaveAttribute("title", reason);
    // emptying the trash removes only the records of missing videos: it stays on
    expect(within(section("Trash")).queryByRole("note")).toBeNull();
    for (const name of ["Conversion to MP4", "Duplicates", "Queue status"]) {
      expect(within(section(name)).getByRole("note")).toHaveTextContent(reason);
    }
    expect(within(section("YouTube sources")).getByRole("note")).toHaveTextContent(reason);
  });

  it("Check access runs the check now and shows its answer", async () => {
    open({
      [`/api/libraries/${ID}/access`]: {
        ...RO_ACCESS,
        access: null,
        checked_at: null,
        roots: [],
        write_failures: [],
      },
    });
    await ready();
    const folders = section("Folder access");
    expect(await within(folders).findByText("Not checked yet.")).toBeInTheDocument();
    // never checked reads as read and write: the actions stay on
    expect(
      within(section("Conversion to MP4")).getAllByRole("button", { name: "Convert to MP4" })[0]
    ).toBeEnabled();
    post.mockResolvedValueOnce(RO_ACCESS);
    await userEvent.click(within(folders).getByRole("button", { name: "Check access" }));
    expect(post).toHaveBeenCalledWith(`/api/libraries/${ID}/check-access`);
    expect(await within(folders).findByText(DSM_FIX)).toBeInTheDocument();
    await waitFor(() =>
      expect(
        within(section("Conversion to MP4")).getAllByRole("button", { name: "Convert to MP4" })[0]
      ).toBeDisabled()
    );
  });

  it("in Arabic: the state, the user and the fix in Arabic", async () => {
    localStorage.setItem("mkt:locale", "ar");
    try {
      open({ [`/api/libraries/${ID}/access`]: RO_ACCESS });
      await ready();
      const folders = screen.getByRole("region", { name: "الوصول إلى المجلدات" });
      expect(await within(folders).findAllByText("قراءة فقط")).not.toHaveLength(0);
      expect(
        within(folders).getByText(/تعمل مكتبة بصفة المستخدم .*1026.* والمجموعة .*100/)
      ).toBeInTheDocument();
      expect(
        within(folders).getByText(/من لوحة التحكم ← المجلد المشترك ← Movies ← تعديل ← الأذونات/)
      ).toBeInTheDocument();
    } finally {
      localStorage.removeItem("mkt:locale");
    }
  });
});
