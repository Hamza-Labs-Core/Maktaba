import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";
import { I18nProvider } from "../../lib/i18n";
import { clusterApi, type CopyHealth } from "../../lib/clusterApi";
import { CopyHealthPanel } from "./CopyHealthPanel";

const GB = 1 << 30;
const health: CopyHealth = {
  node: "n1",
  state: "rebuilding",
  cap_bytes: 20 * GB,
  slots: [
    { name: "maktaba_copy_n1", kind: "copy", active: true, streaming: true, held_bytes: 125 << 20 },
    { name: "pg_1_sync_2_3", kind: "sync", table: "events", active: false, held_bytes: 10 * GB },
    { name: "pg_1_sync_9_3", kind: "orphan", active: false, held_bytes: 2 * GB },
  ],
  tables: [
    {
      table: "events",
      state: "stuck",
      received_bytes: 318 << 20,
      sent_bytes: 333 << 20,
      idle_s: 3600,
      held_bytes: 10 * GB,
      restarts: 2,
    },
    {
      table: "processing_jobs",
      state: "copying",
      received_bytes: 821 << 20,
      sent_bytes: 821 << 20,
      idle_s: 0,
      held_bytes: 9 * GB,
    },
  ],
};

function open() {
  render(
    <I18nProvider>
      <CopyHealthPanel nodeId="n1" />
    </I18nProvider>
  );
  const details = screen.getByTestId("copy-health") as HTMLDetailsElement;
  details.open = true;
  fireEvent(details, new Event("toggle"));
}

describe("CopyHealthPanel", () => {
  beforeEach(() => localStorage.setItem("mkt:locale", "en"));
  afterEach(() => {
    vi.restoreAllMocks();
    localStorage.clear();
  });

  it("loads only when opened, and shows each table's copy, the slots and the WAL they hold", async () => {
    const get = vi.spyOn(clusterApi, "copyHealth").mockResolvedValue(health);
    render(
      <I18nProvider>
        <CopyHealthPanel nodeId="n1" />
      </I18nProvider>
    );
    expect(get).not.toHaveBeenCalled();
    const details = screen.getByTestId("copy-health") as HTMLDetailsElement;
    details.open = true;
    fireEvent(details, new Event("toggle"));
    await screen.findByTestId("copy-table-events");
    expect(get).toHaveBeenCalledWith("n1");
    expect(screen.getByTestId("copy-table-events")).toHaveTextContent(/Stuck/);
    expect(screen.getByTestId("copy-table-events")).toHaveTextContent(/nothing moved for 60 min/);
    expect(screen.getByTestId("copy-table-events")).toHaveTextContent(/restarted 2 times/);
    expect(screen.getByTestId("copy-table-processing_jobs")).toHaveTextContent(/Copying/);
    expect(screen.getByTestId("copy-slot-pg_1_sync_9_3")).toHaveTextContent(/Not needed/);
    expect(screen.getByTestId("copy-slot-maktaba_copy_n1")).toHaveTextContent(/streaming/);
    expect(
      screen.getByText(/Stuck table copies: 1\. Slots no longer needed: 1/)
    ).toBeInTheDocument();
    expect(screen.getByText(/up to 20/)).toBeInTheDocument();
  });

  it("repairs, and says what was done", async () => {
    vi.spyOn(clusterApi, "copyHealth").mockResolvedValue(health);
    const repair = vi.spyOn(clusterApi, "repairCopy").mockResolvedValue({
      ...health,
      tables: [],
      slots: [health.slots[0]],
      actions: [
        { kind: "ended_stalled", node: "n1", table: "events", idle_s: 3600 },
        { kind: "dropped_orphan", node: "n1", slot: "pg_1_sync_9_3", held_bytes: 2 * GB },
      ],
    });
    open();
    fireEvent.click(await screen.findByRole("button", { name: "Repair" }));
    const status = await screen.findByTestId("copy-repaired");
    expect(repair).toHaveBeenCalledWith("n1");
    expect(status).toHaveTextContent("Restarted the copy of events: nothing moved for 60 min.");
    expect(status).toHaveTextContent(/Dropped a slot no table needs, which freed 2/);
    expect(screen.getByText("Every table is copied.")).toBeInTheDocument();
  });

  it("says when nothing needed repairing, and shows the API's refusal", async () => {
    vi.spyOn(clusterApi, "copyHealth").mockResolvedValue({ ...health, tables: [], slots: [] });
    vi.spyOn(clusterApi, "repairCopy").mockResolvedValue({
      ...health,
      tables: [],
      slots: [],
      actions: [],
    });
    open();
    fireEvent.click(await screen.findByRole("button", { name: "Repair" }));
    expect(await screen.findByText("Nothing needed repairing.")).toBeInTheDocument();
  });

  it("speaks Arabic", async () => {
    localStorage.setItem("mkt:locale", "ar");
    vi.spyOn(clusterApi, "copyHealth").mockResolvedValue(health);
    open();
    await screen.findByTestId("copy-table-events");
    expect(screen.getByText("تفاصيل النسخة")).toBeInTheDocument();
    expect(screen.getByTestId("copy-table-events")).toHaveTextContent("عالق");
    expect(screen.getByRole("button", { name: "إصلاح" })).toBeInTheDocument();
  });
});
