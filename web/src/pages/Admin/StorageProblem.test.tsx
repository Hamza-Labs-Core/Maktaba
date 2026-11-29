// A machine that cannot read its libraries, on System health: the cause, the path map,
// Remount when the machine can, what to run when it cannot, and a mount definition.
import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";

const { post, put } = vi.hoisted(() => ({ post: vi.fn(), put: vi.fn() }));
vi.mock("../../lib/api", async () => {
  const actual = await vi.importActual<typeof import("../../lib/api")>("../../lib/api");
  return { ...actual, api: { ...actual.api, post, put } };
});

import { ApiError } from "../../lib/api";
import { I18nProvider } from "../../lib/i18n";
import type { StatusItem } from "../../lib/systemStatus";
import { StorageProblem } from "./StorageProblem";
import { StatusGrid } from "./StatusOverview";
import { MemoryRouter } from "react-router-dom";

const NFS = {
  local: "/Users/x/nas-nfs/",
  protocol: "nfs",
  host: "192.168.50.94",
  export: "/volume1/Originals",
  options: "rw,nolocks",
  origin: "learned" as const,
};

function item(over: Partial<StatusItem> = {}, details: Record<string, unknown> = {}): StatusItem {
  return {
    id: "storage_check:home",
    group: "dependencies",
    kind: "storage_check",
    name: "Home Mac",
    status: "down",
    code: "storage_empty_mount_point",
    params: {
      machine: "Home Mac",
      local: "/Users/x/nas-nfs",
      prefix: "/Volumes/Originals/",
      home: true,
    },
    reason: "",
    last_checked: new Date().toISOString(),
    help: "storage_check",
    details: {
      machine_id: "home",
      path_map: { "/Volumes/Originals/": "/Users/x/nas-nfs/" },
      diagnosis: [
        {
          prefix: "/Volumes/Originals/",
          local: "/Users/x/nas-nfs/",
          cause: "empty_mount_point",
          libraries: ["L"],
          mount: NFS,
          remount: { supported: true, code: "ok" },
        },
      ],
      remount_supported: true,
      remount_code: "ok",
      command: "mount -t nfs -o rw,nolocks 192.168.50.94:/volume1/Originals /Users/x/nas-nfs",
      ...details,
    },
    ...over,
  };
}

const show = (it: StatusItem) =>
  render(
    <I18nProvider>
      <StorageProblem it={it} />
    </I18nProvider>
  );

describe("StorageProblem", () => {
  beforeEach(() => {
    post.mockReset();
    put.mockReset();
  });
  afterEach(() => localStorage.clear());

  it("names the machine, the path map and the cause on the tile", () => {
    render(
      <I18nProvider>
        <MemoryRouter>
          <StatusGrid
            report={{
              status: "degraded",
              code: "",
              reason: "",
              checked_at: new Date().toISOString(),
              items: [item()],
              processes_supervised: true,
            }}
          />
        </MemoryRouter>
      </I18nProvider>
    );
    // the name is isolated for right-to-left pages
    expect(
      screen.getByText(/Library storage on Home Mac/, { selector: "strong" })
    ).toBeInTheDocument();
    expect(
      screen.getByText(
        "Home Mac cannot read its libraries: /Users/x/nas-nfs is an empty folder, not a mount point, so the share's mount has dropped."
      )
    ).toBeInTheDocument();
    expect(screen.getByText("/Volumes/Originals/")).toBeInTheDocument();
    expect(screen.getByText(/empty and not a mount point: the mount dropped/)).toBeInTheDocument();
    expect(screen.getByText(/wait instead of failing/)).toBeInTheDocument();
  });

  it("remounts through the machine and shows the request", async () => {
    post.mockResolvedValue({
      machine: "home",
      remount: {
        id: "r1",
        local: NFS.local,
        state: "requested",
        requested_by: "user:a1",
        requested_at: new Date().toISOString(),
      },
    });
    show(item());
    await userEvent.click(screen.getByRole("button", { name: "Remount" }));
    expect(post).toHaveBeenCalledWith("/api/cluster/storage/remount", {
      machine: "home",
      local: NFS.local,
    });
    expect(await screen.findByTestId("storage-remount-state")).toHaveTextContent(
      /the machine takes it within 30 seconds/
    );
    expect(screen.getByRole("button", { name: "Remounting…" })).toBeDisabled();
  });

  it("says when a remount already waits", async () => {
    post.mockRejectedValue(new ApiError({ type: "about:blank", title: "conflict", status: 409 }));
    show(item());
    await userEvent.click(screen.getByRole("button", { name: "Remount" }));
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "A remount is already waiting for this machine."
    );
  });

  it("shows the last remount's failure", () => {
    show(
      item(
        {},
        {
          remount_request: {
            id: "r1",
            local: NFS.local,
            state: "failed",
            code: "mount_failed",
            message: "mount_nfs: can't mount",
            requested_by: "user:a1",
            requested_at: new Date().toISOString(),
          },
        }
      )
    );
    expect(screen.getByTestId("storage-remount-state")).toHaveTextContent(
      "The remount failed: mount said: mount_nfs: can't mount"
    );
  });

  it("says what to run as an administrator when the machine cannot mount", () => {
    show(
      item(
        { name: "Linux box" },
        {
          machine_id: "n1",
          remount_supported: false,
          remount_code: "needs_root",
          command: "sudo mount -t nfs -o rw nas:/volume1/Originals /mnt/nas",
        }
      )
    );
    expect(screen.queryByRole("button", { name: "Remount" })).toBeNull();
    expect(
      screen.getByText(
        "Linux box cannot mount as Maktaba's user. Run this on it as an administrator:"
      )
    ).toBeInTheDocument();
    expect(
      screen.getByText("sudo mount -t nfs -o rw nas:/volume1/Originals /mnt/nas")
    ).toBeInTheDocument();
  });

  it("takes a definition when the machine never saw the mount", async () => {
    put.mockResolvedValue({ machine: "home", mounts: [{ ...NFS, origin: "admin" }] });
    show(
      item(
        {},
        {
          remount_supported: false,
          remount_code: "no_definition",
          command: undefined,
          diagnosis: [
            {
              prefix: "/Volumes/Originals/",
              local: NFS.local,
              cause: "empty_mount_point",
              mount: null,
              remount: { supported: false, code: "no_definition" },
            },
          ],
        }
      )
    );
    expect(screen.queryByRole("button", { name: "Remount" })).toBeNull();
    await userEvent.type(screen.getByLabelText("NFS server"), "192.168.50.94");
    await userEvent.type(screen.getByLabelText("Export path"), "/volume1/Originals");
    await userEvent.clear(screen.getByLabelText("Mount options"));
    await userEvent.type(screen.getByLabelText("Mount options"), "rw,nolocks");
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(put).toHaveBeenCalledWith("/api/cluster/storage/mounts/home", {
      local: NFS.local,
      host: "192.168.50.94",
      export: "/volume1/Originals",
      options: "rw,nolocks",
    });
    expect(await screen.findByRole("button", { name: "Remount" })).toBeEnabled();
    expect(screen.getByText(/as an administrator set it/)).toBeInTheDocument();
  });

  it("speaks Arabic", async () => {
    localStorage.setItem("mkt:locale", "ar");
    show(item());
    await waitFor(() =>
      expect(screen.getByRole("button", { name: "إعادة الربط" })).toBeInTheDocument()
    );
    expect(screen.getByText("خريطة المسارات")).toBeInTheDocument();
  });
});
