// The automated checks (story 54.16 §1): the `store-checks` queue's consumer. The static
// checks run here, in the Worker, with the home's own rules compiled to WebAssembly (the
// package reader, the manifest validator and the host's import audit: crates/storewasm and
// crates/audit); the sandbox run (C8), the ClamAV scan (C7's other half) and the
// reproducible build (C10) run in the isolated runner (54.16 §1: the CI fallback,
// store-check-runner.yml), which posts its report back on a single-use URL. Then the version
// goes to a person (§2) or is approved automatically and countersigned `automated`.
import CAPS from "../checks/capabilities.json";
import { hasLink } from "../checks/links";
import RULES from "../checks/rules.json";
import { parseJSON } from "../signing/canonical";
import { Root, emptyState } from "../signing/verify";
import committedRoot from "../../shared/plugins/plugins-root.json";
import { sha256hex, token } from "./crypto";
import { type Env, iso, now } from "./env";
import { type Prefix, firstPartyId, prefixCovers } from "./developers";
import { sendMail } from "./mail";
import { supersede } from "./supersede";
import { countersign } from "./publish";
import { PackageRefused, extract, inspect, type Inspected } from "./wasm";
import { type C12, checkFlowAtVerification } from "./flowcheck";
import { type Work, workOf } from "../checks/work";
import { graphJson, type Graph } from "../../tools/plugin-sdk/js/src/flow";

export type Result = "pass" | "warn" | "block" | "skip" | "pending";

export interface Check {
  id: string;
  result: Result;
  code?: string;
  detail?: string;
  /** C12: the refusal in Arabic too, and the cycle path or the bad edge */
  detail_ar?: string;
  path?: string[];
  /** C6 strings_link: each flagged text, in both languages, for the reviewer to read */
  strings?: LinkedString[];
}

export interface LinkedString {
  key: string;
  en: string;
  ar: string;
}

/** The texts C6 flags for a link, an email or a phone number: each key once, in both languages. */
export function linkedStrings(strings: Record<string, unknown>): LinkedString[] {
  const en = (strings.en ?? {}) as Record<string, unknown>;
  const ar = (strings.ar ?? {}) as Record<string, unknown>;
  const text = (v: unknown) => (typeof v === "string" ? v : "");
  const keys = [...new Set([...Object.keys(en), ...Object.keys(ar)])].filter((k) => hasLink(text(en[k])) || hasLink(text(ar[k])));
  return keys.slice(0, 10).map((key) => ({ key, en: text(en[key]), ar: text(ar[key]) }));
}

export interface Report {
  submission: string;
  plugin: string;
  version: string;
  started: string;
  finished?: string;
  checks: Check[];
  /** Why a person reviews it (§2); empty when it is approved automatically. */
  route_reasons: string[];
  rating: number;
  capabilities: { required: string[]; optional: string[] };
  /** What its work starts from, what it gives and its kind (54.54), the listing's tag. */
  work?: Work;
  diff?: { new_capabilities: string[]; new_panels: string[]; new_stages: string[]; size_ratio: number; trusted_changed?: boolean };
  /** One of Maktaba's own native packages (54.45 §2): the home holds it to its own server. */
  native?: boolean;
  imports: string[];
  runner?: RunnerReport;
  /** C12: the flow this version is checked in (54.16 §1) */
  flow?: FlowSummary;
}

export interface FlowSummary {
  /** the flow's id and version, or the plugin's own for a plugin alone (a flow of one) */
  id: string;
  version: string;
  members: string[];
  events: string[];
  subscriptions: string[];
  graph: Graph;
  findings: C12["findings"];
  /** the flow submission it came in, if any */
  group?: string;
}

/** What the isolated runner posts (store/check-runner/run.sh). */
export interface RunnerReport {
  c7: { result: Result; detail?: string };
  c8: { result: Result; code?: string; detail?: string; peak_memory_mb?: number; calls?: Record<string, number>; generated_only?: boolean };
  /** `toolchain`: the Rust release it was rebuilt with (`rustc 1.2.3 (…)`), for the developer */
  c10: { result: Result; code?: string; reproducible?: boolean; detail?: string; toolchain?: string };
}

/**
 * How long a submission may stay `checking` (54.16 §1): the report is due within 30 minutes
 * (N11), and the runner's own limits (store-check-runner.yml's jobs, 37 minutes together; the
 * container's 20) end before this does.
 */
export const CHECKS_TIMEOUT_MIN = 45;
/** How long an upload may stay unfinished: its URLs work for an hour. */
export const UPLOAD_TIMEOUT_MIN = 120;
/** Blocks that are the store's fault, not the package's: the same version may be sent again. */
const STORE_FAULTS = ["runner_failed", "runner_timeout"];

interface Cap {
  name: string;
  risk: string;
  interface: string;
  param: string;
}
const capList = (CAPS as { capabilities: Cap[] }).capabilities;
const capOf = (name: string): Cap | undefined => capList.find((c) => c.name === name.split(":", 1)[0]);

const RESERVED = [/maktaba/i, /مكتبة/, /\bofficial\b/i];
/** Arabic letters without their diacritics (a reserved word written with tashkeel is still it). */
const plainArabic = (s: string) => s.replace(/[ً-ٰٟـ]/g, "");

/** The rating (54.08 §2), the same function as the home's (shared/plugins/testdata/ratings.json). */
export function rating(capabilities: string[], level: string): number {
  let r = 6;
  for (const name of new Set(capabilities)) {
    const c = capOf(name);
    if (!c) continue;
    if (c.risk === "medium") r--;
    if (c.risk === "high") r -= 2;
    if (name.startsWith("plugin-data.read:")) r--;
  }
  if (level !== "store" && level !== "automated" && level !== "reviewed") r--;
  return Math.max(r, 1);
}

/** C6 on the plugin's own strings: every key in both languages; nothing to fetch; no reserved word in the name. */
export function stringChecks(strings: Record<string, unknown>, nameKey: string): Check {
  const en = (strings.en ?? {}) as Record<string, unknown>;
  const ar = (strings.ar ?? {}) as Record<string, unknown>;
  const missing = [...Object.keys(en).filter((k) => !(k in ar)), ...Object.keys(ar).filter((k) => !(k in en))];
  if (missing.length) return { id: "C6", result: "block", code: "strings_missing", detail: missing.slice(0, 10).join(", ") };
  const names = [String(en[nameKey] ?? ""), plainArabic(String(ar[nameKey] ?? ""))];
  if (names.some((n) => RESERVED.some((re) => re.test(n))))
    return { id: "C6", result: "block", code: "name_reserved", detail: names.join(" / ") };
  const linky = Object.entries({ ...en, ...Object.fromEntries(Object.entries(ar).map(([k, v]) => [`ar:${k}`, v])) }).filter(
    ([, v]) => typeof v === "string" && hasLink(v),
  );
  if (linky.length)
    return {
      id: "C6",
      result: "warn",
      code: "strings_link",
      detail: linky
        .map(([k]) => k)
        .slice(0, 10)
        .join(", "),
      strings: linkedStrings(strings),
    };
  return { id: "C6", result: "pass" };
}

/** C7's static rules on the component's bytes. */
export function malwareRules(wasm: Uint8Array): Check {
  const text = new TextDecoder("latin1").decode(wasm).toLowerCase();
  for (const r of (RULES as { rules: { id: string; patterns: string[]; all: boolean }[] }).rules) {
    const hits = r.patterns.filter((p) => text.includes(p.toLowerCase()));
    if (r.all ? hits.length === r.patterns.length : hits.length > 0) return { id: "C7", result: "block", code: "malware", detail: r.id };
  }
  return { id: "C7", result: "pass", detail: "static rules; ClamAV in the isolated runner" };
}

interface Manifest {
  id: string;
  version: string;
  maktaba: string;
  capabilities: { required: string[]; optional: string[] };
  panel?: { name?: string; id?: string }[];
  stage?: { name: string }[];
  trusted?: Record<string, unknown>;
  strings: { name: string; summary: string };
}

interface Sub {
  id: string;
  plugin: string;
  version: string;
  uploaded_by: string;
  status: string;
  route: string;
  route_reasons: string;
  report_key: string;
  package_key: string;
  source_key: string;
  package_sha256: string;
  package_size: number;
  flow_submission: string | null;
  flow_sha256: string;
  flow_state: string;
  runner_state?: string;
  /** 'session', or 'release': Maktaba's release workflow (releases.ts, 54.45 §2) */
  channel: string;
}

async function saveReport(env: Env, r: Report): Promise<string> {
  const key = `reports/${r.submission}.json`;
  await env.PRIVATE.put(key, JSON.stringify(r));
  return key;
}

/**
 * A decided submission whose checks are delivered again: the decision stands, and an automatic
 * approval's last steps (its flow's record, the catalog) are done once more.
 */
async function resume(env: Env, s: Sub): Promise<Report> {
  const r = JSON.parse((await (await env.PRIVATE.get(s.report_key))?.text()) ?? "null") as Report;
  if (s.status !== "approved" || s.route !== "auto") return r;
  if (s.flow_submission) await flowGate(env, s, r);
  await env.CATALOG_WRITER.get(env.CATALOG_WRITER.idFromName("main")).regenerate();
  return r;
}

/** The static checks (C1-C7's static half, C9, C11), then the isolated runner or the route. */
export async function runChecks(env: Env, submissionId: string): Promise<Report> {
  const s = await env.DB_CATALOG.prepare("SELECT * FROM submissions WHERE id = ?").bind(submissionId).first<Sub>();
  if (!s) throw new Error(`no submission ${submissionId}`);
  // the queue delivered it after the sweep had ended it (expireChecks)
  if (s.runner_state === "timed_out") throw new Error(`the checks of ${submissionId} timed out`);
  // decided already: the queue delivered it again, since what follows a decision failed
  if (s.status !== "uploading" && s.status !== "checking") return resume(env, s);
  // its own checks are done and it waits for its flow: only the flow is looked at again
  if (s.status === "checking" && s.flow_state === "waiting") {
    const saved = await env.PRIVATE.get(s.report_key);
    if (saved) return flowGate(env, s, JSON.parse(await saved.text()) as Report);
  }
  const report: Report = {
    submission: s.id,
    plugin: s.plugin,
    version: s.version,
    started: iso(now()),
    checks: [],
    route_reasons: [],
    rating: 0,
    capabilities: { required: [], optional: [] },
    imports: [],
  };
  const block = async (c: Check) => {
    report.checks.push(c);
    return finish(env, s, report);
  };
  const obj = await env.PRIVATE.get(s.package_key);
  if (!obj) return block({ id: "C1", result: "block", code: "package_missing" });
  const pkg = new Uint8Array(await obj.arrayBuffer());
  // an upload URL outlives the upload: what is checked is the package that was submitted, and
  // countersign holds the package it signs to the same digest
  if ((await sha256hex(pkg)) !== s.package_sha256) return block({ id: "C1", result: "block", code: "package_changed" });
  let i: Inspected;
  try {
    i = await inspect(pkg);
  } catch (e) {
    if (e instanceof PackageRefused) {
      // a manifest refusal is C3's, any other C1's
      return block({ id: e.code.startsWith("manifest_") ? "C3" : "C1", result: "block", code: e.code, detail: e.detail });
    }
    throw e;
  }
  report.checks.push({ id: "C1", result: "pass" });
  const m = JSON.parse(i.manifest) as Manifest;
  report.capabilities = m.capabilities;
  report.work = workOf(m as unknown as Record<string, unknown>);
  report.imports = i.imports;
  if (i.native) report.native = true;

  // C2: the developer's signature, by a key registered for this account and active, and the
  // id under a verified prefix of the account
  if (m.id !== s.plugin || m.version !== s.version)
    return block({ id: "C3", result: "block", code: "package_mismatch", detail: `${m.id} ${m.version}` });
  if (!i.developer_sig) return block({ id: "C2", result: "block", code: "developer_sig_missing" });
  const dev = parseJSON(i.developer_sig) as { key_id?: string };
  const key = await env.DB_CATALOG.prepare(
    "SELECT public_key FROM developer_keys WHERE id = ? AND account = ? AND revoked_at IS NULL AND suspended_at IS NULL",
  )
    .bind(String(dev.key_id ?? ""), s.uploaded_by)
    .first<{ public_key: string }>();
  if (!key) return block({ id: "C2", result: "block", code: "developer_key_inactive", detail: String(dev.key_id ?? "") });
  // the store's own keys, read outside the package's checks: when they are missing or lapsed
  // that is the store's fault, and a version blocked for it could never be submitted again.
  // The checks throw instead, and run again (the queue's retries, then requeueStalled)
  const storeKeys = await env.BUCKET.get("store-keys.json");
  if (!storeKeys) throw new Error("store-keys.json is not in the bucket");
  const keys = await (
    await Root.parse(env.PLUGINS_ROOT ?? JSON.stringify(committedRoot))
  ).verifyStoreKeys(await storeKeys.text(), emptyState(), now());
  try {
    const { capabilitiesSHA256 } = await import("../signing/sig");
    await keys.verifyPackage({
      filesJSON: i.files_json,
      developerSig: i.developer_sig,
      pluginId: m.id,
      version: m.version,
      capabilitiesSHA256: await capabilitiesSHA256(m.capabilities),
    });
  } catch (e) {
    return block({
      id: "C2",
      result: "block",
      code: (e as { code?: string }).code ?? "plugin_signature_invalid",
      detail: (e as Error).message,
    });
  }
  const prefix = await env.DB_CATALOG.prepare(
    "SELECT prefix, kind FROM developer_prefixes WHERE account = ? AND verified_at IS NOT NULL AND lapsed_at IS NULL",
  )
    .bind(s.uploaded_by)
    .all<Prefix>();
  if (!prefixCovers(m.id, prefix.results)) return block({ id: "C2", result: "block", code: "prefix_unverified" });
  // a native package is Maktaba's own (read in the trusted mode, 54.45 §2): only the
  // Maktaba publisher's (prefixCovers above), and nothing else is native
  if (i.native && !firstPartyId(m.id)) return block({ id: "C2", result: "block", code: "prefix_unverified" });
  report.checks.push({ id: "C2", result: "pass", detail: String(dev.key_id) });

  // C3: the manifest (the home's validator, in inspect) and an upper bound on maktaba (a
  // Maktaba plugin's exact "=<server version>" is one: it runs on that server alone)
  const bounded = /</.test(m.maktaba) || (i.native && /^=\d+\.\d+\.\d+$/.test(m.maktaba));
  if (!bounded) return block({ id: "C3", result: "block", code: "maktaba_upper_bound", detail: m.maktaba });
  const flagged = await env.DB_CATALOG.prepare("SELECT word FROM flagged_words").all<{ word: string }>();
  const squat = flagged.results.filter((w) => m.id.toLowerCase().includes(w.word.toLowerCase()));
  report.checks.push(
    squat.length
      ? { id: "C3", result: "warn", code: "id_flagged", detail: squat.map((w) => w.word).join(", ") }
      : { id: "C3", result: "pass" },
  );

  // C4: the host's import audit
  if (i.audit) return block({ id: "C4", result: "block", code: i.audit.code, detail: i.audit.detail });
  report.checks.push({ id: "C4", result: "pass" });

  // C5: declared but not imported; medium capabilities without a stated reason (a native
  // package has no component to import from: its trusted rights are its manifest's, which the
  // home holds to its own server's, 54.45 §3)
  const declared = [...m.capabilities.required, ...m.capabilities.optional];
  if (i.native) {
    report.checks.push({ id: "C5", result: "skip", detail: "a native Maktaba plugin: no component; the home checks it against its own server" });
  }
  const imported = new Set(i.imports.map((n) => n.replace(/^maktaba:plugin\//, "").split("@")[0]));
  const unused = declared.filter((c) => {
    const cap = capOf(c);
    return cap && !imported.has(cap.interface) && !(cap.name === "library.read" && imported.has("media"));
  });
  const ver = await env.DB_CATALOG.prepare("SELECT notes_en FROM versions WHERE plugin = ? AND version = ?")
    .bind(s.plugin, s.version)
    .first<{ notes_en: string }>();
  const unexplained = declared.filter((c) => capOf(c)?.risk !== "low" && !(ver?.notes_en ?? "").includes(c.split(":", 1)[0] ?? c));
  const c5: string[] = [];
  if (unused.length) c5.push(`declared, not imported: ${unused.join(", ")}`);
  if (unexplained.length) c5.push(`no reason given: ${unexplained.join(", ")}`);
  if (!i.native)
    report.checks.push(
      c5.length ? { id: "C5", result: "warn", code: "capability_audit", detail: c5.join("; ") } : { id: "C5", result: "pass" },
    );

  // C6: strings
  const c6 = stringChecks(i.strings, m.strings.name);
  if (c6.result === "block") return block(c6);
  report.checks.push(c6);

  // C7 (static rules here; ClamAV in the runner): the component's bytes, or a native
  // package's wheel
  const wasmBytes = i.native ? await nativeWheel(pkg, i) : await componentBytes(pkg);
  const c7 = malwareRules(wasmBytes);
  if (c7.result === "block") return block(c7);
  report.checks.push(c7);

  // C9: the diff against the newest approved version
  const prev = await env.DB_CATALOG.prepare(
    "SELECT manifest, size FROM versions WHERE plugin = ? AND status = 'approved' ORDER BY released DESC LIMIT 1",
  )
    .bind(s.plugin)
    .first<{ manifest: string; size: number }>();
  if (prev) {
    const pm = JSON.parse(prev.manifest) as Manifest;
    const pDeclared = [...pm.capabilities.required, ...pm.capabilities.optional];
    report.diff = {
      new_capabilities: declared.filter((c) => !pDeclared.includes(c)),
      new_panels: (m.panel ?? []).map((p) => p.id ?? p.name ?? "").filter((n) => !(pm.panel ?? []).some((q) => (q.id ?? q.name) === n)),
      new_stages: (m.stage ?? []).map((x) => x.name).filter((n) => !(pm.stage ?? []).some((q) => q.name === n)),
      size_ratio: prev.size ? Math.round((s.package_size / prev.size) * 100) / 100 : 1,
      // both manifests are the validator's normalised text, so equal tables are equal text
      ...(JSON.stringify(m.trusted ?? null) !== JSON.stringify(pm.trusted ?? null) ? { trusted_changed: true } : {}),
    };
    const flags = [
      ...(report.diff.new_stages.length ? [`new exports: ${report.diff.new_stages.join(", ")}`] : []),
      ...(report.diff.size_ratio > 3 ? [`size ×${report.diff.size_ratio}`] : []),
    ];
    report.checks.push(flags.length ? { id: "C9", result: "warn", code: "diff", detail: flags.join("; ") } : { id: "C9", result: "pass" });
  } else {
    report.checks.push({ id: "C9", result: "skip", detail: "a first version" });
  }
  report.rating = rating(declared, "automated");
  report.checks.push({ id: "C11", result: "pass", detail: `rating ${report.rating}` });

  // C12's input: the flow.toml the package carries (byte-identical in every member; the
  // signatures cover it, as every file in files.json). The check runs once the flow's
  // members have all passed C1 to C11 (finish).
  const flowFile = i.files.find((f) => f.path === "flow.toml");
  if (s.flow_submission && !flowFile)
    return block({ id: "C12", result: "block", code: "flow_invalid", detail: "a flow submission's package carries no flow.toml" });
  if (flowFile) {
    s.flow_sha256 = flowFile.sha256;
    await env.DB_CATALOG.prepare("UPDATE submissions SET flow_sha256 = ? WHERE id = ?").bind(flowFile.sha256, s.id).run();
  }

  // a native package runs nothing here: the isolated runner runs components (C8, C10). A
  // person reviews it unless it is a plain update from a release (fromRelease), and the home
  // trusts it only against its own server (54.45 §3)
  if (i.native) {
    report.checks.push(
      { id: "C8", result: "skip", detail: "a native Maktaba plugin: no component to run" },
      { id: "C10", result: "skip", detail: "a native Maktaba plugin" },
    );
    await env.DB_CATALOG.prepare("UPDATE submissions SET runner_state = 'skipped' WHERE id = ?").bind(s.id).run();
    return finish(env, s, report);
  }

  // the isolated runner: C7 (ClamAV), C8 and C10
  if (env.RUNNER === "containers" && env.CHECK_RUNNER) {
    report.checks.push({ id: "C8", result: "pending" }, { id: "C10", result: "pending" });
    await env.DB_CATALOG.prepare("UPDATE submissions SET runner_state = 'dispatched', report_key = ? WHERE id = ?")
      .bind(await saveReport(env, report), s.id)
      .run();
    let runner: RunnerReport;
    try {
      runner = await env.CHECK_RUNNER.get(env.CHECK_RUNNER.idFromName(s.id)).run(s.package_key, s.source_key);
    } catch (e) {
      // as the CI fallback's post step: the runner failed, so C8 blocks and a person sees why
      runner = {
        c7: { result: "skip", detail: "the runner failed" },
        c8: { result: "block", code: "runner_failed", detail: `the isolated runner did not finish: ${(e as Error).message}`.slice(0, 500) },
        c10: { result: "skip" },
      };
    }
    return acceptRunnerReport(env, s, runner);
  }
  if (env.RUNNER === "github" && env.RUNNER_DISPATCH_TOKEN) {
    await dispatchRunner(env, s);
    report.checks.push({ id: "C8", result: "pending" }, { id: "C10", result: "pending" });
    await env.DB_CATALOG.prepare("UPDATE submissions SET runner_state = 'dispatched', report_key = ? WHERE id = ?")
      .bind(await saveReport(env, report), s.id)
      .run();
    return report;
  }
  report.checks.push(
    { id: "C8", result: "skip", detail: "no isolated runner is configured: a person reviews" },
    { id: "C10", result: "skip", detail: "no isolated runner is configured" },
  );
  await env.DB_CATALOG.prepare("UPDATE submissions SET runner_state = 'skipped' WHERE id = ?").bind(s.id).run();
  return finish(env, s, report);
}

/** A native package's one wheel (wheels/*.whl, the shape inspect checked). */
async function nativeWheel(pkg: Uint8Array, i: Inspected): Promise<Uint8Array> {
  const w = i.files.find((f) => f.path.startsWith("wheels/"));
  return w ? extract(pkg, w.path) : new Uint8Array();
}

/** plugin.wasm of a package (the checks scan the component's bytes). */
async function componentBytes(pkg: Uint8Array): Promise<Uint8Array> {
  const { extract } = await import("./wasm");
  return extract(pkg, "plugin.wasm");
}

/**
 * Whether a submission is a plugin of Maktaba's own from a Maktaba release (54.45 §2): it came
 * signed by the publisher's key (releases.ts). A home runs such a package only when every file
 * of it is its own signed server's (54.45 §3), so its approval lists it and grants no code
 * anything. A plain update of one is therefore approved with no isolated run (it has no
 * component to run), is not in the random sample, and may name a site in its words (C6's link
 * warning, for a credit the server shows too); every other reason still sends it to a person,
 * and so does any other warning.
 */
const fromRelease = (s: Sub): boolean => s.channel === "release" && firstPartyId(s.plugin);

/** Why a person must review it (§2). */
async function routeReasons(env: Env, s: Sub, r: Report, first: boolean): Promise<string[]> {
  const reasons: string[] = [];
  if (first) reasons.push("first_version");
  if (r.diff?.new_capabilities.length) reasons.push("new_capability");
  if (r.diff?.new_panels.length) reasons.push("new_panel");
  if (
    [...r.capabilities.required, ...r.capabilities.optional].some((c) => c.startsWith("plugin-data.read")) &&
    (first || r.diff?.new_capabilities.some((c) => c.startsWith("plugin-data.read")))
  ) {
    reasons.push("plugin_data_read");
  }
  // the rights only Maktaba's own plugins declare: tables, files, programs, network
  if (r.diff?.trusted_changed) reasons.push("trusted_changed");
  const release = r.native === true && fromRelease(s);
  for (const c of r.checks) {
    if (c.result !== "warn" || (release && c.code === "strings_link")) continue;
    if (release || ["C3", "C5", "C6", "C9", "C10"].includes(c.id)) reasons.push(`flagged_${c.id.toLowerCase()}`);
  }
  const open = await env.DB_CATALOG.prepare(
    "SELECT 1 FROM reports WHERE plugin = ? AND status = 'open' AND reason IN ('malware', 'data_misuse') LIMIT 1",
  )
    .bind(s.plugin)
    .first();
  if (open) reasons.push("open_report");
  if (!release && Math.random() < Number(env.REVIEW_SAMPLE ?? "0.05")) reasons.push("sampled");
  r.route_reasons = [...new Set(reasons)];
  return r.route_reasons;
}

/**
 * The end of the checks: blocked (the developer is told), to a person, or approved
 * automatically and countersigned `automated` (the catalog regenerates).
 */
async function finish(env: Env, s: Sub, r: Report): Promise<Report> {
  r.finished = iso(now());
  const blocked = r.checks.find((c) => c.result === "block");
  if (blocked) {
    await settle(env, s, r, []);
    // a flow is refused as a whole: the members that passed their own checks are refused too
    if (s.flow_submission) await refuseFlow(env, s.flow_submission, `${s.plugin} ${s.version}: ${blocked.code ?? blocked.id}`);
    return r;
  }
  return r.native ? nativeGate(env, s, r) : flowGate(env, s, r);
}

/**
 * The route of one of Maktaba's own native plugins: it is never part of a flow (its shape
 * holds no flow.toml, and none of them publishes an event), and C12's rules for a third
 * party's stages do not hold for it. Its stages are the server's own stage graph, before and
 * between the core ones, which the release's build checks (tools/plugins/graph_golden.py).
 */
async function nativeGate(env: Env, s: Sub, r: Report): Promise<Report> {
  r.checks.push({ id: "C12", result: "skip", detail: "a native Maktaba plugin: its stages are the server's own graph" });
  const reasons = new Set(await routeReasons(env, s, r, !r.diff));
  if (!fromRelease(s)) reasons.add("runner_unavailable");
  await settle(env, s, r, [...reasons]);
  if (reasons.size === 0) await env.CATALOG_WRITER.get(env.CATALOG_WRITER.idFromName("main")).regenerate();
  return r;
}

/**
 * C12 (54.16 §1): once every member of the submission's flow has passed C1 to C11 (a plugin
 * alone at once), the flow check runs over all of them with the store's catalog; then the
 * members are refused together, go to a person together, or are approved together.
 */
async function flowGate(env: Env, s: Sub, r: Report): Promise<Report> {
  if (!s.flow_submission) return decideFlow(env, s, r, [{ s, r }], s.plugin, s.version);
  const fs = await env.DB_CATALOG.prepare("SELECT * FROM flow_submissions WHERE id = ?")
    .bind(s.flow_submission)
    .first<{ status: string; members: string; flow_id: string; flow_version: string }>();
  if (s.status === "checking") {
    r.checks = r.checks.filter((c) => c.id !== "C12");
    r.checks.push({ id: "C12", result: "pending", detail: "waiting for the flow's other members" });
    await env.DB_CATALOG.prepare("UPDATE submissions SET flow_state = 'waiting', report_key = ? WHERE id = ?")
      .bind(await saveReport(env, r), s.id)
      .run();
  }
  // refused while this member's checks ran, or by a run that failed before it told them all
  if (fs?.status === "rejected" && s.status === "checking") {
    await refuseFlow(env, s.flow_submission, `${fs.flow_id} ${fs.flow_version}`);
    return r;
  }
  if (!fs || fs.status !== "open") return r;
  const want = JSON.parse(fs.members) as string[];
  // the members waiting, and those an earlier try decided before it failed on another
  const subs = await env.DB_CATALOG.prepare(
    "SELECT * FROM submissions WHERE flow_submission = ? AND (status IN ('approved', 'in_review', 'asked', 'rejected') OR (status = 'checking' AND flow_state = 'waiting'))",
  )
    .bind(s.flow_submission)
    .all<Sub>();
  const refused = subs.results.find((x) => x.status === "rejected");
  if (refused) {
    await refuseFlow(env, s.flow_submission, `${refused.plugin} ${refused.version}`);
    return r;
  }
  if (!want.every((id) => subs.results.some((x) => x.plugin === id))) return r;
  // the last member in: this run checks the flow (a conditional update, so only one does)
  const claim = await env.DB_CATALOG.prepare("UPDATE flow_submissions SET status = 'in_review', claimed_at = ? WHERE id = ? AND status = 'open'")
    .bind(iso(now()), s.flow_submission)
    .run();
  if (!claim.meta.changes) return r;
  try {
    const members: Member[] = [];
    for (const x of subs.results) {
      const rep = x.id === s.id ? r : (JSON.parse((await (await env.PRIVATE.get(x.report_key))?.text()) ?? "null") as Report);
      rep.checks = rep.checks.filter((c) => c.id !== "C12");
      members.push({ s: x, r: rep });
    }
    return await decideFlow(env, s, r, members, fs.flow_id, fs.flow_version);
  } catch (e) {
    // the store's own fault: the flow is not decided, and the checks' next run takes it again
    await env.DB_CATALOG.prepare("UPDATE flow_submissions SET status = 'open' WHERE id = ? AND status = 'in_review'").bind(s.flow_submission).run();
    throw e;
  }
}

type Member = { s: Sub; r: Report };

/** C12 over the members, then their one decision. A member decided already keeps its own. */
async function decideFlow(env: Env, s: Sub, r: Report, members: Member[], flowId: string, flowVersion: string): Promise<Report> {
  const undecided = members.filter((m) => m.s.status === "checking");
  // the flow.toml, the same bytes in every member
  const sums = new Set(members.map((m) => m.s.flow_sha256));
  let flowToml: Uint8Array | null = null;
  const manifests: Record<string, unknown>[] = [];
  for (const m of members) {
    const pkg = new Uint8Array(await (await env.PRIVATE.get(m.s.package_key))!.arrayBuffer());
    manifests.push(JSON.parse((await inspect(pkg)).manifest) as Record<string, unknown>);
    if (m.s.flow_sha256 && !flowToml) flowToml = await extract(pkg, "flow.toml");
  }
  let c12: C12;
  if (sums.size > 1) {
    const f = { code: "flow_manifest_mismatch", severity: "refuse" as const, detail: "the members carry different flow.toml files" };
    c12 = { ok: false, findings: [{ ...f, en: "The members carry different flow.toml files.", ar: "تحمل الأعضاء ملفات flow.toml مختلفة." }], graph: { nodes: [], edges: [] }, events: [], subscriptions: [], members: [] };
  } else {
    c12 = await checkFlowAtVerification(env, flowToml, manifests);
  }
  if (flowToml && !s.flow_submission) {
    // a flow of several submitted one member at a time: its id and version are the flow's own
    const head = new TextDecoder().decode(flowToml);
    flowId = /^id\s*=\s*"([^"]+)"/m.exec(head)?.[1] ?? flowId;
    flowVersion = /^version\s*=\s*"([^"]+)"/m.exec(head)?.[1] ?? flowVersion;
  }
  const refusal = c12.findings.find((f) => f.severity === "refuse");
  const warns = c12.findings.filter((f) => f.severity === "warn");
  const check: Check = refusal
    ? { id: "C12", result: "block", code: refusal.code, detail: refusal.en, detail_ar: refusal.ar, ...(refusal.path ? { path: refusal.path } : {}) }
    : warns.length
      ? { id: "C12", result: "warn", code: warns[0]!.code, detail: warns.map((w) => w.en).join("; "), detail_ar: warns.map((w) => w.ar).join("؛ ") }
      : { id: "C12", result: "pass", detail: `${c12.members.length} plugin(s), ${c12.events.length} published event(s), ${c12.subscriptions.length} subscription(s)` };
  const summary: FlowSummary = {
    id: flowId,
    version: flowVersion,
    members: c12.members,
    events: c12.events,
    subscriptions: c12.subscriptions,
    graph: c12.graph,
    findings: c12.findings,
    ...(s.flow_submission ? { group: s.flow_submission } : {}),
  };
  for (const m of members) {
    m.r.checks.push(check);
    m.r.flow = summary;
    m.r.finished = iso(now());
  }
  if (s.flow_submission) {
    await env.PRIVATE.put(`reports/flow-${s.flow_submission}.json`, JSON.stringify(summary));
    await env.DB_CATALOG.prepare("UPDATE flow_submissions SET report_key = ? WHERE id = ?")
      .bind(`reports/flow-${s.flow_submission}.json`, s.flow_submission)
      .run();
  }
  if (refusal) {
    for (const m of undecided) await settle(env, m.s, m.r, []);
    if (s.flow_submission) await env.DB_CATALOG.prepare("UPDATE flow_submissions SET status = 'rejected', decided_at = ? WHERE id = ?").bind(iso(now()), s.flow_submission).run();
    return r;
  }
  // the route is the flow's: a person reviews all of it when any member or the flow needs one
  const extra = flowToml ? await flowReasons(env, summary) : [];
  const reasons = new Set(extra);
  for (const m of members) {
    for (const x of await routeReasons(env, m.s, m.r, !m.r.diff)) reasons.add(x);
    const runnerSkipped = !m.r.runner && m.r.checks.some((c) => c.id === "C8" && c.result === "skip");
    if (runnerSkipped) reasons.add("runner_unavailable");
    // a person has this member already: the others go to the same person
    if (m.s.status === "in_review" || m.s.status === "asked") for (const x of JSON.parse(m.s.route_reasons) as string[]) reasons.add(x);
  }
  // some of it is approved already: the draw is not made again for the rest
  if (members.some((m) => m.s.status === "approved")) reasons.delete("sampled");
  if (members.every((m) => m.s.status === "approved")) reasons.clear();
  for (const m of undecided) await settle(env, m.s, m.r, [...reasons]);
  if (reasons.size === 0) {
    await recordFlow(env, summary, [...sums][0] ?? "");
    if (s.flow_submission) await env.DB_CATALOG.prepare("UPDATE flow_submissions SET status = 'approved', decided_at = ? WHERE id = ?").bind(iso(now()), s.flow_submission).run();
    await env.CATALOG_WRITER.get(env.CATALOG_WRITER.idFromName("main")).regenerate();
  }
  return r;
}

/** Why a flow goes to a person (54.16 §2): a new flow, or a version adding a member, an
 * event or a subscription to the newest approved one. */
async function flowReasons(env: Env, f: FlowSummary): Promise<string[]> {
  const prev = await env.DB_CATALOG.prepare("SELECT members, events, subscriptions FROM flows WHERE id = ? ORDER BY approved_at DESC LIMIT 1")
    .bind(f.id)
    .first<{ members: string; events: string; subscriptions: string }>();
  if (!prev) return ["new_flow"];
  const grew = (now: string[], before: string) => now.some((x) => !(JSON.parse(before) as string[]).includes(x));
  const out: string[] = [];
  if (grew(f.members, prev.members)) out.push("flow_new_member");
  if (grew(f.events, prev.events)) out.push("flow_new_event");
  if (grew(f.subscriptions, prev.subscriptions)) out.push("flow_new_subscription");
  return out;
}

/** An approved flow, for the next version's comparison and the listing's chart. */
export async function recordFlow(env: Env, f: FlowSummary, sha: string): Promise<void> {
  const at = iso(now());
  await env.DB_CATALOG.batch([
    env.DB_CATALOG.prepare(
      "INSERT OR REPLACE INTO flows (id, version, members, events, subscriptions, graph, flow_sha256, approved_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)",
    ).bind(f.id, f.version, JSON.stringify(f.members), JSON.stringify(f.events), JSON.stringify(f.subscriptions), graphJson(f.graph), sha, at),
    ...f.members.map((m) =>
      env.DB_CATALOG.prepare("INSERT OR REPLACE INTO flow_members (plugin, flow_id, version) VALUES (?, ?, ?)").bind(m, f.id, f.version),
    ),
  ]);
}

/** A member refused: every other member of its flow submission waiting on C12 is refused too. */
async function refuseFlow(env: Env, group: string, why: string): Promise<void> {
  await env.DB_CATALOG.prepare("UPDATE flow_submissions SET status = 'rejected', decided_at = ? WHERE id = ? AND status = 'open'")
    .bind(iso(now()), group)
    .run();
  const waiting = await env.DB_CATALOG.prepare("SELECT * FROM submissions WHERE flow_submission = ? AND status = 'checking' AND flow_state = 'waiting'")
    .bind(group)
    .all<Sub & { report_key: string }>();
  for (const x of waiting.results) {
    const rep = JSON.parse((await (await env.PRIVATE.get(x.report_key))?.text()) ?? "null") as Report;
    rep.checks = rep.checks.filter((c) => c.id !== "C12");
    rep.checks.push({
      id: "C12",
      result: "block",
      code: "flow_member_refused",
      detail: `Another member of the flow was refused (${why}).`,
      detail_ar: `رُفض عضو آخر في التدفق (${why}).`,
    });
    rep.finished = iso(now());
    await settle(env, x, rep, []);
  }
}

/**
 * One version's outcome: blocked (the developer is told), to a person (reasons), or approved
 * automatically and countersigned `automated`. When publishing it fails, it throws with nothing
 * decided: the submission is still `checking`, and its checks run again.
 */
async function settle(env: Env, s: Sub, r: Report, reasons: string[]): Promise<Report> {
  // a newer version passed its checks while these ran (web/supersede.ts): nothing to decide
  const now_ = await env.DB_CATALOG.prepare("SELECT status FROM submissions WHERE id = ?").bind(s.id).first<{ status: string }>();
  if (now_?.status === "superseded") return r;
  const blocked = r.checks.find((c) => c.result === "block");
  if (!blocked) {
    // the sweep ended these checks while they ran (expireChecks): it alone decides
    const t = await env.DB_CATALOG.prepare("SELECT runner_state FROM submissions WHERE id = ?").bind(s.id).first<{ runner_state: string }>();
    if (t?.runner_state === "timed_out") throw new Error(`the checks of ${s.id} timed out`);
  }
  r.route_reasons = blocked ? [] : reasons;
  const key = await saveReport(env, r);
  const route = blocked ? "blocked" : r.route_reasons.length ? "human" : "auto";
  const status = blocked ? "rejected" : route === "human" ? "in_review" : "approved";
  // an approval is recorded only with the version it publishes: in the statement batch that
  // makes the version approved, once its signed package is on the CDN (countersign)
  const decided = env.DB_CATALOG.prepare(
    `UPDATE submissions SET status = ?, route = ?, route_reasons = ?, report_key = ?, flags = ?, checked_at = ?, decision = ?, reasons = ?, reproducible = ?,
       flow_state = 'checked'
     WHERE id = ? AND status <> 'superseded' AND (? <> 'approved' OR EXISTS (SELECT 1 FROM versions WHERE plugin = ? AND version = ? AND status = 'approved'))`,
  ).bind(
    status,
    route,
    JSON.stringify(r.route_reasons),
    key,
    JSON.stringify(r.checks.filter((c) => c.result === "warn").map((c) => `${c.id}:${c.code}`)),
    iso(now()),
    blocked ? "blocked" : route === "auto" ? "approved" : "",
    JSON.stringify(blocked ? [blocked.code ?? blocked.id] : []),
    r.runner?.c10.reproducible === true ? "yes" : r.runner ? "no" : "",
    s.id,
    status,
    s.plugin,
    s.version,
  );
  if (route === "auto") await countersign(env, s.id, "automated", [decided]);
  else
    await env.DB_CATALOG.batch([
      decided,
      env.DB_CATALOG.prepare(
        "UPDATE versions SET status = ? WHERE plugin = ? AND version = ? AND NOT EXISTS (SELECT 1 FROM submissions WHERE id = ? AND status = 'superseded')",
      ).bind(blocked ? "rejected" : "in_review", s.plugin, s.version, s.id),
    ]);
  // past its checks: an older version of the plugin that still waits is replaced by this one
  if (!blocked) await supersede(env, s.plugin);
  const storeFault = STORE_FAULTS.includes(blocked?.code ?? "");
  if (storeFault) await freeVersion(env, s);
  if (route !== "human") {
    const a = await env.DB_ACCOUNTS.prepare("SELECT email FROM accounts WHERE id = ?").bind(s.uploaded_by).first<{ email: string }>();
    if (a && storeFault) await sendMail(env, { to: a.email, template: "checks_unfinished", params: { plugin: s.plugin, version: s.version } });
    else if (a)
      await sendMail(env, {
        to: a.email,
        template: "submission_decided",
        params: { plugin: s.plugin, version: s.version, decision: blocked ? `blocked (${blocked.code})` : "approved" },
      });
  }
  return r;
}

/**
 * Lets a version be submitted again: a version's row is what refuses a second submission of it
 * (`version_exists`), and one that was never checked has not been used up. Never an approved
 * one's. The submission itself stays, with its report.
 */
async function freeVersion(env: Env, s: { plugin: string; version: string }): Promise<void> {
  await env.DB_CATALOG.prepare("DELETE FROM versions WHERE plugin = ? AND version = ? AND status IN ('submitted', 'checking', 'rejected')")
    .bind(s.plugin, s.version)
    .run();
}

/**
 * The 10-minute Cron Trigger: ends what would wait forever (54.16 §1).
 *
 * - A submission `checking` for over CHECKS_TIMEOUT_MIN, whose runner never reported (its job
 *   failed to start or to post) or whose checks died: C8 blocks with `runner_timeout`, the
 *   developer is emailed, and the version may be sent again. A flow's member that waits for
 *   the other members (`flow_state = 'waiting'`) is not late: its own checks are done.
 * - An upload never finished, after its URLs stopped working: withdrawn, and the version free.
 *
 * Each row is claimed with a conditional update, so a report that arrives meanwhile either wins
 * (and this leaves it) or is refused by acceptRunnerReport, never both. A row this claimed and
 * then died on is still `checking`, so the next run takes it again.
 */
export async function expireChecks(env: Env): Promise<{ timedOut: number; abandoned: number }> {
  const before = (minutes: number) => iso(new Date(now().getTime() - minutes * 60_000));
  const late = await env.DB_CATALOG.prepare(
    `SELECT * FROM submissions WHERE status = 'checking' AND flow_state <> 'waiting'
       AND COALESCE(checking_at, created) < ? ORDER BY created LIMIT 50`,
  )
    .bind(before(CHECKS_TIMEOUT_MIN))
    .all<Sub & { report_key: string; runner_state: string }>();
  let timedOut = 0;
  for (const s of late.results) {
    const claim = await env.DB_CATALOG.prepare(
      "UPDATE submissions SET runner_state = 'timed_out' WHERE id = ? AND status = 'checking' AND flow_state <> 'waiting' AND runner_state = ?",
    )
      .bind(s.id, s.runner_state)
      .run();
    if (claim.meta.changes !== 1) continue;
    const saved = s.report_key ? await env.PRIVATE.get(s.report_key) : null;
    const r: Report = saved
      ? (JSON.parse(await saved.text()) as Report)
      : {
          submission: s.id,
          plugin: s.plugin,
          version: s.version,
          started: iso(now()),
          checks: [],
          route_reasons: [],
          rating: 0,
          capabilities: { required: [], optional: [] },
          imports: [],
        };
    r.checks = r.checks.filter((c) => c.result !== "pending");
    r.checks.push({
      id: "C8",
      result: "block",
      code: "runner_timeout",
      detail: `the isolated runner did not report within ${CHECKS_TIMEOUT_MIN} minutes`,
      detail_ar: `لم يصل تقرير بيئة الفحص المعزولة خلال ${CHECKS_TIMEOUT_MIN} دقيقة`,
    });
    console.error(JSON.stringify({ event: "checks_timeout", submission: s.id, plugin: s.plugin, version: s.version, runner_state: s.runner_state }));
    await finish(env, s, r);
    timedOut++;
  }
  const idle = await env.DB_CATALOG.prepare("SELECT id, plugin, version FROM submissions WHERE status = 'uploading' AND created < ? ORDER BY created LIMIT 50")
    .bind(before(UPLOAD_TIMEOUT_MIN))
    .all<{ id: string; plugin: string; version: string }>();
  let abandoned = 0;
  for (const s of idle.results) {
    const claim = await env.DB_CATALOG.prepare("UPDATE submissions SET status = 'withdrawn', decided_at = ? WHERE id = ? AND status = 'uploading'")
      .bind(iso(now()), s.id)
      .run();
    if (claim.meta.changes !== 1) continue;
    await freeVersion(env, s);
    abandoned++;
  }
  return { timedOut, abandoned };
}

/** How long after its checks were last queued a submission's are queued again: well beyond the
 * queue's own retries, and twice before CHECKS_TIMEOUT_MIN ends them. */
export const REQUEUE_MIN = 15;

/**
 * The same Cron Trigger: queues again the checks that stopped on the store's side (a throw in
 * runChecks, after the queue's retries), before expireChecks would end them:
 *
 * - a submission whose own checks never finished, whatever they did before they failed. One
 *   whose isolated runner is at work (`dispatched`) is left to its report or the timeout, and
 *   one old enough for the timeout is left to it;
 * - a flow's member that waits for nothing: every member is in, or one was refused, so the run
 *   that was to decide the flow failed. No timeout covers these. A member that waits for one
 *   not yet submitted, or still being checked, waits.
 */
export async function requeueStalled(env: Env): Promise<number> {
  const before = (minutes: number) => iso(new Date(now().getTime() - minutes * 60_000));
  // a run that took the flow to decide it, and died before it could give it back
  await env.DB_CATALOG.prepare(
    `UPDATE flow_submissions SET status = 'open' WHERE status = 'in_review' AND COALESCE(claimed_at, created) < ?
       AND EXISTS (SELECT 1 FROM submissions s WHERE s.flow_submission = flow_submissions.id AND s.status = 'checking')`,
  )
    .bind(before(REQUEUE_MIN))
    .run();
  const stalled = await env.DB_CATALOG.prepare(
    `SELECT s.id FROM submissions s LEFT JOIN flow_submissions f ON f.id = s.flow_submission
     WHERE s.status = 'checking' AND s.runner_state NOT IN ('dispatched', 'timed_out')
       AND COALESCE(s.queued_at, s.checking_at, s.created) < ?1
       AND CASE WHEN s.flow_state <> 'waiting' THEN COALESCE(s.checking_at, s.created) >= ?2
           ELSE f.status = 'rejected' OR (f.status = 'open' AND (
             EXISTS (SELECT 1 FROM submissions x WHERE x.flow_submission = f.id AND x.status = 'rejected')
             OR NOT EXISTS (SELECT 1 FROM json_each(f.members) m WHERE NOT EXISTS (
               SELECT 1 FROM submissions x WHERE x.flow_submission = f.id AND x.plugin = m.value
                 AND (x.status IN ('approved', 'in_review', 'asked') OR (x.status = 'checking' AND x.flow_state = 'waiting'))))))
           END
     ORDER BY s.created LIMIT 100`,
  )
    .bind(before(REQUEUE_MIN), before(CHECKS_TIMEOUT_MIN))
    .all<{ id: string }>();
  for (const s of stalled.results) {
    await env.Q_CHECKS.send({ submission: s.id });
    await env.DB_CATALOG.prepare("UPDATE submissions SET queued_at = ? WHERE id = ?").bind(iso(now()), s.id).run();
  }
  return stalled.results.length;
}

// ---- the isolated runner (54.16 §1: the CI fallback) --------------------------------------

/** Single-use URLs for the runner: the package and source to read, the report to post. */
async function runnerURL(env: Env, submission: string, kind: "package" | "source" | "report"): Promise<string> {
  const t = token();
  await env.PRIVATE.put(
    `runner-tokens/${await sha256hex(t)}`,
    JSON.stringify({ submission, kind, expires: now().getTime() + 6 * 3600_000 }),
  );
  return `${env.STORE_ORIGIN}/v1/runner/${t}`;
}

async function dispatchRunner(env: Env, s: Sub): Promise<void> {
  const payload = {
    submission: s.id,
    package_url: await runnerURL(env, s.id, "package"),
    source_url: await runnerURL(env, s.id, "source"),
    report_url: await runnerURL(env, s.id, "report"),
  };
  // workflow_dispatch of the one runner workflow: the token needs only Actions write on this
  // repository, and names the workflow file it starts
  const r = await fetch(`https://api.github.com/repos/${env.RUNNER_REPOSITORY}/actions/workflows/store-check-runner.yml/dispatches`, {
    method: "POST",
    headers: {
      Authorization: `Bearer ${env.RUNNER_DISPATCH_TOKEN}`,
      Accept: "application/vnd.github+json",
      "User-Agent": "maktaba-plugin-store",
    },
    body: JSON.stringify({ ref: "main", inputs: payload }),
  });
  if (!r.ok) throw new Error(`the runner dispatch answered ${r.status}`);
}

/** GET (package, source) and POST (report) /v1/runner/{token}: each once. */
export async function runnerRoute(env: Env, req: Request, t: string): Promise<Response> {
  const key = `runner-tokens/${await sha256hex(t)}`;
  const meta = await env.PRIVATE.get(key);
  if (!meta) return Response.json({ error: "gone" }, { status: 410 });
  const m = JSON.parse(await meta.text()) as { submission: string; kind: string; expires: number };
  await env.PRIVATE.delete(key);
  if (m.expires < now().getTime()) return Response.json({ error: "gone" }, { status: 410 });
  const s = await env.DB_CATALOG.prepare("SELECT * FROM submissions WHERE id = ?").bind(m.submission).first<Sub>();
  if (!s) return Response.json({ error: "gone" }, { status: 410 });
  if (m.kind !== "report" && req.method === "GET") {
    const obj = await env.PRIVATE.get(m.kind === "package" ? s.package_key : s.source_key);
    return obj ? new Response(obj.body) : Response.json({ error: "gone" }, { status: 410 });
  }
  if (m.kind === "report" && req.method === "POST") {
    const text = await req.text();
    if (text.length > 1 << 20) return Response.json({ error: "too_large" }, { status: 413 });
    await acceptRunnerReport(env, s, JSON.parse(text) as RunnerReport);
    return Response.json({ status: "accepted" });
  }
  return Response.json({ error: "method" }, { status: 405 });
}

/** The runner's report joins the static one; the route is decided. */
export async function acceptRunnerReport(env: Env, s: Sub, runner: RunnerReport): Promise<Report> {
  const sub = await env.DB_CATALOG.prepare("SELECT report_key, runner_state FROM submissions WHERE id = ?")
    .bind(s.id)
    .first<{ report_key: string; runner_state: string }>();
  if (!sub || sub.runner_state !== "dispatched") throw new Error("no runner report is awaited");
  const r = JSON.parse((await (await env.PRIVATE.get(sub.report_key))!.text()) as string) as Report;
  r.checks = r.checks.filter((c) => c.result !== "pending");
  const fit = (x: { result: Result; code?: string; detail?: string }, id: string): Check => ({
    id,
    result: (["pass", "warn", "block", "skip"] as Result[]).includes(x.result) ? x.result : "block",
    code: x.code,
    detail: x.detail,
  });
  r.checks.push(
    fit(runner.c7, "C7"),
    fit(runner.c8, "C8"),
    fit({ ...runner.c10, result: runner.c10.result === "block" ? "warn" : runner.c10.result }, "C10"),
  );
  r.runner = runner;
  // only one of this report and the sweep's timeout (expireChecks) counts
  const claim = await env.DB_CATALOG.prepare("UPDATE submissions SET runner_state = 'reported' WHERE id = ? AND runner_state = 'dispatched'").bind(s.id).run();
  if (claim.meta.changes !== 1) throw new Error("no runner report is awaited");
  return finish(env, s, r);
}
