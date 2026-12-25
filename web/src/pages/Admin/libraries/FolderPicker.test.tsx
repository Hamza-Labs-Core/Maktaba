// The folder picker's network shares: a dropped one is never an empty folder, Reconnect
// with its progress and failure, an added NFS share, and what is said where the server
// cannot mount.
import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { act, render, screen, waitFor, within, fireEvent } from "@testing-library/react";

const { get, post, put, del } = vi.hoisted(() => ({
  get: vi.fn(),
  post: vi.fn(),
  put: vi.fn(),
  del: vi.fn(),
}));
vi.mock("../../../lib/api", async () => {
  const actual = await vi.importActual<typeof import("../../../lib/api")>("../../../lib/api");
  return { ...actual, api: { ...actual.api, get, post, put, delete: del } };
});

import { ApiError } from "../../../lib/api";
import { I18nProvider } from "../../../lib/i18n";
import type { PlaceShare, Places } from "../../../lib/libraryAdminApi";
import { axeViolations } from "../../../test/axe";
import { FolderPicker } from "./FolderPicker";
import { splitAddress } from "./NetworkShare";

const LOCAL = "/Users/me/nas-nfs";
const NFS = {
  local: `${LOCAL}/`,
  protocol: "nfs",
  host: "192.168.1.10",
  export: "/volume1/Originals",
  options: "rw,nolocks",
  origin: "learned" as const,
};
const DOWN: PlaceShare = {
  state: "disconnected",
  network: false,
  mount: NFS,
  supported: true,
  code: "ok",
  request: null,
};
const request = (over: Record<string, unknown> = {}) => ({
  id: "r1",
  local: `${LOCAL}/`,
  state: "requested" as const,
  requested_by: "user:a",
  requested_at: new Date().toISOString(),
  ...over,
});
const conflict = (reason: string) =>
  new ApiError({ type: "about:blank", title: "conflict", status: 409, reason } as never);

let share: PlaceShare;
let network: Places["network"];
let extra: Places["places"];

const submitted = vi.fn((e: Event) => e.preventDefault());
const onPick = vi.fn();
const show = (start = "") =>
  render(
    <I18nProvider>
      {/* the picker lives inside the library's form */}
      <form onSubmit={(e) => submitted(e.nativeEvent)}>
        <FolderPicker start={start} onPick={onPick} onCancel={() => {}} />
      </form>
    </I18nProvider>
  );
const tick = () => act(() => vi.advanceTimersByTimeAsync(2100));

describe("FolderPicker: network shares", () => {
  beforeEach(() => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    share = { ...DOWN };
    network = { available: true, code: "ok", auto: true };
    extra = [];
    [get, post, put, del, submitted].forEach((f) => f.mockClear());
    get.mockImplementation((url: string) => {
      const path = new URL(url, "http://x").searchParams.get("path");
      if (path === null)
        return Promise.resolve({
          places: [
            { name: "Originals", path: "/Volumes/Originals", local_path: LOCAL, share },
            { name: "me", path: "/Users/me", local_path: "/Users/me" },
            ...extra,
          ],
          network,
        });
      if (share.state !== "connected" && path.startsWith("/Volumes/Originals"))
        return Promise.reject(conflict("share_disconnected"));
      return Promise.resolve({
        path,
        local_path: path,
        parent: null,
        entries: [{ name: "Lectures", path: `${path}/Lectures` }],
        truncated: false,
      });
    });
  });
  afterEach(() => {
    vi.useRealTimers();
    localStorage.clear();
  });

  it("says a dropped share is not connected, instead of an empty folder", async () => {
    const { container } = show();
    const row = await screen.findByTestId(`share-${LOCAL}`);
    expect(row).toHaveTextContent(/Not connected: this folder is on a network share/);
    expect(row).toHaveTextContent("192.168.1.10:/volume1/Originals");
    // it cannot be opened; the server's own folders can
    expect(screen.queryByRole("button", { name: /\/Volumes\/Originals/ })).toBeNull();
    expect(screen.getByRole("button", { name: /\/Users\/me/ })).toBeEnabled();
    expect(await axeViolations(container)).toEqual([]);
  });

  it("goes to the places when the library's folder is on a dropped share", async () => {
    show("/Volumes/Originals/Lectures");
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "That folder is on a network share that is not connected."
    );
    expect(await screen.findByTestId(`share-${LOCAL}`)).toBeInTheDocument();
  });

  it("reconnects, shows the progress and opens the folder when it is back", async () => {
    post.mockImplementation(() => {
      share = { ...DOWN, request: request() };
      return Promise.resolve({ machine: "home", remount: request() });
    });
    show();
    fireEvent.click(await screen.findByRole("button", { name: "Reconnect" }));
    expect(post).toHaveBeenCalledWith("/api/cluster/storage/remount", {
      machine: "home",
      local: LOCAL,
    });
    expect(await screen.findByText(/Connecting the share/)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Reconnect" })).toBeDisabled();
    await tick();
    expect(screen.getByText(/Connecting the share/)).toBeInTheDocument();
    share = { ...DOWN, state: "connected" };
    await tick();
    expect(await screen.findByRole("button", { name: /Lectures/ })).toBeInTheDocument();
    expect(submitted).not.toHaveBeenCalled();
  });

  it("gives the plain reason when it fails, and can be tried again", async () => {
    post.mockImplementation(() => {
      share = { ...DOWN, request: request({ state: "running" }) };
      return Promise.resolve({ machine: "home", remount: request() });
    });
    show();
    fireEvent.click(await screen.findByRole("button", { name: "Reconnect" }));
    await screen.findByText(/Connecting the share/);
    share = {
      ...DOWN,
      request: request({
        state: "failed",
        code: "mount_failed",
        message: "mount_nfs: can't mount: Permission denied",
      }),
    };
    await tick();
    expect(
      await screen.findByText(/It could not be connected: mount said: .*Permission denied/)
    ).toHaveTextContent(/ports above 1024/);
    expect(screen.getByRole("button", { name: "Reconnect" })).toBeEnabled();
    const looks = get.mock.calls.length;
    await tick();
    await tick();
    expect(get.mock.calls.length).toBe(looks); // nothing under way: no more looks
  });

  it("names the file that keeps a folder from being mounted on", async () => {
    share = {
      ...DOWN,
      request: request({ state: "failed", code: "not_empty", message: ".DS_Store" }),
    };
    show();
    expect(await screen.findByText(/such as \.DS_Store/)).toBeInTheDocument();
  });

  it("offers no Reconnect while the NAS does not answer", async () => {
    share = { ...DOWN, state: "not_answering" };
    show();
    expect(await screen.findByText(/The NAS does not answer/)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Reconnect" })).toBeNull();
  });

  it("says what to run where the server cannot mount", async () => {
    share = {
      ...DOWN,
      supported: false,
      code: "needs_root",
      command: "sudo mount -t nfs -o rw nas:/v /mnt/nas",
    };
    show();
    expect(await screen.findByText("sudo mount -t nfs -o rw nas:/v /mnt/nas")).toBeInTheDocument();
    expect(screen.getByText(/Run this on it as an administrator/)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Reconnect" })).toBeNull();
  });

  it("asks for the address of a share nobody saw mounted", async () => {
    share = { ...DOWN, mount: null, supported: false, code: "no_definition" };
    put.mockResolvedValue({ machine: "home", mounts: [] });
    post.mockResolvedValue({ machine: "home", remount: request() });
    show();
    const form = await screen.findByRole("group", { name: "Address of Originals" });
    // pasted whole: both fields are filled in
    const host = within(form).getByLabelText("NAS address");
    fireEvent.change(host, { target: { value: "192.168.1.10:/volume1/Originals" } });
    fireEvent.blur(host);
    expect(within(form).getByLabelText("NFS export path")).toHaveValue("/volume1/Originals");
    fireEvent.click(within(form).getByRole("button", { name: "Connect" }));
    await waitFor(() => expect(post).toHaveBeenCalled());
    expect(put).toHaveBeenCalledWith("/api/cluster/storage/mounts/home", {
      local: LOCAL,
      host: "192.168.1.10",
      export: "/volume1/Originals",
      options: "",
    });
  });

  it("adds a network folder and opens it once it is mounted", async () => {
    const at = "/Users/me/maktaba-network/Media";
    post.mockImplementation(() => {
      extra = [
        {
          name: "Media",
          path: at,
          local_path: at,
          share: { ...DOWN, network: true, request: request({ local: `${at}/` }) },
        },
      ];
      return Promise.resolve({ local: `${at}/`, remount: request(), code: "ok" });
    });
    show();
    fireEvent.click(await screen.findByRole("button", { name: "Add a network folder" }));
    const form = screen.getByRole("group", { name: "Add a network folder" });
    const host = within(form).getByLabelText("NAS address");
    fireEvent.change(host, { target: { value: "192.168.1.10" } });
    const path = within(form).getByLabelText("NFS export path");
    fireEvent.change(path, { target: { value: "/volume1/Media" } });
    // Enter connects; it never sends the library's form
    fireEvent.keyDown(path, { key: "Enter" });
    await waitFor(() =>
      expect(post).toHaveBeenCalledWith("/api/cluster/storage/network-folders", {
        host: "192.168.1.10",
        export: "/volume1/Media",
      })
    );
    expect(await screen.findByTestId(`share-${at}`)).toHaveTextContent(/Connecting the share/);
    extra = [{ ...extra[0]!, share: { ...DOWN, network: true, state: "connected" } }];
    await tick();
    expect(await screen.findByRole("button", { name: /Lectures/ })).toBeInTheDocument();
    expect(submitted).not.toHaveBeenCalled();
  });

  it("sends a Windows share to Finder and never asks for a password", async () => {
    const { container } = show();
    fireEvent.click(await screen.findByRole("button", { name: "Add a network folder" }));
    const form = screen.getByRole("group", { name: "Add a network folder" });
    fireEvent.change(within(form).getByLabelText("NFS export path"), { target: { value: "/x" } });
    for (const smb of ["smb://nas/Media", "\\\\nas\\Media", "//nas/Media"]) {
      fireEvent.change(within(form).getByLabelText("NAS address"), { target: { value: smb } });
      expect(within(form).getByRole("alert")).toHaveTextContent(/Connect to Server/);
      expect(within(form).getByRole("button", { name: "Connect" })).toBeDisabled();
    }
    expect(container.querySelector("input[type=password]")).toBeNull();
  });

  it("says why a network folder cannot be added in a container", async () => {
    network = { available: false, code: "container", auto: true };
    show();
    fireEvent.click(await screen.findByRole("button", { name: "Add a network folder" }));
    expect(screen.getByText(/runs in a container/)).toBeInTheDocument();
    expect(screen.queryByLabelText("NAS address")).toBeNull();
  });

  it("forgets an added folder, and says when a library uses it", async () => {
    share = { ...DOWN, network: true };
    del.mockRejectedValueOnce(conflict("in_use"));
    show();
    fireEvent.click(await screen.findByRole("button", { name: "Forget this share" }));
    expect(await screen.findByRole("alert")).toHaveTextContent(/A library uses this share/);
    del.mockResolvedValueOnce(undefined);
    fireEvent.click(screen.getByRole("button", { name: "Forget this share" }));
    await waitFor(() => expect(del).toHaveBeenCalledTimes(2));
    expect(del).toHaveBeenCalledWith(
      `/api/cluster/storage/network-folders?local=${encodeURIComponent(LOCAL)}`
    );
  });

  it("turns the automatic reconnect off", async () => {
    put.mockResolvedValue({ on: false });
    show();
    const box = await screen.findByRole("checkbox", { name: /Connect dropped shares again/ });
    expect(box).toBeChecked();
    fireEvent.click(box);
    await waitFor(() => expect(box).not.toBeChecked());
    expect(put).toHaveBeenCalledWith("/api/cluster/storage/auto-remount", { on: false });
  });

  it("speaks Arabic", async () => {
    localStorage.setItem("mkt:locale", "ar");
    show();
    expect(await screen.findByRole("button", { name: "إعادة الاتصال" })).toBeInTheDocument();
    expect(screen.getByText(/غير متصل: هذا المجلد على مشاركة شبكة/)).toBeInTheDocument();
  });

  it("reads an address typed in one go", () => {
    expect(splitAddress("nfs://nas/volume1/M")).toEqual({ host: "nas", export: "/volume1/M" });
    expect(splitAddress("[fd00::1]:/v")).toEqual({ host: "[fd00::1]", export: "/v" });
    expect(splitAddress("nas")).toBeNull();
    expect(splitAddress("smb://nas/M")).toBeNull();
  });
});
