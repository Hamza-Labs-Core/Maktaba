// Story 62.04: the plugin screens' words are in English and Arabic, the Arabic its own, and
// every counted sentence has Arabic's six plural forms.
import { describe, expect, it } from "vitest";
import en from "./en.json";
import ar from "./ar.json";

const E = en as Record<string, string>;
const A = ar as Record<string, string>;
const ours = Object.keys(E).filter(
  (k) => k.startsWith("pluginScreen.") || /^plugins\.error\.plugin_/.test(k)
);
const FORMS = ["zero", "one", "two", "few", "many", "other"];

describe("plugin screen strings", () => {
  it("are in both languages, the Arabic not the English", () => {
    expect(ours.length).toBeGreaterThan(50);
    for (const k of ours) {
      expect(A[k], k).toBeTruthy();
      if (/[a-z]{3}/i.test(E[k]!.replace(/\{\w+\}/g, ""))) expect(A[k], k).not.toBe(E[k]);
    }
  });
  it("count in six forms", () => {
    const bases = new Set(
      ours.filter((k) => k.endsWith(".other")).map((k) => k.slice(0, -".other".length))
    );
    expect(bases.size).toBeGreaterThanOrEqual(3);
    for (const b of bases) for (const f of FORMS) expect(A[`${b}.${f}`], `${b}.${f}`).toBeTruthy();
  });
  it("keep their placeholders", () => {
    for (const k of ours) {
      const names = (s: string) => [...s.matchAll(/\{(\w+)\}/g)].map((m) => m[1]).sort();
      if (/\.(zero|one|two)$/.test(k)) continue;
      expect(names(A[k]!), k).toEqual(names(E[k]!));
    }
  });
});
