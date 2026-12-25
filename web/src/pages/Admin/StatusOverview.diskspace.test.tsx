// System health warns when the data disk or the startup disk (where the operating system
// keeps its swap) runs low or full, says why it matters and what to clear, in English and
// Arabic, with a Help entry.
import { describe, expect, it } from "vitest";
import { itemName, itemReason } from "./StatusOverview";
import { lookupMessage, type Locale } from "../../lib/i18n";
import type { Fmt } from "../../components/queue/format";
import type { StatusItem } from "../../lib/systemStatus";
import { SYSTEM_HEALTH_KINDS } from "../../help/registry";
import enHelp from "../../help/content/en/system-health.md?raw";
import arHelp from "../../help/content/ar/system-health.md?raw";

function tFor(locale: Locale) {
  return (key: string, vars?: Record<string, string | number>) => {
    const hit = lookupMessage(locale, key);
    if (hit === undefined) return key;
    return hit.replace(/\{(\w+)\}/g, (m, k) => (vars && k in vars ? String(vars[k]) : m));
  };
}
const fmt = { dur: (s: number) => `${s}s` } as unknown as Fmt;
const n = (v: number) => String(v);
const ARABIC = /[؀-ۿ]/;

const diskItem = (disk: string, code: string): StatusItem => ({
  id: `disk_space:${disk}`,
  group: "services",
  kind: "disk_space",
  name: "server English name",
  status: code === "disk_space_ok" ? "ok" : code.endsWith("_full") ? "down" : "degraded",
  code,
  params: { free_gb: 1.2, total_gb: 926 },
  reason: "server English",
  last_checked: new Date().toISOString(),
  help: "disk_space",
  link: "/settings/storage",
  details: { disk },
});

const CODES: [string, string][] = [
  ["data", "disk_space_ok"],
  ["data", "disk_data_low"],
  ["data", "disk_data_full"],
  ["boot", "disk_boot_low"],
  ["boot", "disk_boot_full"],
  ["data_boot", "disk_data_boot_low"],
  ["data_boot", "disk_data_boot_full"],
];

describe("System health: this machine's disks", () => {
  it("names each disk and says what to clear, in English", () => {
    const en = tFor("en");
    expect(itemName(diskItem("data", "disk_space_ok"), en)).toBe("Data disk");
    expect(itemName(diskItem("boot", "disk_boot_full"), en)).toBe("Startup disk");
    expect(itemName(diskItem("data_boot", "disk_data_boot_low"), en)).toBe("Data and startup disk");
    expect(itemReason(diskItem("data", "disk_space_ok"), en, fmt, n)).toBe(
      "1.2 GB free of 926 GB."
    );
    const boot = itemReason(diskItem("boot", "disk_boot_full"), en, fmt, n);
    expect(boot).toContain("swap");
    expect(boot).toContain("Trash");
    expect(itemReason(diskItem("data", "disk_data_low"), en, fmt, n)).toContain("backups");
  });

  it("is worded in Arabic", () => {
    const ar = tFor("ar");
    for (const [disk, code] of CODES) {
      const name = itemName(diskItem(disk, code), ar);
      expect(name, code).toMatch(ARABIC);
      const s = itemReason(diskItem(disk, code), ar, fmt, n);
      expect(s, code).toMatch(ARABIC);
      expect(s, code).toContain("926");
      expect(s, code).not.toMatch(/server English|free of|Trash/);
    }
  });

  it("has its Help entry in both languages", () => {
    expect(SYSTEM_HEALTH_KINDS).toContain("disk_space");
    expect(enHelp).toContain("{#item-disk-space}");
    expect(arHelp).toContain("{#item-disk-space}");
  });
});
