// Every value of Maktaba's own review screens that a person can see has words, in English and
// Arabic: a state, a scope, a reason or a suggestion's source is never shown as the identifier
// the home keeps it under. The values are read where they are made (the tables' CHECKs, the
// word check's codes, a fix run's states), and each place a screen shows a value must be
// listed here as one of a set of values or as text, so a new one fails until it is.
import { screen as page } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { renderBlock, scopeOf } from "../../test/screenBlock";
import { Header } from "./blocks/Header";
import { Kv } from "./blocks/PanelBlocks";
import { Queue } from "./blocks/Queue";
import { Table } from "./blocks/Table";
import { TranscriptLine } from "./blocks/TranscriptLine";
import { WordPicker } from "./blocks/WordPicker";
import { readable } from "./context";
import type { HeaderBlock, KvBlock, QueueBlock, ScreenDocument, TableBlock } from "./types";

const FS = "node:fs";
const { readFileSync, readdirSync } = (await import(/* @vite-ignore */ FS)) as {
  readFileSync: (path: string, encoding: "utf8") => string;
  readdirSync: (path: string) => string[];
};
const REPO = ".."; // vitest runs in web/
const ROOT = `${REPO}/plugins/first-party/review`;
const text = (path: string) => readFileSync(`${REPO}/${path}`, "utf8");

const LANGS = ["en", "ar"] as const;
type Lang = (typeof LANGS)[number];
const WORDS = Object.fromEntries(
  LANGS.map((l) => [l, JSON.parse(readFileSync(`${ROOT}/i18n/${l}.json`, "utf8"))])
) as Record<Lang, Record<string, string>>;

const SCREENS: Record<string, ScreenDocument> = Object.fromEntries(
  readdirSync(`${ROOT}/ui/screens`)
    .filter((f) => f.endsWith(".json"))
    .map((f) => [
      f.replace(/\.json$/, ""),
      JSON.parse(readFileSync(`${ROOT}/ui/screens/${f}`, "utf8")) as ScreenDocument,
    ])
);

const quoted = (s: string, q: string) =>
  [...s.matchAll(new RegExp(`${q}([a-z_]+)${q}`, "g"))].map((m) => m[1]!);

/** The values a table's CHECK allows a column. */
function check(migration: string, table: string, column: string): string[] {
  const sql = text(`shared/db/migrations/${migration}`);
  const body = new RegExp(`CREATE TABLE IF NOT EXISTS ${table} \\(([\\s\\S]*?)\\n\\);`).exec(sql);
  const list = new RegExp(`CHECK \\(${column} IN \\(([^)]*)\\)`).exec(body?.[1] ?? "");
  return quoted(list?.[1] ?? "", "'");
}

/** A tuple of codes in the word check's settings. */
function codes(name: string): string[] {
  const py = text("pipeline/src/maktaba_pipeline/word_review/settings.py");
  return quoted(
    new RegExp(`^${name}: tuple\\[str, \\.\\.\\.\\] = \\(([^)]*)\\)`, "m").exec(py)?.[1] ?? "",
    '"'
  );
}

const VALUES = {
  scope: check("0242_ml_training.sql", "correction_rules", "scope"),
  ruleAction: check("0242_ml_training.sql", "correction_rules", "action"),
  vocabKind: check("0188_vocabulary.sql", "vocabulary", "kind"),
  setStatus: check("0242_ml_training.sql", "eval_sets", "status"),
  itemStatus: check("0242_ml_training.sql", "eval_items", "status"),
  runState: check("0248_fp_roles_review_fix.sql", "review_fix_runs", "state"),
  matchMode: check("0248_fp_roles_review_fix.sql", "review_fix_runs", "match_mode"),
  reason: codes("REASONS"),
  source: [
    ...codes("SOURCES"),
    // a correction rule's suggestion, made when a transcript is saved
    ...[...text("pipeline/src/maktaba_pipeline/transcript/rules.py").matchAll(/"source": "(\w+)"/g)]
      .map((m) => m[1]!)
      .filter((s, i, all) => all.indexOf(s) === i),
  ],
};
type Kind = keyof typeof VALUES;

/** Each place a screen shows a value that is one of a set: `<screen>/<block>/<field>`. */
const CODED: Record<string, Kind> = {
  "eval/q/status": "itemStatus",
  "rules/t/scope": "scope",
  "rules/t/action": "ruleAction",
  "runs/t/state": "runState",
  "runs/k/state": "runState",
  "runs/k/match_mode": "matchMode",
  "studio/sets/status": "setStatus",
  "vocabulary/t/kind": "vocabKind",
};

/** A language's code, shown as its name in the person's language. */
const LANGUAGE = new Set(["studio/sets/language", "vocabulary/t/language"]);

/** What people wrote or said, names, and counts: shown as they are. */
const PLAIN = new Set([
  "history/t/user",
  "history/t/before",
  "history/t/after",
  "queue/ctx/before",
  "queue/ctx/after",
  "queue/ctx/verse.label_ar",
  "queue/ctx/verse.label_en",
  "queue/ctx/verse.expected",
  "rules/t/wrong",
  "rules/t/right_text",
  "runs/t/change",
  "runs/t/library",
  "runs/t/created_by",
  "runs/c/library",
  "runs/k/change",
  "runs/k/videos_total",
  "runs/k/applied",
  "runs/k/skipped_stale",
  "runs/k/undone",
  "runs/k/undo_skipped",
  "runs/k/error",
  "studio/sets/name",
  "studio_video/ctx/before",
  "studio_video/ctx/after",
  "vocabulary/t/term",
]);

/** Every place a screen shows a row's value as text or as a badge, and its word's prefix. */
function places(): Array<{ at: string; prefix: string; badge: boolean }> {
  const out: Array<{ at: string; prefix: string; badge: boolean }> = [];
  const row = (v: string | undefined) => (v ?? "").replace(/^\$row\./, "");
  for (const [id, doc] of Object.entries(SCREENS))
    for (const b of doc.blocks) {
      if (b.type === "table") {
        for (const c of b.columns)
          if (c.kind === "badge" || c.kind === "text")
            out.push({
              at: `${id}/${b.id}/${row(c.value)}`,
              prefix: "badge",
              badge: c.kind === "badge",
            });
      } else if (b.type === "queue" && b.badge)
        out.push({ at: `${id}/${b.id}/${row(b.badge)}`, prefix: "badge", badge: true });
      else if (b.type === "kv")
        for (const f of b.fields)
          out.push({ at: `${id}/${b.id}/${f}`, prefix: `kv.${f}`, badge: false });
      else if (b.type === "badges" || b.type === "text")
        out.push({ at: `${id}/${b.id}/${b.field}`, prefix: "", badge: true });
    }
  return out;
}

/** The words a person reads: there, not the key and, in Arabic, Arabic (a product's name aside). */
function missing(keys: string[]): string[] {
  const out: string[] = [];
  for (const l of LANGS)
    for (const k of keys) {
      const w = WORDS[l][k];
      if (!w || w === k || w.includes("_")) out.push(`${l}: ${k}`);
      else if (l === "ar" && w !== "Whisper" && !/[\u0600-\u06ff]/.test(w)) out.push(`${l}: ${k}`);
    }
  return out;
}

const scope = (lang: Lang) =>
  scopeOf({
    word: (k) => WORDS[lang][k] || k,
    wordOr: (k, f) => WORDS[lang][k] || f,
    hasWords: (p) => Object.keys(WORDS[lang]).some((k) => k.startsWith(p)),
  });
const block = <T,>(screen: string, id: string) =>
  SCREENS[screen]!.blocks.find((b) => b.id === id) as T;
const LIST = { index: 0, onSelect: () => {}, more: false, loading: false, onMore: () => {} };

afterEach(() => localStorage.clear());

describe("the review screens' values", () => {
  it("are read from where they are made", () => {
    for (const [kind, values] of Object.entries(VALUES))
      expect(values.length, kind).toBeGreaterThan(1);
    expect(VALUES.source).toContain("correction_rule");
  });

  it("are each listed as one of a set, a language or text", () => {
    const shown = places();
    const at = shown.map((p) => p.at);
    expect(at.filter((p) => !(p in CODED) && !LANGUAGE.has(p) && !PLAIN.has(p))).toEqual([]);
    // a badge is always one of a set
    expect(shown.filter((p) => p.badge && !(p.at in CODED)).map((p) => p.at)).toEqual([]);
    // and nothing here outlives its place on a screen
    expect([...Object.keys(CODED), ...LANGUAGE, ...PLAIN].filter((p) => !at.includes(p))).toEqual(
      []
    );
  });

  it("have words in English and Arabic", () => {
    const keys = places().flatMap((p) =>
      p.at in CODED ? VALUES[CODED[p.at]!].map((v) => `${p.prefix}.${v}`) : []
    );
    keys.push(...VALUES.reason.map((v) => `reason.${v}`));
    keys.push(...VALUES.source.map((v) => `source.${v}`));
    expect(missing([...new Set(keys)])).toEqual([]);
  });

  it("have named counts, fields and choices", () => {
    const keys: string[] = [];
    for (const doc of Object.values(SCREENS))
      for (const b of doc.blocks) {
        if (b.type === "header") keys.push(...b.fields.map((f) => `header.${f}`));
        if (b.type === "kv") keys.push(...b.fields.map((f) => (f.includes(".") ? f : `kv.${f}`)));
        if (b.type === "filters" || b.type === "form")
          for (const f of b.fields) keys.push(f.label, ...(f.options ?? []).map((o) => o[1]));
        if (b.type === "table") keys.push(...b.columns.map((c) => c.label));
      }
    expect(missing([...new Set(keys)])).toEqual([]);
  });
});

describe.each(LANGS)("the blocks draw the words (%s)", (lang) => {
  const w = (k: string) => WORDS[lang][k]!;
  const draw = (ui: Parameters<typeof renderBlock>[0]) =>
    renderBlock(ui, { lang, scope: scope(lang) }).container;

  it("in the header's counts", () => {
    const c = draw(<Header block={block<HeaderBlock>("queue", "h")} record={{ open: 3 }} />);
    expect(c.querySelector("dt")!.textContent).toBe(w("header.open"));
  });

  it("in a suggestion's source and a flag's reasons", () => {
    const c = draw(
      <>
        <WordPicker
          block={{ type: "word_picker", id: "pick", for: "line", candidates: "" }}
          candidates={["dictionary", "vocabulary", "newer_source"].map((source) => ({
            text: "كلمة",
            source,
          }))}
          picked={-1}
          onPick={() => {}}
          dir="rtl"
        />
        <TranscriptLine
          block={{ type: "transcript_line", id: "line", text: "" }}
          source="قال كلمة"
          value="قال كلمة"
          onChange={() => {}}
          dir="rtl"
          flags={[{ char_start: 4, char_len: 4, reasons: ["previous_fix"] }]}
          changed={[]}
          field={{ current: null }}
          fixCaps={null}
          onReset={() => {}}
        />
      </>
    );
    expect([...c.querySelectorAll("small")].map((s) => s.textContent!.trim())).toEqual([
      w("source.dictionary"),
      w("source.vocabulary"),
      "Newer source",
    ]);
    expect(c.querySelector("[hidden]")!.textContent).toBe(w("reason.previous_fix"));
  });

  it("in a table's badges and languages", () => {
    const c = draw(
      <Table
        block={block<TableBlock>("vocabulary", "t")}
        rows={[
          { id: "1", term: "name", kind: "name", language: "ar", uses: 1 },
          { id: "2", term: "b", kind: "place_name", language: "not a code", uses: 1 },
        ]}
        {...LIST}
        checked={[]}
        onToggle={() => {}}
      />
    );
    const cells = [...c.querySelectorAll("tbody tr")].map((r) =>
      [...r.querySelectorAll("td")].slice(0, 3).map((d) => d.textContent)
    );
    const arabic = new Intl.DisplayNames([lang], { type: "language" }).of("ar");
    // what a person wrote stays as it is, whatever it reads
    expect(cells[0]).toEqual(["name", w("badge.name"), arabic]);
    // a newer plugin's value still reads as words
    expect(cells[1]).toEqual(["b", "Place name", "not a code"]);
  });

  it("in a list's badge", () => {
    draw(
      <Queue
        block={block<QueueBlock>("eval", "q")}
        rows={[
          { id: "1", current_text: "pending", status: "pending" },
          { id: "2", current_text: "b", status: "sent_back" },
        ]}
        {...LIST}
        label="x"
      />
    );
    const options = page.getAllByRole("option").map((o) => o.textContent);
    expect(options).toEqual([`pending${w("badge.pending")}`, "bSent back"]);
  });

  it("in a record's fields, and leaves its text alone", () => {
    const values = (record: Record<string, unknown>) =>
      [...draw(<Kv block={block<KvBlock>("runs", "k")} record={record} />).querySelectorAll("dd")]
        .slice(0, 3)
        .map((d) => d.textContent);
    expect(values({ change: "exact", match_mode: "exact", state: "undo_queued" })).toEqual([
      "exact",
      w("kv.match_mode.exact"),
      w("kv.state.undo_queued"),
    ]);
    expect(values({ change: "a_b", match_mode: "exact", state: "on_hold" })[0]).toBe("a_b");
    expect(values({ change: "a_b", match_mode: "exact", state: "on_hold" })[2]).toBe("On hold");
  });
});

describe("readable", () => {
  it("words an identifier and nothing else", () => {
    expect(readable("auto_apply")).toBe("Auto apply");
    expect(readable("open")).toBe("Open");
    expect(readable("قال_الشيخ")).toBe("قال_الشيخ");
    expect(readable("A note.")).toBe("A note.");
  });
});
