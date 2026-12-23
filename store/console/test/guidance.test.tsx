// Every code the server can put in a submission's report, and every reason a reviewer can
// give, has plain words in both languages: read from the sources that emit them, so a new code
// without words fails here.
import { readFileSync, readdirSync, statSync } from "node:fs";
import { join, resolve } from "node:path";
import { describe, expect, it } from "vitest";
import { CHECK_GUIDANCE, REASON_GUIDANCE, checkGuidance, reasonGuidance } from "../src/guidance";

const ROOT = resolve(__dirname, "../../..");

function files(dir: string, ext: RegExp): string[] {
  const out: string[] = [];
  for (const n of readdirSync(dir)) {
    const p = join(dir, n);
    if (n === "node_modules" || n === "target") continue;
    if (statSync(p).isDirectory()) out.push(...files(p, ext));
    else if (ext.test(n)) out.push(p);
  }
  return out;
}

const read = (ps: string[]) => ps.map((p) => readFileSync(p, "utf8")).join("\n");
const all = (text: string, re: RegExp) => [...text.matchAll(re)].map((m) => m[1]!);

function emitted(): string[] {
  const codes = new Set<string>();
  // the store's own checks
  const web = read(files(join(ROOT, "store/web"), /\.ts$/).concat(files(join(ROOT, "store/checks"), /\.ts$/)));
  for (const c of all(web, /code: "([a-z0-9_]+)"/g)) codes.add(c);
  // the runner's results (shell and Python)
  const runner = read(files(join(ROOT, "store/check-runner"), /\.(sh|py)$/));
  for (const c of all(runner, /\\?"code\\?":\s*\\?"([a-z0-9_]+)/g)) codes.add(c);
  for (const c of all(runner, /"((?:rebuild|runner|plugin)_[a-z0-9_]+|memory_over_80)"/g)) codes.add(c);
  // the package, manifest and component audit the store runs as WebAssembly
  const rust = read(["storewasm", "pluginmanifest", "audit", "core"].flatMap((c) => files(join(ROOT, "plugind/crates", c, "src"), /\.rs$/)));
  for (const c of all(rust, /"((?:package|manifest|plugin)_[a-z0-9_]+)"/g)) codes.add(c);
  // the package's signature
  const sig = readFileSync(join(ROOT, "store/signing/verify.ts"), "utf8");
  for (const c of ["plugin_signature_invalid", "developer_key_mismatch", "key_use_mismatch"]) {
    expect(sig).toContain(`"${c}"`);
    codes.add(c);
  }
  // the flow checks
  const flow = read([join(ROOT, "tools/plugin-sdk/js/src/flow.ts"), join(ROOT, "store/web/flowcheck.ts"), join(ROOT, "store/checks/flow.ts")]);
  for (const c of all(flow, /"(flow_[a-z_]+)"/g)) codes.add(c);
  return [...codes].sort();
}

describe("the plain words for every check code and review reason", () => {
  const codes = emitted();

  it("finds the codes it should", () => {
    expect(codes.length).toBeGreaterThan(40);
    for (const c of ["strings_link", "capability_audit", "maktaba_upper_bound", "rebuild_differs", "flow_cycle", "plugin_trap", "source_unreadable", "malware"])
      expect(codes).toContain(c);
  });

  it.each(["en", "ar"] as const)("every code the server can emit has words in %s", (lang) => {
    const missing = codes.filter((c) => {
      const g = checkGuidance(c, lang);
      return !g || !g.label.trim() || !g.means.trim() || !g.todo.trim();
    });
    expect(missing).toEqual([]);
  });

  it.each(["en", "ar"] as const)("every reason a reviewer can give has words in %s", (lang) => {
    const review = readFileSync(join(ROOT, "store/web/review.ts"), "utf8");
    const list = /REJECT_REASONS = \[([^\]]+)\]/.exec(review)![1]!;
    const reasons = all(list, /"([a-z_]+)"/g);
    expect(reasons.length).toBeGreaterThan(5);
    for (const r of reasons) expect(Object.hasOwn(REASON_GUIDANCE, r), r).toBe(true);
    for (const r of reasons) expect(reasonGuidance(r, lang)?.todo.trim()).toBeTruthy();
  });

  it("each entry has both languages, and the Arabic is Arabic", () => {
    for (const [k, e] of [...Object.entries(CHECK_GUIDANCE), ...Object.entries(REASON_GUIDANCE)]) {
      expect(!!e.en.evidence, k).toBe(!!e.ar.evidence);
      for (const f of ["label", "means", "todo"] as const) {
        expect(e.en[f].trim(), `${k}.${f}`).not.toBe("");
        expect(e.ar[f], `${k}.${f}`).toMatch(/[\u0600-\u06FF]/);
      }
    }
  });

  it("looks a code up as data: a name from Object.prototype has no words", () => {
    expect(checkGuidance("constructor", "en")).toBeNull();
    expect(checkGuidance("__proto__", "en")).toBeNull();
    expect(reasonGuidance("toString", "ar")).toBeNull();
    // a code with no entry of its own takes its family's
    expect(checkGuidance("manifest_bad_stage", "en")).toEqual(CHECK_GUIDANCE.manifest!.en);
  });
});
