// The review guide covers everything a reviewer can be shown: every code a check can give
// (the store's checks, the package reader, the manifest validator, the import audit, the
// signature check, the isolated runner and the flow check) and every reason a version waits
// for a person, each with a label, a meaning, what to check and the usual outcome, in English
// and Arabic. A new code or reason without an entry fails here.
import { readFileSync, readdirSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";
import { FLOW_CODES } from "../../tools/plugin-sdk/js/src/flow";
import { hasLink, splitLinks } from "../checks/links";
import { CHECK_IDS, CHECKS, CODES, OUTCOMES, REASONS, REJECTIONS, codeGuide, rejectionGuide, whyItems } from "../console/src/admin/guide";
import { checkGuidance, reasonGuidance } from "../console/src/guidance";

const root = join(__dirname, "..", "..");
const read = (p: string) => readFileSync(join(root, p), "utf8");
const all = (text: string, re: RegExp) => [...text.matchAll(re)].map((m) => m[1]!);
const dir = (p: string, ext: RegExp) =>
  readdirSync(join(root, p))
    .filter((f) => ext.test(f))
    .map((f) => read(join(p, f)))
    .join("\n");

/** Every code the server can put in a check, read from the code that gives it. */
function emittedCodes(): Set<string> {
  const checks = read("store/web/checks.ts");
  const runner = dir("store/check-runner", /\.(py|sh)$/);
  const verify = read("store/signing/verify.ts");
  const codes = [
    ...all(checks, /code: "([a-z_0-9]+)"/g),
    // the package reader (C1) and the manifest validator (C3)
    ...all(dir("plugind/crates/storewasm/src", /\.rs$/), /"(package_[a-z_0-9]+|plugin_trusted_field|bad_input)"/g),
    ...all(read("plugind/crates/pluginmanifest/src/lib.rs"), /"(manifest_[a-z_0-9]+)"/g),
    // the import audit (C4)
    ...all(read("plugind/crates/audit/src/lib.rs"), /"(plugin_[a-z_0-9]+)"/g),
    // the isolated runner (C7, C8, C10)
    ...all(runner, /"code":\s*"([a-z_0-9]+)"/g),
    ...all(runner, /\\"code\\":\\"([a-z_0-9]+)\\"/g),
    ...all(runner, /answer\("(?:pass|warn|skip|block)",\s*"([a-z_0-9]+)"/g),
    ...all(runner, /code = "([a-z_0-9]+)" if/g),
    ...all(runner, /else "([a-z_0-9]+)"/g),
    ...["trap", "timeout", "memory"].map((o) => `plugin_${o}`),
    // the flow check (C12)
    ...Object.values(FLOW_CODES),
  ];
  // the signature check (C2): the codes a package's verification throws
  for (const c of ["plugin_signature_invalid", "developer_key_mismatch", "key_use_mismatch"]) {
    expect(verify, `${c} is a signing code`).toContain(`"${c}"`);
    codes.push(c);
  }
  expect(runner, "the sandbox names its outcomes as plugin_<outcome>").toContain('f"plugin_{r.get(\'outcome\')}"');
  return new Set(codes.filter(Boolean));
}

/** Every reason a version can wait for a person. */
function emittedReasons(): Set<string> {
  const src = read("store/web/checks.ts");
  const reasons = all(src, /reasons\.(?:push|add)\("([a-z_0-9]+)"\)/g);
  expect(src, "a flagged check is flagged_<its id>").toContain("reasons.push(`flagged_${c.id.toLowerCase()}`)");
  return new Set([...reasons, ...CHECK_IDS.map((id) => `flagged_${id.toLowerCase()}`)]);
}

const arabic = /[\u0600-\u06FF]/;
function complete(where: string, g: { label: object; meaning: object; check: object; outcome: object }) {
  for (const field of ["label", "meaning", "check", "outcome"] as const) {
    const v = g[field] as { en?: string; ar?: string };
    expect(v.en?.trim(), `${where}: ${field} in English`).toBeTruthy();
    expect(v.ar?.trim(), `${where}: ${field} in Arabic`).toBeTruthy();
    expect(arabic.test(v.ar ?? ""), `${where}: ${field} in Arabic is Arabic`).toBe(true);
  }
}

describe("the review guide", () => {
  it("has every code a check can give, in both languages", () => {
    const codes = emittedCodes();
    // the scan finds the sources (a moved file fails here, not silently)
    for (const c of ["strings_link", "manifest_invalid", "package_bad_path", "plugin_forbidden_import", "rebuild_differs", "flow_cycle", "malware"])
      expect(codes.has(c), `the scan finds ${c}`).toBe(true);
    const missing = [...codes].filter((c) => !Object.hasOwn(CODES, c));
    expect(missing, "codes with no entry in console/src/admin/guide.ts").toEqual([]);
    // and no entry for a code nothing gives any more
    expect(Object.keys(CODES).filter((c) => !codes.has(c)), "entries for codes nothing gives").toEqual([]);
    for (const [code, g] of Object.entries(CODES)) {
      complete(code, g);
      expect(CHECK_IDS, `${code}'s check`).toContain(g.id);
    }
  });

  it("has every reason a version can wait for a person, in both languages", () => {
    const missing = [...emittedReasons()].filter((r) => !Object.hasOwn(REASONS, r));
    expect(missing, "reasons with no entry in console/src/admin/guide.ts").toEqual([]);
    for (const [r, g] of Object.entries(REASONS)) complete(r, g);
  });

  it("tells the developer, for every code, what they can do and what its detail shows, in both languages", () => {
    for (const [code, g] of Object.entries(CODES)) {
      expect(g.todo.en.trim(), `${code}: todo in English`).toBeTruthy();
      expect(arabic.test(g.todo.ar), `${code}: todo in Arabic is Arabic`).toBe(true);
      if (g.evidence) expect(arabic.test(g.evidence.ar) && !!g.evidence.en.trim(), `${code}: evidence in both`).toBe(true);
      // and the portal reads it from here
      expect(checkGuidance(code, "ar")?.todo).toBe(g.todo.ar);
    }
  });

  it("has every reason a reviewer can reject for, with what the developer can do, in both languages", () => {
    const list = /REJECT_REASONS = \[([^\]]+)\]/.exec(read("store/web/review.ts"))![1]!;
    const rejects = all(list, /"([a-z_]+)"/g);
    expect(rejects.length, "the scan finds REJECT_REASONS").toBeGreaterThan(5);
    expect(rejects.filter((r) => !Object.hasOwn(REJECTIONS, r)), "rejection reasons with no entry").toEqual([]);
    expect(Object.keys(REJECTIONS).filter((r) => !rejects.includes(r)), "entries for reasons nothing gives").toEqual([]);
    for (const [r, g] of Object.entries(REJECTIONS))
      for (const f of ["label", "meaning", "todo"] as const) {
        expect(g[f].en.trim(), `${r}: ${f} in English`).toBeTruthy();
        expect(arabic.test(g[f].ar), `${r}: ${f} in Arabic is Arabic`).toBe(true);
      }
    // a version a check stopped carries the check's code as its reason
    expect(reasonGuidance("maktaba_upper_bound", "en")?.label).toBe(CODES.maktaba_upper_bound!.label.en);
  });

  it("has every decision the store makes on its own, in both languages", () => {
    // a decision written without a reviewer: web/supersede.ts's
    const decisions = all(read("store/web/supersede.ts"), /decision = '([a-z_]+)'/g);
    expect(decisions, "the scan finds supersede's decision").toContain("superseded");
    expect(decisions.filter((d) => !Object.hasOwn(OUTCOMES, d)), "decisions with no entry").toEqual([]);
    // and the statuses a submission can have: each new one past the reviewer's is one of these
    const sql = readdirSync(join(root, "store/migrations/catalog")).sort().map((f) => read(join("store/migrations/catalog", f))).join("\n");
    const statuses = all([...sql.matchAll(/status IN \(([^)]+)\)\),/g)].at(-1)![1]!, /'([a-z_]+)'/g);
    const known = ["uploading", "checking", "in_review", "asked", "approved", "rejected", "withdrawn"];
    expect(statuses.filter((x) => !known.includes(x) && !Object.hasOwn(OUTCOMES, x)), "statuses with no guide entry").toEqual([]);
    for (const [k, g] of Object.entries(OUTCOMES)) complete(k, g);
  });

  it("looks codes and reasons up as data: a name from Object.prototype has no entry", () => {
    for (const k of ["constructor", "__proto__", "toString", "hasOwnProperty"]) {
      expect(codeGuide(k), k).toBeUndefined();
      expect(rejectionGuide(k), k).toBeUndefined();
      expect(checkGuidance(k, "en"), k).toBeNull();
      expect(reasonGuidance(k, "ar"), k).toBeNull();
    }
  });

  it("names and explains every check", () => {
    for (const id of CHECK_IDS) {
      for (const f of ["name", "what"] as const) {
        expect(CHECKS[id][f].en, `${id} ${f}`).toBeTruthy();
        expect(arabic.test(CHECKS[id][f].ar), `${id} ${f} in Arabic`).toBe(true);
      }
    }
  });

  it("says a credit link in Maktaba's own plugins is expected and adds no reason for its release", () => {
    expect(CODES.strings_link!.check.en).toMatch(/Maktaba's own/);
    expect(CODES.strings_link!.check.en).toMatch(/adds no review reason/);
    expect(CODES.strings_link!.check.ar).toMatch(/مكتبة نفسها/);
    // and the server agrees: a release's strings_link is no reason
    expect(read("store/web/checks.ts")).toContain('(release && c.code === "strings_link")');
  });

  it("a warning stands in for its flagged_cX reason, each once", () => {
    const items = whyItems(["first_version", "flagged_c6", "flagged_c6"], ["C6:strings_link", "C6:strings_link"]);
    expect(items.map((i) => `${i.kind}:${i.key}`)).toEqual(["reason:first_version", "code:strings_link"]);
    expect(items[1]!.check).toBe("C6");
    expect(items[1]!.guide?.label.en).toBe("Text contains a link");
    // a reason the guide does not know is kept, as itself
    expect(whyItems(["something_new"], []).map((i) => [i.key, i.guide])).toEqual([["something_new", undefined]]);
  });
});

describe("C6's link rule", () => {
  it("flags and marks a credit's domain, an address and an email, in both languages", () => {
    expect(hasLink("Quran text: Tanzil Project (tanzil.net)")).toBe(true);
    expect(hasLink("نص القرآن: مشروع تنزيل (tanzil.net)")).toBe(true);
    expect(hasLink("Thumbnails for every video")).toBe(false);
    expect(splitLinks("Quran text: Tanzil Project (tanzil.net)")).toEqual([
      { text: "Quran text: Tanzil Project (", link: false },
      { text: "tanzil.net", link: true },
      { text: ")", link: false },
    ]);
    expect(splitLinks("see https://example.com/docs, or mail a@b.io").filter((p) => p.link).map((p) => p.text)).toEqual([
      "https://example.com/docs,",
      "a@b.io",
    ]);
  });
});
