// Epic 62 story 62.03: Settings → Users has a "Can review and correct transcripts" switch per
// user, in English and Arabic, while a plugin with a reviewer screen is installed.
import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";

const { get, put, del } = vi.hoisted(() => ({ get: vi.fn(), put: vi.fn(), del: vi.fn() }));
vi.mock("../../lib/api", async () => {
  const actual = await vi.importActual<typeof import("../../lib/api")>("../../lib/api");
  return { ...actual, api: { ...actual.api, get, put, delete: del } };
});

import { ToastProvider } from "@ds/components/Toast/Toast";
import { ApiError } from "../../lib/api";
import { AdminUsers } from "./Users";
import { renderPage, adminUser } from "../../test/pageHarness";

const KEY = "mkt:admin:knownUsers";
const alice = { id: "u1", username: "alice", is_admin: true };
const bob = { id: "u2", username: "bob", is_admin: false };

function answers(screens: { role: string }[], bobRights: string[]) {
  get.mockImplementation(async (path: string) => {
    if (path === "/api/plugin-screens") return { screens };
    if (path === "/api/users/u2/rights") return { rights: bobRights };
    throw new ApiError({ type: "about:blank", title: "not found", status: 404 });
  });
}

function open() {
  return renderPage(
    <ToastProvider>
      <AdminUsers />
    </ToastProvider>,
    { path: "/admin/users", user: adminUser }
  );
}

describe("the review right on Settings → Users", () => {
  beforeEach(() => {
    for (const f of [get, put, del]) f.mockReset();
    localStorage.setItem(KEY, JSON.stringify([alice, bob]));
  });
  afterEach(() => {
    localStorage.clear();
    vi.restoreAllMocks();
  });

  it("grants and revokes it, in English", async () => {
    answers([{ role: "reviewer" }, { role: "admin" }], []);
    put.mockResolvedValue({ rights: ["review"] });
    del.mockResolvedValue({ rights: [] });
    open();
    const name = "Can review and correct transcripts";
    await waitFor(() => expect(screen.getAllByRole("switch", { name })).toHaveLength(2));
    const switches = screen.getAllByRole("switch", { name });
    expect(
      screen.getByText("They can correct transcripts in the libraries they can change.")
    ).toBeInTheDocument();
    const [adminSwitch, bobSwitch] = switches;
    // an admin can always review
    expect(adminSwitch).toBeChecked();
    expect(adminSwitch).toBeDisabled();
    expect(bobSwitch).not.toBeChecked();
    await userEvent.click(bobSwitch);
    await waitFor(() => expect(bobSwitch).toBeChecked());
    expect(put).toHaveBeenCalledWith("/api/users/u2/rights/review", {});
    expect(await screen.findByText(/can now review and correct transcripts/)).toBeInTheDocument();
    await userEvent.click(bobSwitch);
    await waitFor(() => expect(bobSwitch).not.toBeChecked());
    expect(del).toHaveBeenCalledWith("/api/users/u2/rights/review");
  });

  it("speaks Arabic", async () => {
    localStorage.setItem("mkt:locale", "ar");
    answers([{ role: "reviewer" }], ["review"]);
    open();
    const name = "يستطيع مراجعة النصوص المفرّغة وتصحيحها";
    await waitFor(() => expect(screen.getAllByRole("switch", { name })).toHaveLength(2));
    await waitFor(() => expect(screen.getAllByRole("switch", { name })[1]).toBeChecked());
    expect(
      screen.getByText("يستطيع تصحيح النصوص المفرّغة في المكتبات التي يستطيع تغييرها.")
    ).toBeInTheDocument();
    expect(screen.getByRole("columnheader", { name: "المراجعة" })).toBeInTheDocument();
  });

  it("is hidden while no plugin has a reviewer screen", async () => {
    answers([{ role: "admin" }], []);
    open();
    await waitFor(() => expect(get).toHaveBeenCalledWith("/api/plugin-screens"));
    expect(await screen.findByText("bob")).toBeInTheDocument();
    expect(screen.queryByRole("switch", { name: "Can review and correct transcripts" })).toBeNull();
    expect(screen.queryByRole("columnheader", { name: "Review" })).toBeNull();
  });
});
