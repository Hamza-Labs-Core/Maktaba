import { describe, it, expect, vi } from "vitest";
import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { ToastProvider } from "@ds/components/Toast/Toast";
import { QueueSection, SettingsSection } from "./sections";
import { renderAt } from "../../../test/queueHarness";
import { libraryAdminApi, type ManagedLibrary } from "../../../lib/libraryAdminApi";

const lib = (settings: Record<string, unknown>) =>
  ({ id: "l1", name: "Lectures", roots: [], settings }) as unknown as ManagedLibrary;

// Epic 59 story 59.02: a regular scan is said to keep the disks awake; Run now starts the
// library's held work.
describe("library page: quiet hours and disk sleep", () => {
  it("says a sweep keeps the disks awake, and nothing without one", () => {
    const noop = () => undefined;
    const { unmount } = renderAt(
      <ToastProvider>
        <SettingsSection
          lib={lib({ sweep_interval_sec: 21600 })}
          onSaved={noop}
          onEdit={noop}
          onMerge={noop}
          onRemove={noop}
          canMerge
        />
      </ToastProvider>,
      "/admin/libraries/l1"
    );
    expect(screen.getByText("A regular scan keeps the disks of this library awake.")).toBeTruthy();
    unmount();
    renderAt(
      <ToastProvider>
        <SettingsSection
          lib={lib({})}
          onSaved={noop}
          onEdit={noop}
          onMerge={noop}
          onRemove={noop}
          canMerge
        />
      </ToastProvider>,
      "/admin/libraries/l1"
    );
    expect(screen.queryByTestId("sweep-awake")).toBeNull();
  });

  it("sets how often the library looks for new files: that setting alone, shown at once", async () => {
    const update = vi.spyOn(libraryAdminApi, "update").mockResolvedValue(undefined as never);
    const saved = vi.fn();
    const noop = () => undefined;
    renderAt(
      <ToastProvider>
        <SettingsSection
          lib={lib({ language: "ar", sweep_interval_sec: 1800 })}
          onSaved={saved}
          onEdit={noop}
          onMerge={noop}
          onRemove={noop}
          canMerge
        />
      </ToastProvider>,
      "/admin/libraries/l1"
    );
    const select = screen.getByLabelText("Look for new files");
    expect(select).toHaveDisplayValue("Every 30 minutes");
    await userEvent.selectOptions(select, "Every hour");
    expect(update).toHaveBeenCalledWith("l1", {
      settings: { sweep_interval_sec: 3600 },
    });
    expect(saved).toHaveBeenCalledOnce();
    expect(select).toHaveDisplayValue("Every hour");
    update.mockRejectedValueOnce(new Error("no"));
    await userEvent.selectOptions(select, "Once a day");
    expect(select).toHaveDisplayValue("Every 30 minutes");
  });

  it("offers Run now", async () => {
    const run = vi.fn();
    renderAt(
      <QueueSection
        h={null}
        stages={[]}
        activity={undefined}
        failures={null}
        onOffline={() => undefined}
        onRequeue={() => undefined}
        onRunNow={run}
      />,
      "/admin/libraries/l1"
    );
    await userEvent.click(screen.getByRole("button", { name: "Run now" }));
    expect(run).toHaveBeenCalledOnce();
  });
});
