// The plugin manifest validator for the JavaScript and TypeScript SDK (Epic 54, story
// 54.01): the schema of shared/plugins/manifest.schema.json, then the same rules across
// fields in the same order as the Go, Rust and Python validators, and the same normalised
// JSON byte for byte (the corpus in shared/plugins/testdata/manifests).

import { createHash } from "node:crypto";
import { parse as parseToml } from "smol-toml";

import {
  capabilitiesToml,
  coreRoutes,
  eventsToml,
  flowSchema,
  hostOps,
  manifestSchema,
  reservedStagesTxt,
  screenRoutes,
  screenSchema,
} from "./data.generated.js";

export const CODES = {
  invalid: "manifest_invalid",
  unknownKey: "manifest_unknown_key",
  missingKey: "manifest_missing_key",
  schemaNewer: "manifest_schema_newer",
  reservedId: "manifest_reserved_id",
  badPlatform: "manifest_bad_platform",
  badRange: "manifest_bad_range",
  badCapability: "manifest_bad_capability",
  duplicateCapability: "manifest_duplicate_capability",
  duplicateStage: "manifest_duplicate_stage",
  badRequest: "manifest_bad_request",
  unknownEvent: "manifest_unknown_event",
  subjectMismatch: "manifest_subject_mismatch",
  badSchedule: "manifest_bad_schedule",
  missingString: "manifest_missing_string",
  stringTooLong: "manifest_string_too_long",
  missingFile: "manifest_missing_file",
  badSettings: "manifest_bad_settings",
  notToml: "manifest_not_toml",
  badEmit: "manifest_bad_emit",
  badTrigger: "manifest_bad_trigger",
  badEvent: "manifest_bad_event",
  badDepends: "manifest_bad_depends",
  // a key, a stage name or a subject only Maktaba's own release-signed plugins may use
  // (story 54.22 §1)
  trustedField: "plugin_trusted_field",
  // Epic 62 story 62.01: a trusted screen, action or data category that fails its checks
  badScreen: "manifest_bad_screen",
  badAction: "manifest_bad_action",
  badData: "manifest_bad_data",
} as const;

const SCHEMA_VERSION = 1;
const MAX_NAME = 40;
const MAX_SUMMARY = 140;

export interface ManifestError {
  code: string;
  path: string;
  detail: string;
}

export class ManifestInvalid extends Error {
  constructor(public readonly errors: ManifestError[]) {
    super(errors.map((e) => `${e.code} at ${e.path}: ${e.detail}`).join("; "));
  }
  has(code: string): boolean {
    return this.errors.some((e) => e.code === code);
  }
}

/** A file of the package by its path (i18n/en.json, ui/…), or undefined. */
export type Files = (path: string) => Uint8Array | string | undefined;

// TOML integers are read as bigint (integersAsBigInt), so 1 and 1.0 stay apart as in the
// other three validators: bigint is an integer, number a float (or a schema default).
type Json = null | boolean | number | bigint | string | Json[] | { [k: string]: Json };
type Obj = { [k: string]: Json };

interface SchemaNode {
  type?: string | string[];
  properties?: Record<string, SchemaNode>;
  additionalProperties?: boolean;
  required?: string[];
  enum?: Json[];
  pattern?: string;
  minLength?: number;
  maxLength?: number;
  minimum?: number;
  maximum?: number;
  items?: SchemaNode;
  minItems?: number;
  maxItems?: number;
  uniqueItems?: boolean;
  default?: Json;
  "x-code"?: string;
  "x-trusted-only"?: boolean;
}

const KEYWORDS = new Set([
  "$schema", "$id", "title", "description", "type", "properties", "additionalProperties",
  "required", "enum", "pattern", "minLength", "maxLength", "minimum", "maximum", "items",
  "minItems", "maxItems", "uniqueItems", "default", "x-code", "x-unknown-code", "x-trusted-only",
]);

interface Capability {
  name: string;
  risk: string;
  interface: string;
  functions: string[];
  param?: string;
  title_key: string;
  detail_key: string;
  since: string;
}

interface PluginEvent {
  name: string;
  subject: string;
  stage: string;
  map: string;
  trigger?: boolean;
  since: string;
}

let loaded: {
  schema: SchemaNode;
  caps: Map<string, Capability>;
  events: Map<string, PluginEvent>;
} | null = null;

function load() {
  if (loaded) return loaded;
  const schema = JSON.parse(manifestSchema) as SchemaNode;
  const check = (n: SchemaNode) => {
    for (const k of Object.keys(n)) {
      if (!KEYWORDS.has(k)) throw new Error(`schema keyword ${k} is not read by the validators`);
    }
    for (const c of Object.values(n.properties ?? {})) check(c);
    if (n.items) check(n.items);
  };
  check(schema);
  const caps = new Map<string, Capability>();
  for (const c of (parseToml(capabilitiesToml) as unknown as { capability: Capability[] }).capability) {
    caps.set(c.name, c);
  }
  const events = new Map<string, PluginEvent>();
  for (const e of (parseToml(eventsToml) as unknown as { event: PluginEvent[] }).event) {
    events.set(e.name, e);
  }
  loaded = { schema, caps, events };
  return loaded;
}

export function capabilities(): Capability[] {
  return [...load().caps.values()];
}

export function events(): PluginEvent[] {
  return [...load().events.values()];
}

/** Go's and Rust's `$`: the end of the text (JavaScript's already is, without the m flag). */
function matches(pattern: string, s: string): boolean {
  return new RegExp(pattern, "u").test(s);
}

export function validId(id: string): boolean {
  const p = load().schema.properties?.id?.pattern ?? "";
  return id.length <= 100 && matches(p, id);
}

/** A plugin stage's job_stages.name (54.01 §4): p_<8 hex of sha256(id)>_<stage>. */
export function queueName(pluginId: string, stage: string): string {
  return `p_${createHash("sha256").update(pluginId).digest("hex").slice(0, 8)}_${stage}`;
}

function typeOf(v: unknown): string {
  if (typeof v === "boolean") return "boolean";
  if (typeof v === "number") return "number";
  if (typeof v === "bigint") return "integer";
  if (typeof v === "string") return "string";
  if (Array.isArray(v)) return "array";
  if (v !== null && typeof v === "object") {
    // smol-toml's tables have no prototype; a TOML date is a Date and is refused
    const proto = Object.getPrototypeOf(v);
    if (proto === Object.prototype || proto === null) return "object";
  }
  return "unknown";
}

function canonical(v: Json): string {
  if (Array.isArray(v)) return `[${v.map(canonical).join(",")}]`;
  if (v !== null && typeof v === "object") {
    return `{${Object.keys(v)
      .sort(byCodeUnits)
      .map((k) => `${JSON.stringify(k)}:${canonical((v as Obj)[k] as Json)}`)
      .join(",")}}`;
  }
  if (typeof v === "bigint") return v.toString();
  return JSON.stringify(v);
}

// Go, Python and Rust sort keys by bytes (code points); for the manifest's ASCII keys
// UTF-16 code units give the same order.
function byCodeUnits(a: string, b: string): number {
  return a < b ? -1 : a > b ? 1 : 0;
}

function equal(a: Json, b: Json): boolean {
  return canonical(a) === canonical(b);
}

function join(path: string, el: string): string {
  return path === "" ? el : `${path}/${el}`;
}

function check(n: SchemaNode, v: Json, path: string, parent: string, errs: ManifestError[], trusted = false): void {
  const code = n["x-code"] || parent || CODES.invalid;
  const t = typeOf(v);
  if (n.type !== undefined) {
    const wants = typeof n.type === "string" ? [n.type] : n.type;
    if (!wants.some((w) => w === t || (w === "number" && t === "integer"))) {
      errs.push({ code, path, detail: `type ${t}` });
      return;
    }
  }
  if (n.enum && !n.enum.some((e) => equal(e, v))) {
    errs.push({ code, path, detail: "not one of the allowed values" });
    return;
  }
  if (t === "string") {
    const s = v as string;
    const count = [...s].length;
    if ((n.minLength !== undefined && count < n.minLength) || (n.maxLength !== undefined && count > n.maxLength)) {
      errs.push({ code, path, detail: "length" });
      return;
    }
    if (n.pattern !== undefined && !matches(n.pattern, s)) errs.push({ code, path, detail: "pattern" });
  } else if (t === "integer" || t === "number") {
    const x = Number(v);
    if ((n.minimum !== undefined && x < n.minimum) || (n.maximum !== undefined && x > n.maximum)) {
      errs.push({ code, path, detail: "range" });
    }
  } else if (t === "array") {
    const a = v as Json[];
    if ((n.minItems !== undefined && a.length < n.minItems) || (n.maxItems !== undefined && a.length > n.maxItems)) {
      errs.push({ code, path, detail: "items" });
      return;
    }
    if (n.uniqueItems) {
      for (let i = 0; i < a.length; i++) {
        for (let j = 0; j < i; j++) {
          if (equal(a[i] as Json, a[j] as Json)) {
            errs.push({ code, path, detail: "duplicate item" });
            return;
          }
        }
      }
    }
    if (n.items) a.forEach((x, i) => check(n.items as SchemaNode, x, join(path, String(i)), code, errs, trusted));
  } else if (t === "object") {
    const o = v as Obj;
    for (const r of n.required ?? []) {
      if (!(r in o)) errs.push({ code: CODES.missingKey, path: join(path, r), detail: "" });
    }
    const props = n.properties ?? {};
    for (const k of Object.keys(o).sort(byCodeUnits)) {
      const c = props[k];
      if (!c) {
        if (n.additionalProperties === false) errs.push({ code: CODES.unknownKey, path: join(path, k), detail: "" });
        continue;
      }
      if (c["x-trusted-only"] && !trusted) {
        // a table is refused key by key (trusted/screen), naming what was used
        const inner = o[k] as Json;
        if (typeOf(inner) === "object" && Object.keys(inner as Obj).length > 0) {
          for (const kk of Object.keys(inner as Obj).sort(byCodeUnits)) {
            errs.push({ code: CODES.trustedField, path: join(join(path, k), kk), detail: "" });
          }
        } else {
          errs.push({ code: CODES.trustedField, path: join(path, k), detail: "" });
        }
        continue;
      }
      check(c, o[k] as Json, join(path, k), code, errs, trusted);
    }
  }
}

function fill(n: SchemaNode, v: Json): Json {
  if (typeOf(v) === "object") {
    const o = v as Obj;
    const props = n.properties ?? {};
    for (const k of Object.keys(props).sort(byCodeUnits)) {
      const c = props[k] as SchemaNode;
      if (!(k in o) && c.default !== undefined) o[k] = JSON.parse(JSON.stringify(c.default)) as Json;
      if (k in o) o[k] = fill(c, o[k] as Json);
    }
  } else if (Array.isArray(v) && n.items) {
    v.forEach((x, i) => (v[i] = fill(n.items as SchemaNode, x)));
  }
  return v;
}

/** TOML values as the manifest's own types; dates and times are refused. */
function plain(v: unknown): Json {
  const t = typeOf(v);
  if (t === "object") {
    const o: Obj = {};
    for (const [k, x] of Object.entries(v as object)) o[k] = plain(x);
    return o;
  }
  if (t === "array") return (v as unknown[]).map(plain);
  if (t === "boolean" || t === "integer" || t === "number" || t === "string") return v as Json;
  throw new Error("a date, time or other value is not allowed in a manifest");
}

/** Parse and check a manifest.toml; answer the normalised manifest or throw ManifestInvalid.
 * `files` serves the package's files to the package rules; undefined skips them. `trusted`
 * is only for the manifests of Maktaba's own plugins (story 54.22, Go's ValidateTrusted):
 * their x-trusted-only keys are read. */
export function validate(src: Uint8Array | string, files?: Files, opts: { trusted?: boolean } = {}): Obj {
  const trusted = opts.trusted === true;
  const { schema } = load();
  let raw: Obj;
  try {
    const text = typeof src === "string" ? src : new TextDecoder("utf-8", { fatal: true, ignoreBOM: false }).decode(src);
    if (text.length > 1 << 20) throw new Error("over 1 MB");
    raw = plain(parseToml(text, { integersAsBigInt: true })) as Obj;
  } catch (e) {
    throw new ManifestInvalid([{ code: CODES.notToml, path: "", detail: String(e) }]);
  }
  if (typeof raw.schema === "bigint" && raw.schema > BigInt(SCHEMA_VERSION)) {
    throw new ManifestInvalid([{ code: CODES.schemaNewer, path: "schema", detail: "" }]);
  }
  let errs: ManifestError[] = [];
  check(schema, raw, "", "", errs, trusted);
  if (errs.length) throw new ManifestInvalid(errs);
  const m = fill(schema, raw) as Obj;
  m.maktaba = normRange(m.maktaba as string);
  for (const d of (m.depends as Obj[] | undefined) ?? []) d.version = normRange(d.version as string);
  errs = rules(m, files, trusted);
  if (errs.length) throw new ManifestInvalid(errs);
  return m;
}

let flowRoot: SchemaNode | null = null;
const FLOW_REMAPS: Record<string, string> = {
  [CODES.missingKey]: "flow_invalid",
  [CODES.unknownKey]: "flow_unknown_key",
  [CODES.invalid]: "flow_invalid",
};

/** Parse a flow.toml and check it against shared/plugins/flow.schema.json (story 54.39
 * §1), with the same schema reader as the manifest: the document with its defaults
 * filled, or the refusals with flow_* codes. The checks across plugins are flow.ts's. */
export function validateFlowDoc(src: Uint8Array | string): { doc?: Obj; errors?: ManifestError[] } {
  flowRoot ??= JSON.parse(flowSchema) as SchemaNode;
  let raw: Obj;
  try {
    const text = typeof src === "string" ? src : new TextDecoder("utf-8", { fatal: true, ignoreBOM: false }).decode(src);
    if (text.length > 1 << 20) throw new Error("over 1 MB");
    raw = plain(parseToml(text, { integersAsBigInt: true })) as Obj;
  } catch {
    return { errors: [{ code: "flow_invalid", path: "", detail: "not TOML" }] };
  }
  const errs: ManifestError[] = [];
  check(flowRoot, raw, "", "", errs);
  if (errs.length) {
    // the detail a flow refusal shows is where: the slash path into flow.toml
    return { errors: errs.map((e) => ({ code: FLOW_REMAPS[e.code] ?? e.code, path: e.path, detail: e.path })) };
  }
  return { doc: fill(flowRoot, raw) as Obj };
}

/** The one JSON text of a valid manifest: keys sorted, no spaces, UTF-8. */
export function normalised(m: Obj): string {
  return canonical(m);
}

function normRange(r: string): string {
  return r
    .split(",")
    .map((p) => p.replaceAll(" ", ""))
    .join(", ");
}

function lowerBound(r: string): boolean {
  return r.split(", ").some((p) => p.startsWith(">") || p.startsWith("="));
}

const RESERVED_STAGES = new Set(
  reservedStagesTxt
    .split("\n")
    .map((l) => l.trim())
    .filter((l) => l && !l.startsWith("#")),
);

/** Whether `name` is a stage of Maktaba's own graph, which only its own plugins define. */
export function reservedStage(name: string): boolean {
  return RESERVED_STAGES.has(name);
}

function reserved(id: string): boolean {
  let labels = id.split(".");
  if (id.startsWith("tv.maktaba.community.")) labels = labels.slice(3);
  else if (id.startsWith("tv.maktaba.") || id.startsWith("dev.maktaba.")) return true;
  return labels.some((l) => l === "maktaba" || l === "official");
}

function knownCapability(name: string): boolean {
  const i = name.indexOf(":");
  const base = i < 0 ? name : name.slice(0, i);
  const c = load().caps.get(base);
  if (!c) return false;
  if (!c.param) return i < 0;
  return i >= 0 && validId(name.slice(i + 1));
}

function rules(m: Obj, files?: Files, trusted = false): ManifestError[] {
  const errs: ManifestError[] = [];
  const push = (code: string, path: string, detail = "") => errs.push({ code, path, detail });
  const id = m.id as string;
  const firstParty = id.startsWith("tv.maktaba.") && !id.startsWith("tv.maktaba.community.");
  if ((trusted && !firstParty) || (!trusted && reserved(id))) push(CODES.reservedId, "id");
  const platforms = m.platforms as string[];
  if (platforms.length > 1 && platforms.includes("any")) push(CODES.badPlatform, "platforms", "any stands alone");
  if (!lowerBound(m.maktaba as string)) {
    push(CODES.badRange, "maktaba", "no lower bound");
  }
  const caps = m.capabilities as Obj;
  const seen = new Set<string>();
  for (const list of ["required", "optional"]) {
    (caps[list] as string[]).forEach((name, i) => {
      const path = `capabilities/${list}/${i}`;
      if (!knownCapability(name)) {
        push(CODES.badCapability, path, name);
        return;
      }
      if (seen.has(name)) push(CODES.duplicateCapability, path, name);
      seen.add(name);
    });
  }
  const stages = m.stage as Obj[];
  // a plugin does its work in a stage; only one of Maktaba's own may have none, when it gives
  // a stage of another plugin a speech engine ([trusted] speech)
  if (stages.length === 0 && !(m.trusted as Obj | undefined)?.speech) push(CODES.missingKey, "stage", "");
  const subjects = new Map<string, string>();
  stages.forEach((st, i) => {
    if (subjects.has(st.name as string)) push(CODES.duplicateStage, `stage/${i}/name`, st.name as string);
    subjects.set(st.name as string, st.subject as string);
    // R5a: the dup_group subject is Maktaba's own (54.22 §1); a core stage's name is not
    // reserved (a third-party stage's queue is p_<hash>_<name>)
    if (!trusted && st.subject === "dup_group") {
      push(CODES.trustedField, `stage/${i}/name`, st.name as string);
    }
  });
  // the graph fields (54.39): published events, dependencies on other plugins' events
  const published = new Map<string, string>();
  ((m.event as Obj[] | undefined) ?? []).forEach((e, i) => {
    if (published.has(e.name as string)) push(CODES.badEvent, `event/${i}/name`, e.name as string);
    published.set(e.name as string, e.subject as string);
  });
  const depends = new Set<string>();
  const used = new Set<string>();
  const dependsList = (m.depends as Obj[] | undefined) ?? [];
  dependsList.forEach((d, i) => {
    const p = d.plugin as string;
    if (p === m.id || depends.has(p)) push(CODES.badDepends, `depends/${i}/plugin`, p);
    else if (!lowerBound(d.version as string)) push(CODES.badDepends, `depends/${i}/version`, "no lower bound");
    depends.add(p);
  });
  const evs = load().events;
  stages.forEach((st, i) => {
    (st.may_request as string[]).forEach((r, j) => {
      // a first-party stage requests other core stages by their exact names (54.25 §1)
      if (!subjects.has(r) && !trusted) push(CODES.badRequest, `stage/${i}/may_request/${j}`, r);
    });
    (st.trigger as Obj[]).forEach((t, j) => {
      const tpath = `stage/${i}/trigger/${j}`;
      if (("event" in t) === ("stage" in t)) {
        push(CODES.badTrigger, tpath, "event or stage");
        return;
      }
      if ("stage" in t) {
        const after = t.stage as string;
        if (!subjects.has(after)) push(CODES.badTrigger, `${tpath}/stage`, after);
        else if (subjects.get(after) !== st.subject) push(CODES.subjectMismatch, `${tpath}/stage`, after);
        return;
      }
      const ev = t.event as string;
      const path = `${tpath}/event`;
      if (ev.startsWith("plugin:")) {
        const publisher = ev.slice("plugin:".length).split("/")[0] ?? "";
        if (publisher === m.id) push(CODES.badTrigger, path, ev);
        else if (!depends.has(publisher)) push(CODES.badDepends, path, publisher);
        else used.add(publisher);
        return;
      }
      const e = evs.get(ev);
      if (!e || e.trigger === false) push(CODES.unknownEvent, path, ev);
      else if (e.subject !== st.subject) push(CODES.subjectMismatch, path, ev);
    });
    ((st.emits as string[] | undefined) ?? []).forEach((e, j) => {
      if (!published.has(e)) push(CODES.badEmit, `stage/${i}/emits/${j}`, e);
    });
  });
  dependsList.forEach((d, i) => {
    if (!used.has(d.plugin as string)) push(CODES.badDepends, `depends/${i}`, d.plugin as string);
  });
  (m.schedule as Obj[]).forEach((s, i) => {
    if (subjects.get(s.stage as string) !== "catalog") push(CODES.badSchedule, `schedule/${i}/stage`, s.stage as string);
  });
  // T1-T5: the trusted keys of Epic 62 (as Go's trusted.go)
  errs.push(...trustedRules(m, subjects));
  if (!files || errs.length) return errs;
  return errs.concat(packageRules(m, files), trustedPackageRules(m, files));
}

function readJson(files: Files, path: string): { found: boolean; value?: unknown } {
  const raw = files(path);
  if (raw === undefined) return { found: false };
  try {
    return { found: true, value: JSON.parse(typeof raw === "string" ? raw : new TextDecoder().decode(raw)) };
  } catch {
    return { found: true };
  }
}

function packageRules(m: Obj, files: Files): ManifestError[] {
  const errs: ManifestError[] = [];
  const push = (code: string, path: string, detail = "") => errs.push({ code, path, detail });
  const strs = m.strings as Obj;
  for (const lang of ["en", "ar"]) {
    const path = `i18n/${lang}.json`;
    const r = readJson(files, path);
    if (!r.found) {
      push(CODES.missingFile, "strings", path);
      continue;
    }
    if (typeOf(r.value) !== "object") {
      push(CODES.missingString, "strings", lang);
      continue;
    }
    const words = r.value as Obj;
    for (const [key, most] of [["name", MAX_NAME], ["summary", MAX_SUMMARY]] as const) {
      const w = words[strs[key] as string];
      if (typeof w !== "string" || w.trim() === "") push(CODES.missingString, `strings/${key}`, lang);
      else if ([...w].length > most) push(CODES.stringTooLong, `strings/${key}`, lang);
    }
  }
  ((m.event as Obj[] | undefined) ?? []).forEach((e, i) => {
    const path = e.payload as string;
    const r = readJson(files, path);
    if (!r.found) push(CODES.missingFile, `event/${i}/payload`, path);
    else if (typeOf(r.value) !== "object" || (r.value as Obj).type !== "object") {
      push(CODES.badEvent, `event/${i}/payload`, path);
    }
  });
  let props: Obj = {};
  const settings = m.settings as Obj | undefined;
  if (settings) {
    const path = settings.schema as string;
    const r = readJson(files, path);
    if (!r.found) push(CODES.missingFile, "settings/schema", path);
    else if (typeOf(r.value) !== "object") push(CODES.badSettings, "settings/schema", path);
    else {
      const p = (r.value as Obj).properties;
      props = typeOf(p) === "object" ? (p as Obj) : {};
    }
  }
  (m.schedule as Obj[]).forEach((s, i) => {
    const field = s.every_minutes_setting as string;
    const path = `schedule/${i}/every_minutes_setting`;
    if (!settings) {
      push(CODES.badSchedule, path, "no settings");
      return;
    }
    const p = props[field];
    if (typeOf(p) !== "object") {
      push(CODES.badSchedule, path, field);
      return;
    }
    const low = (p as Obj).minimum;
    if ((p as Obj).type !== "integer" || typeof low !== "number" || low < 15) push(CODES.badSchedule, path, field);
  });
  return errs;
}

// --- Epic 62 story 62.01: screens, actions, data (Go's screen.go and trusted.go) ---------

/** The size limit of one screen document, and its longest string in characters. */
export const MAX_SCREEN_BYTES = 64 << 10;
export const MAX_SCREEN_TEXT = 200;
/** The size limit of an action's input schema. */
export const MAX_ACTION_INPUT = 16 << 10;

const SOURCE_NAME = "^[a-z][a-z0-9_]{0,31}$";
const FIELD_NAME = "^[A-Za-z_][A-Za-z0-9_]{0,63}$";
const STATEMENT_NAME = "^[a-z][a-z0-9_]*(\\.[a-z0-9_]+)*$";
const LIBRARIES_SCOPE = "^libraries \\$[1-9][0-9]*$";
// the range form of a paged delete (README §6.1; story 62.05: the IN (SELECT … LIMIT $1)
// form plans a hash semi join over a scan of the whole table on Postgres 17)
const N = "([a-z][a-z0-9_]*)";
const DELETE =
  `^DELETE FROM ${N} WHERE ${N} > \\$2 AND ${N} <= \\( ?SELECT ${N} FROM \\( ?SELECT ${N} ` +
  `FROM ${N} WHERE ${N} > \\$2 ORDER BY ${N} LIMIT \\$1 ?\\) (?:AS )?[a-z][a-z0-9_]* ` +
  `ORDER BY ${N} DESC LIMIT 1 ?\\) RETURNING ${N}$`;
const DELETE_GROUPED =
  `^DELETE FROM ${N} WHERE ${N} = \\$3 AND ${N} > \\$2 AND ${N} <= \\( ?SELECT ${N} FROM ` +
  `\\( ?SELECT ${N} FROM ${N} WHERE ${N} = \\$3 AND ${N} > \\$2 ORDER BY ${N} LIMIT \\$1 ?\\) ` +
  `(?:AS )?[a-z][a-z0-9_]* ORDER BY ${N} DESC LIMIT 1 ?\\) RETURNING ${N}$`;

/** What a screen may name outside itself: its plugin's actions and screens, and its own
 * path's parameters (/review/studio/:videoId has videoId). */
export interface ScreenContext {
  actions: Set<string>;
  screens: Set<string>;
  params: Set<string>;
}

let screenData: {
  root: SchemaNode;
  source: SchemaNode;
  blocks: Record<string, SchemaNode>;
  keys: Record<string, string[]>;
  routes: Record<string, { prefixes?: string[]; replaces_core?: string[] }>;
  hostOps: Set<string>;
  coreRoutes: string[];
} | null = null;

function screens() {
  if (screenData) return screenData;
  const doc = JSON.parse(screenSchema) as Record<string, unknown>;
  const root: Record<string, unknown> = {};
  for (const [k, v] of Object.entries(doc)) if (!k.startsWith("x-")) root[k] = v;
  const blocks = doc["x-blocks"] as Record<string, SchemaNode>;
  const checkKeywords = (n: SchemaNode) => {
    for (const k of Object.keys(n)) {
      if (!KEYWORDS.has(k)) throw new Error(`screen schema keyword ${k} is not read by the validators`);
    }
    for (const c of Object.values(n.properties ?? {})) checkKeywords(c);
    if (n.items) checkKeywords(n.items);
  };
  for (const n of [root as SchemaNode, doc["x-source"] as SchemaNode, ...Object.values(blocks)]) checkKeywords(n);
  screenData = {
    root: root as SchemaNode,
    source: doc["x-source"] as SchemaNode,
    blocks,
    keys: doc["x-keys"] as Record<string, string[]>,
    routes: JSON.parse(screenRoutes),
    hostOps: new Set((JSON.parse(hostOps).ops as { name: string }[]).map((o) => o.name)),
    coreRoutes: JSON.parse(coreRoutes).routes as string[],
  };
  return screenData;
}

/** Whether hostops.json lists the op. */
export function hostOpKnown(op: string): boolean {
  return screens().hostOps.has(op);
}

/** JSON as the manifest's own types: whole numbers are integers (bigint), as in the other
 * three validators. */
function fromJson(v: unknown): Json {
  if (typeof v === "number") return Number.isInteger(v) ? BigInt(v) : v;
  if (Array.isArray(v)) return v.map(fromJson);
  if (v !== null && typeof v === "object") {
    const o: Obj = {};
    for (const [k, x] of Object.entries(v)) o[k] = fromJson(x);
    return o;
  }
  return v as Json;
}

function walkStrings(v: Json, path: string, fn: (path: string, s: string) => void): void {
  if (typeof v === "string") fn(path, v);
  else if (Array.isArray(v)) v.forEach((x, i) => walkStrings(x, join(path, String(i)), fn));
  else if (typeOf(v) === "object") {
    for (const k of Object.keys(v as Obj).sort(byCodeUnits)) walkStrings((v as Obj)[k] as Json, join(path, k), fn);
  }
}

function validBinding(s: string, kinds: Map<string, string>, filters: Set<string>, params: Set<string>): boolean {
  const parts = s.slice(1).split(".");
  const field = (ps: string[]) => ps.length >= 1 && ps.length <= 3 && ps.every((p) => matches(FIELD_NAME, p));
  switch (parts[0]) {
    case "param":
      return parts.length === 2 && params.has(parts[1] as string);
    case "filter":
      return parts.length === 2 && filters.has(parts[1] as string);
    case "sel": {
      if (parts.length < 3) return false;
      const k = kinds.get(parts[1] as string);
      if (parts.length === 3 && parts[2] === "changed") return k === "transcript_line";
      return (k === "queue" || k === "table" || k === "lines") && field(parts.slice(2));
    }
    case "checked": {
      const k = kinds.get(parts[1] as string);
      return parts.length === 2 && (k === "table" || k === "lines");
    }
    case "value": {
      const k = kinds.get(parts[1] as string);
      return parts.length === 2 && (k === "transcript_line" || k === "form");
    }
    case "row":
    case "result":
      return field(parts.slice(1));
  }
  return false;
}

function asScreenErrors(errs: ManifestError[]): ManifestError[] {
  return errs.map((e) => ({
    code: CODES.badScreen,
    path: e.path,
    detail: e.code === CODES.badScreen ? e.detail : `${e.code} ${e.detail}`.trim(),
  }));
}

/** Check one screen@1 document against its plugin (Go's CheckScreen, check for check):
 * the i18n keys it names (sorted, once each) and every refusal, each manifest_bad_screen
 * with the path inside the document and a detail. */
export function checkScreen(raw: Uint8Array | string, ctx: ScreenContext): { keys: string[]; errors: ManifestError[] } {
  const d = screens();
  const bad = (path: string, detail: string): ManifestError => ({ code: CODES.badScreen, path, detail });
  const bytes = typeof raw === "string" ? new TextEncoder().encode(raw) : raw;
  if (bytes.length > MAX_SCREEN_BYTES) return { keys: [], errors: [bad("", "size")] };
  let doc: Obj;
  try {
    doc = fromJson(JSON.parse(new TextDecoder("utf-8", { fatal: true, ignoreBOM: false }).decode(bytes))) as Obj;
  } catch {
    return { keys: [], errors: [bad("", "not JSON")] };
  }
  const errs: ManifestError[] = [];
  check(d.root, doc, "", CODES.badScreen, errs, true);
  if (errs.length) return { keys: [], errors: asScreenErrors(errs) };
  const sources = (typeOf(doc.sources) === "object" ? doc.sources : {}) as Obj;
  const sourceNames = Object.keys(sources).sort(byCodeUnits);
  for (const name of sourceNames) {
    if (!matches(SOURCE_NAME, name)) {
      errs.push(bad(join("sources", name), "name"));
      continue;
    }
    check(d.source, sources[name] as Json, join("sources", name), CODES.badScreen, errs, true);
  }
  const blocks = doc.blocks as Obj[];
  const kinds = new Map<string, string>();
  blocks.forEach((b, i) => {
    const path = `blocks/${i}`;
    check(d.blocks[b.type as string] as SchemaNode, b, path, CODES.badScreen, errs, true);
    if (kinds.has(b.id as string)) errs.push(bad(`${path}/id`, `duplicate ${b.id as string}`));
    kinds.set(b.id as string, b.type as string);
  });
  if (errs.length) return { keys: [], errors: asScreenErrors(errs) };
  walkStrings(doc, "", (path, s) => {
    if ([...s].length > MAX_SCREEN_TEXT) errs.push(bad(path, "length"));
    else if ([...s].some((c) => (c.codePointAt(0) as number) < 0x20 || c.codePointAt(0) === 0x7f)) {
      errs.push(bad(path, "control character"));
    }
  });
  const keys = new Set<string>();
  const filters = new Set<string>();
  const action = (path: string, a: Json | undefined) => {
    if (typeof a === "string" && !ctx.actions.has(a)) errs.push(bad(path, `action ${a}`));
  };
  for (const name of sourceNames) action(`${join("sources", name)}/action`, (sources[name] as Obj).action);
  const reserved = new Set<string>(d.keys["*"] ?? []);
  const buttons: [string, Obj][] = [];
  const options = (path: string, f: Obj) => {
    if (typeof f.label === "string") keys.add(f.label);
    const opts = f.options as string[][] | undefined;
    if ((f.kind === "select") !== (opts !== undefined)) errs.push(bad(path, "options only on a select"));
    for (const o of opts ?? []) keys.add(o[1] as string);
  };
  blocks.forEach((b, i) => {
    const path = `blocks/${i}`;
    const typ = b.type as string;
    for (const k of d.keys[typ] ?? []) reserved.add(k);
    if (typeof b.source === "string" && !(b.source in sources)) errs.push(bad(`${path}/source`, `source ${b.source}`));
    if (typeOf(b.clip) === "object") action(`${path}/clip/action`, (b.clip as Obj).action);
    if (typ === "filters") {
      (b.fields as Obj[]).forEach((f, j) => {
        filters.add(f.key as string);
        options(`${path}/fields/${j}`, f);
      });
    } else if (typ === "form") {
      (b.fields as Obj[]).forEach((f, j) => options(`${path}/fields/${j}`, f));
      buttons.push([`${path}/submit`, b.submit as Obj]);
    } else if (typ === "table") {
      (b.columns as Obj[]).forEach((c, j) => {
        const cpath = `${path}/columns/${j}`;
        keys.add(c.label as string);
        const hasClip = typeOf(c.clip) === "object";
        if ((c.kind === "clip") !== hasClip || (c.kind !== "clip" && !("value" in c))) {
          errs.push(bad(cpath, "a clip column has a clip, any other a value"));
        }
        if (hasClip) action(`${cpath}/clip/action`, (c.clip as Obj).action);
      });
      ((b.buttons as Obj[] | undefined) ?? []).forEach((x, j) => buttons.push([`${path}/buttons/${j}`, x]));
    } else if (typ === "actions") {
      (b.buttons as Obj[]).forEach((x, j) => buttons.push([`${path}/buttons/${j}`, x]));
    } else if (typ === "word_picker") {
      if (kinds.get(b.for as string) !== "transcript_line") {
        errs.push(bad(`${path}/for`, `not a transcript_line: ${b.for as string}`));
      }
    } else if (typ === "notice") {
      keys.add(b.text as string);
    }
  });
  keys.add(doc.title as string);
  const taken = new Set<string>();
  for (const [path, btn] of buttons) {
    keys.add(btn.label as string);
    if (typeof btn.confirm === "string") keys.add(btn.confirm);
    const n = ["action", "fix", "navigate"].filter((k) => k in btn).length;
    if (n !== 1 || (!("action" in btn) && ("then" in btn || "args" in btn))) {
      errs.push(bad(path, "one of action, fix or navigate"));
    }
    action(`${path}/action`, btn.action);
    if (typeOf(btn.fix) === "object") {
      const line = (btn.fix as Obj).line as string;
      if (kinds.get(line) !== "transcript_line") errs.push(bad(`${path}/fix/line`, `not a transcript_line: ${line}`));
    }
    if (typeof btn.navigate === "string" && !ctx.screens.has(btn.navigate)) {
      errs.push(bad(`${path}/navigate`, `screen ${btn.navigate}`));
    }
    if (typeof btn.then === "string" && btn.then.startsWith("navigate:")) {
      const target = btn.then.slice("navigate:".length);
      if (!ctx.screens.has(target)) errs.push(bad(`${path}/then`, `screen ${target}`));
    }
    if (typeof btn.key === "string") {
      if (reserved.has(btn.key) || taken.has(btn.key)) errs.push(bad(`${path}/key`, `key clash ${btn.key}`));
      taken.add(btn.key);
    }
  }
  walkStrings(doc, "", (path, s) => {
    if (/^\$[a-z]/.test(s) && !validBinding(s, kinds, filters, ctx.params)) errs.push(bad(path, `binding ${s}`));
  });
  if (errs.length) return { keys: [], errors: errs };
  return { keys: [...keys].sort(byCodeUnits), errors: [] };
}

/** A route with its parameters unnamed (/review/studio/:videoId is /review/studio/:). */
function routeKey(p: string): string {
  return p
    .split("/")
    .map((s) => (s.startsWith(":") ? ":" : s))
    .join("/");
}

function coreRouteOf(path: string): string {
  const key = routeKey(path);
  for (const r of screens().coreRoutes) {
    if (r.endsWith("/*")) {
      const base = routeKey(r.slice(0, -2));
      if (key === base || key.startsWith(`${base}/`)) return r;
      continue;
    }
    if (routeKey(r) === key) return r;
  }
  return "";
}

function strs(v: Json | undefined): string[] {
  return Array.isArray(v) ? (v.filter((x) => typeof x === "string") as string[]) : [];
}

function objs(v: Json | undefined): Obj[] {
  return Array.isArray(v) ? (v as Obj[]) : [];
}

/** T1-T5 (Go's trustedRules). */
function trustedRules(m: Obj, subjects: Map<string, string>): ManifestError[] {
  const t = m.trusted as Obj | undefined;
  if (!t) return [];
  const errs: ManifestError[] = [];
  const push = (code: string, path: string, detail: string) => errs.push({ code, path, detail });
  const d = screens();
  const declared = strs(t.host_ops);
  declared.forEach((op, i) => {
    if (!d.hostOps.has(op)) push(CODES.badAction, `trusted/host_ops/${i}`, op);
  });
  const actions = new Set<string>();
  objs(t.action).forEach((a, i) => {
    const base = `trusted/action/${i}`;
    const name = a.name as string;
    if (actions.has(name)) push(CODES.badAction, `${base}/name`, name);
    actions.add(name);
    if (a.kind === "statement") {
      if (!("statement" in a) || "op" in a) push(CODES.badAction, `${base}/statement`, "kind statement");
    } else if (a.kind === "host") {
      if (!("op" in a) || "statement" in a) push(CODES.badAction, `${base}/op`, "kind host");
      else if (!declared.includes(a.op as string)) push(CODES.badAction, `${base}/op`, a.op as string);
    }
  });
  objs(t.action).forEach((a, i) => {
    const u = a.undo;
    if (typeof u === "string" && (!actions.has(u) || u === a.name)) push(CODES.badAction, `trusted/action/${i}/undo`, u);
  });
  const route = d.routes[m.id as string];
  const replaces = new Set((route?.replaces_core ?? []).map(routeKey));
  const ids = new Set<string>();
  const paths = new Set<string>();
  objs(t.screen).forEach((sc, i) => {
    const base = `trusted/screen/${i}`;
    const id = sc.id as string;
    const path = sc.path as string;
    if (ids.has(id)) push(CODES.badScreen, `${base}/id`, id);
    ids.add(id);
    if (paths.has(routeKey(path))) push(CODES.badScreen, `${base}/path`, path);
    paths.add(routeKey(path));
    const under = (route?.prefixes ?? []).some((p) => path === p || path.startsWith(`${p}/`));
    if (!route || !under) {
      push(CODES.badScreen, `${base}/path`, path);
      return;
    }
    const core = coreRouteOf(path);
    if (core && !replaces.has(routeKey(path))) push(CODES.badScreen, `${base}/path`, core);
  });
  if (typeOf(t.catchup) === "object") {
    const c = t.catchup as Obj;
    for (const stage of Object.keys(c).sort(byCodeUnits)) {
      const path = `trusted/catchup/${stage}`;
      if (!subjects.has(stage)) {
        push(CODES.invalid, path, stage);
        continue;
      }
      const v = c[stage];
      if (typeof v !== "string" || [...v].length > 128 || !matches(STATEMENT_NAME, v)) {
        push(CODES.invalid, path, "statement");
      }
    }
  }
  const writes = new Set(strs(((t.db as Obj | undefined) ?? {}).write));
  const owns = strs(t.owns);
  owns.forEach((o, i) => {
    if (!writes.has(o)) push(CODES.badData, `trusted/owns/${i}`, o);
  });
  const count = new Map<string, number>();
  const cats = new Set<string>();
  objs(t.data).forEach((dc, i) => {
    const base = `trusted/data/${i}`;
    if (cats.has(dc.id as string)) push(CODES.badData, `${base}/id`, dc.id as string);
    cats.add(dc.id as string);
    const tables = strs(dc.tables);
    tables.forEach((tb, j) => {
      if (!owns.includes(tb)) push(CODES.badData, `${base}/tables/${j}`, tb);
      count.set(tb, (count.get(tb) ?? 0) + 1);
    });
    strs(dc.estimate).forEach((e, j) => {
      if (!tables.includes(e)) push(CODES.badData, `${base}/estimate/${j}`, e);
    });
    if (("groups" in dc) !== ("group_key" in dc)) push(CODES.badData, `${base}/group_key`, "groups and group_key");
    else if (typeof dc.group_key === "string" && !tables.includes(dc.group_key.split(".")[0] as string)) {
      push(CODES.badData, `${base}/group_key`, dc.group_key);
    }
  });
  owns.forEach((o, i) => {
    if ((count.get(o) ?? 0) !== 1) push(CODES.badData, `trusted/owns/${i}`, o);
  });
  return errs;
}

/** One queries/<name>.sql as the package rules read it: its header, and its text with
 * every run of white space one space. */
interface StatementFile {
  mode: string;
  scope: string;
  tables: string[];
  text: string;
}

function readStatement(files: Files, name: string): StatementFile | undefined {
  const raw = files(`queries/${name}.sql`);
  if (raw === undefined) return undefined;
  const lines = (typeof raw === "string" ? raw : new TextDecoder().decode(raw)).split("\n");
  const st: StatementFile = { mode: "", scope: "", tables: [], text: "" };
  let i = 0;
  for (; i < lines.length; i++) {
    const line = (lines[i] as string).trim();
    if (!line.startsWith("--")) break;
    const rest = line.slice(2);
    const at = rest.indexOf(":");
    if (at < 0) continue;
    const k = rest.slice(0, at).trim();
    const v = rest.slice(at + 1).trim();
    if (k === "mode") st.mode = v;
    else if (k === "scope") st.scope = v;
    else if (k === "tables") {
      st.tables = v
        .split(",")
        .map((x) => x.trim().replace(/\*$/, ""))
        .filter((x) => x !== "");
    }
  }
  const text = lines
    .slice(i)
    .join("\n")
    .split(/\s+/)
    .filter((x) => x !== "")
    .join(" ");
  st.text = text.endsWith(";") ? text.slice(0, -1) : text;
  return st;
}

function hasScope(st: StatementFile, pattern: string, exact: string): boolean {
  return st.scope
    .split(",")
    .map((x) => x.trim())
    .some((x) => (pattern !== "" && matches(pattern, x)) || (exact !== "" && x === exact));
}

/** The table a delete statement pages through, "" when it is not the template (its range
 * form, Go's pagedDelete). */
function pagedDelete(text: string, grouped: boolean): string {
  const g = new RegExp(grouped ? DELETE_GROUPED : DELETE, "u").exec(text);
  if (!g) return "";
  const [tables, group, keys] = grouped
    ? [[1, 7], [2, 8], [3, 4, 5, 6, 9, 10, 11, 12]]
    : [[1, 6], [0, 0], [2, 3, 4, 5, 7, 8, 9, 10]];
  const c = (i: number | undefined): string => (i === undefined ? "" : (g[i] ?? ""));
  if (c(tables[0]) !== c(tables[1]) || c(group[0]) !== c(group[1])) return "";
  if (keys.some((i) => c(i) !== c(keys[0]))) return "";
  return c(1);
}

/** T6-T10 (Go's trustedPackageRules). */
function trustedPackageRules(m: Obj, files: Files): ManifestError[] {
  const t = m.trusted as Obj | undefined;
  if (!t) return [];
  const errs: ManifestError[] = [];
  const push = (code: string, path: string, detail: string) => errs.push({ code, path, detail });
  const words: Record<string, Obj> = {};
  for (const lang of ["en", "ar"]) {
    const r = readJson(files, `i18n/${lang}.json`);
    if (r.found && typeOf(r.value) === "object") words[lang] = r.value as Obj;
  }
  const need = (key: string, path: string) => {
    for (const lang of ["en", "ar"]) {
      const w = words[lang]?.[key];
      if (typeof w !== "string" || w.trim() === "") push(CODES.missingString, path, lang);
    }
  };
  const actions = new Set<string>();
  objs(t.action).forEach((a, i) => {
    const base = `trusted/action/${i}`;
    actions.add(a.name as string);
    const input = a.input as string;
    const raw = files(input);
    if (raw === undefined) push(CODES.missingFile, `${base}/input`, input);
    else if ((typeof raw === "string" ? new TextEncoder().encode(raw) : raw).length > MAX_ACTION_INPUT) {
      push(CODES.badAction, `${base}/input`, "size");
    } else {
      const r = readJson(files, input);
      if (typeOf(r.value) !== "object") push(CODES.badAction, `${base}/input`, input);
    }
    if (typeof a.confirm === "string") need(a.confirm, `${base}/confirm`);
    if (typeof a.statement !== "string") return;
    const st = readStatement(files, a.statement);
    if (!st || (st.mode !== "read" && st.mode !== "write")) push(CODES.badAction, `${base}/statement`, a.statement);
    else if (a.role === "reviewer" && st.mode === "read" && !hasScope(st, LIBRARIES_SCOPE, "")) {
      push(CODES.badAction, `${base}/statement`, a.statement);
    }
  });
  const screenIds = new Set(objs(t.screen).map((x) => x.id as string));
  objs(t.screen).forEach((sc, i) => {
    const base = `trusted/screen/${i}`;
    if (typeOf(sc.nav) === "object") need((sc.nav as Obj).label as string, `${base}/nav/label`);
    const file = sc.file as string;
    const raw = files(file);
    if (raw === undefined) {
      push(CODES.missingFile, `${base}/file`, file);
      return;
    }
    const params = new Set(
      (sc.path as string)
        .split("/")
        .filter((x) => x.startsWith(":"))
        .map((x) => x.slice(1)),
    );
    const r = checkScreen(raw, { actions, screens: screenIds, params });
    for (const e of r.errors) push(CODES.badScreen, `${base}/file`, `${e.path} ${e.detail}`.trim());
    for (const k of r.keys) need(k, `${base}/file`);
  });
  objs(t.data).forEach((dc, i) => {
    const base = `trusted/data/${i}`;
    for (const k of ["label", "what", "on_delete"]) need(dc[k] as string, `${base}/${k}`);
    for (const k of ["count", "examples", "groups"]) {
      const name = dc[k];
      if (typeof name !== "string") continue;
      const st = readStatement(files, name);
      if (!st || st.mode !== "read") push(CODES.badData, `${base}/${k}`, name);
    }
    const tables = strs(dc.tables);
    const covered = new Set<string>();
    strs(dc.delete).forEach((name, j) => {
      const path = `${base}/delete/${j}`;
      const names = "groups" in dc ? [name, `${name}_group`] : [name];
      names.forEach((sn, n) => {
        const st = readStatement(files, sn);
        if (
          !st ||
          st.mode !== "write" ||
          !hasScope(st, "", "inventory") ||
          st.tables.length !== 1 ||
          !tables.includes(st.tables[0] as string) ||
          pagedDelete(st.text, n === 1) !== st.tables[0]
        ) {
          push(CODES.badData, path, sn);
          return;
        }
        covered.add(st.tables[0] as string);
      });
    });
    for (const tb of tables) if (!covered.has(tb)) push(CODES.badData, `${base}/tables`, tb);
  });
  if (typeOf(t.catchup) === "object") {
    const c = t.catchup as Obj;
    for (const stage of Object.keys(c).sort(byCodeUnits)) {
      const name = c[stage] as string;
      const st = readStatement(files, name);
      if (!st || st.mode !== "read") push(CODES.invalid, `trusted/catchup/${stage}`, name);
    }
  }
  return errs;
}
