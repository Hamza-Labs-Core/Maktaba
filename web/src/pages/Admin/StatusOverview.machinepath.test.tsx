// System health's "Way to the home" items (help topic machine-network): one per joined
// machine, named after it, and one for the check itself when the machines' paths cannot be
// read. Both languages.
import { describe, expect, it } from "vitest";
import { itemName } from "./StatusOverview";
import { lookupMessage, type Locale } from "../../lib/i18n";
import type { StatusItem } from "../../lib/systemStatus";

function tFor(locale: Locale) {
  return (key: string, vars?: Record<string, string | number>) => {
    const hit = lookupMessage(locale, key);
    if (hit === undefined) return key;
    return hit.replace(/\{(\w+)\}/g, (m, k) => (vars && k in vars ? String(vars[k]) : m));
  };
}
const ARABIC = /[؀-ۿ]/;

const pathItem = (id: string, name: string): StatusItem => ({
  id,
  group: "services",
  kind: "machine_path",
  name,
  status: "degraded",
  code: "machine_path_indirect",
  reason: "server English",
  last_checked: new Date().toISOString(),
  help: "machine-network",
  link: "/settings/machines",
});

describe("System health: a machine's way to the home", () => {
  it("names the machine, or the check itself, in English", () => {
    const en = tFor("en");
    expect(itemName(pathItem("machine_path:n1", "windows-pc"), en)).toBe(
      "windows-pc's way to the home"
    );
    expect(itemName(pathItem("machine_path", "machines"), en)).toBe("Way to the home");
  });

  it("is worded in Arabic, with the machine's own name kept", () => {
    const ar = tFor("ar");
    const one = itemName(pathItem("machine_path:n1", "windows-pc"), ar);
    expect(one).toMatch(ARABIC);
    expect(one).toContain("windows-pc");
    const check = itemName(pathItem("machine_path", "machines"), ar);
    expect(check).toMatch(ARABIC);
    expect(check).not.toContain("machines");
  });
});
