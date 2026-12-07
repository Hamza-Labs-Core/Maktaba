// The binding resolver (Epic 62 story 62.04, README §5.2). A binding path is the only
// dynamic part of a screen, a fixed grammar with no operators:
//
//   $param.<name>  $filter.<key>  $sel.<queue|table|lines>.<field>  $sel.<line>.changed
//   $checked.<table|lines>  $value.<transcript_line|form>  $row.<field>  $result.<field>
//
// where a field is at most three dotted names. Any other string, "$5 a month" or a path of
// another shape, is a literal: it is shown or sent as it is, never evaluated. A path that
// names nothing there yet (no selection, an empty filter) is absent, and an argument that
// is absent is left out of the call.
import type { ChangedSpan, Row } from "./types";

export interface BindContext {
  params?: Readonly<Record<string, string | undefined>>;
  filters?: Readonly<Record<string, unknown>>;
  /** The selected row of each queue, table and lines block. */
  sel?: Readonly<Record<string, Row | null | undefined>>;
  /** The changed spans of each transcript_line (diffSpans.ts). */
  changed?: Readonly<Record<string, ChangedSpan[]>>;
  /** The keys of the checked rows of each table and lines block. */
  checked?: Readonly<Record<string, unknown[]>>;
  /** A transcript_line's text, a form's values. */
  values?: Readonly<Record<string, unknown>>;
  row?: Row | null;
  result?: unknown;
}

export type Binding =
  | { root: "param" | "filter" | "checked" | "value"; name: string; path: [] }
  | { root: "sel"; name: string; path: string[] }
  | { root: "row" | "result"; name: ""; path: string[] };

const NAME = "[A-Za-z_][A-Za-z0-9_]{0,63}";
const FIELD = `${NAME}(?:\\.${NAME}){0,2}`;
const BLOCK = "[a-z][a-z0-9_-]{0,31}";
const PATTERNS: Array<[RegExp, (m: RegExpExecArray) => Binding]> = [
  [
    new RegExp(`^\\$(param|filter)\\.(${NAME})$`),
    (m) => ({ root: m[1] as "param" | "filter", name: m[2]!, path: [] }),
  ],
  [
    new RegExp(`^\\$(checked|value)\\.(${BLOCK})$`),
    (m) => ({ root: m[1] as "checked" | "value", name: m[2]!, path: [] }),
  ],
  [
    new RegExp(`^\\$sel\\.(${BLOCK})\\.(${FIELD})$`),
    (m) => ({ root: "sel", name: m[1]!, path: m[2]!.split(".") }),
  ],
  [
    new RegExp(`^\\$(row|result)\\.(${FIELD})$`),
    (m) => ({ root: m[1] as "row" | "result", name: "", path: m[2]!.split(".") }),
  ],
];

/** The binding a string is, or null when it is a literal. */
export function parseBinding(s: string): Binding | null {
  if (!/^\$[a-z]/.test(s)) return null;
  for (const [re, make] of PATTERNS) {
    const m = re.exec(s);
    if (m) return make(m);
  }
  return null;
}

const own = (o: unknown, k: string): unknown =>
  o !== null && typeof o === "object" && Object.prototype.hasOwnProperty.call(o, k)
    ? (o as Record<string, unknown>)[k]
    : undefined;

/** A dotted field of a value: own properties only, never a prototype's. */
export function field(v: unknown, path: readonly string[]): unknown {
  let at = v;
  for (const k of path) {
    at = own(at, k);
    if (at === undefined) return undefined;
  }
  return at;
}

function lookup(b: Binding, ctx: BindContext): unknown {
  switch (b.root) {
    case "param": {
      const v = own(ctx.params, b.name);
      return v === "" ? undefined : v;
    }
    case "filter": {
      const v = own(ctx.filters, b.name);
      return v === "" || v === null ? undefined : v;
    }
    case "checked":
      return own(ctx.checked, b.name);
    case "value":
      return own(ctx.values, b.name);
    case "sel":
      if (b.path.length === 1 && b.path[0] === "changed") {
        const spans = own(ctx.changed, b.name);
        if (spans !== undefined) return spans;
      }
      return field(own(ctx.sel, b.name), b.path);
    case "row":
      return field(ctx.row, b.path);
    case "result":
      return field(ctx.result, b.path);
  }
}

/** One value: a binding's value (undefined when absent), else the literal itself. */
export function bindValue(v: unknown, ctx: BindContext): unknown {
  if (typeof v === "string") {
    const b = parseBinding(v);
    return b ? lookup(b, ctx) : v;
  }
  if (Array.isArray(v)) return v.map((x) => bindValue(x, ctx)).filter((x) => x !== undefined);
  if (v !== null && typeof v === "object") return bindArgs(v as Record<string, unknown>, ctx);
  return v;
}

/** An action's arguments with every binding resolved; an absent one is left out. */
export function bindArgs(
  args: Readonly<Record<string, unknown>> | undefined,
  ctx: BindContext
): Record<string, unknown> {
  const out: Record<string, unknown> = {};
  if (!args) return out;
  for (const k of Object.keys(args)) {
    const v = bindValue(args[k], ctx);
    if (v !== undefined) out[k] = v;
  }
  return out;
}

/** A value as the text a block shows: a string or a finite number, else "". */
export function bindText(v: unknown, ctx: BindContext): string {
  const x = bindValue(v, ctx);
  if (typeof x === "string") return x;
  if (typeof x === "number" && Number.isFinite(x)) return String(x);
  return "";
}

/** A direction binding's value: "rtl" or "ltr" (anything else is the page's, "auto"). */
export function bindDir(v: unknown, ctx: BindContext): "rtl" | "ltr" | "auto" {
  const x = v === undefined ? undefined : bindValue(v, ctx);
  return x === "rtl" || x === "ltr" ? x : "auto";
}
