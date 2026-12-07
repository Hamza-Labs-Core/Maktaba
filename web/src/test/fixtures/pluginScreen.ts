// A plugin screen with every block (Epic 62 story 62.04's fixture), its words in English
// and Arabic, and a fake plugin API that answers its actions. Test data only.
import type {
  ScreenAnswer,
  ScreenDocument,
  ScreenEntry,
} from "../../components/PluginScreen/types";

export const PLUGIN = "tv.maktaba.review";

export const EVERY_BLOCK: ScreenDocument = {
  screen: 1,
  title: "screen.queue.title",
  layout: "workbench",
  sources: {
    items: { action: "flags.list", args: { status: "$filter.status" }, page: "cursor" },
    summary: { action: "flags.summary", args: {} },
    rows: { action: "rows.list", page: "cursor" },
    matches: { action: "similar.search", page: "cursor" },
  },
  blocks: [
    { type: "header", id: "h", source: "summary", fields: ["open", "today"] },
    {
      type: "filters",
      id: "f",
      fields: [
        {
          key: "status",
          kind: "select",
          label: "filter.status",
          options: [
            ["open", "status.open"],
            ["skipped", "status.skipped"],
          ],
        },
        { key: "q", kind: "search", label: "filter.search" },
      ],
    },
    { type: "notice", id: "n", text: "notice.keys", tone: "info" },
    {
      type: "queue",
      id: "q",
      source: "items",
      primary: "$row.original",
      secondary: "$row.video_title",
      dir: "$row.direction",
    },
    {
      type: "clip_player",
      id: "clip",
      clip: { action: "flags.clip", args: { flag: "$sel.q.id" } },
      rates: [0.75, 1, 1.25],
      loop: true,
      nudge_ms: 500,
      autoplay: false,
    },
    {
      type: "transcript_line",
      id: "line",
      text: "$sel.q.context",
      dir: "$sel.q.direction",
      flags: "$sel.q.span",
      editable: true,
    },
    { type: "word_picker", id: "pick", for: "line", candidates: "$sel.q.candidates" },
    {
      type: "actions",
      id: "a",
      buttons: [
        {
          label: "action.accept",
          action: "flags.resolve",
          key: "Enter",
          args: { flag: "$sel.q.id", text: "$value.line", changed: "$sel.line.changed" },
          then: "next",
          tone: "primary",
        },
        {
          label: "action.fix_everywhere",
          fix: { line: "line", library: "$sel.q.library_id" },
          key: "KeyF",
        },
        {
          label: "action.skip",
          action: "flags.skip",
          key: "KeyS",
          args: { flag: "$sel.q.id" },
          then: "next",
        },
      ],
    },
    {
      type: "table",
      id: "t",
      source: "rows",
      select: true,
      columns: [
        { label: "column.word", kind: "text", value: "$row.word" },
        { label: "column.count", kind: "number", value: "$row.count" },
        { label: "column.at", kind: "time", value: "$row.at" },
        { label: "column.state", kind: "badge", value: "$row.state" },
        {
          label: "column.clip",
          kind: "clip",
          clip: { action: "flags.clip", args: { flag: "$row.id" } },
        },
      ],
      buttons: [{ label: "action.skip", action: "flags.skip", args: { flag: "$row.id" } }],
    },
    {
      type: "lines",
      id: "ls",
      source: "matches",
      text: "$row.context",
      dir: "$row.direction",
      title: "$row.video_title",
      clip: { action: "flags.clip", args: { flag: "$row.id" } },
      select: true,
    },
    {
      type: "form",
      id: "fm",
      source: "summary",
      fields: [
        { key: "note", kind: "text", label: "field.text", required: true },
        { key: "mode", kind: "select", label: "field.mode", options: [["exact", "mode.exact"]] },
        { key: "on", kind: "switch", label: "field.on" },
      ],
      submit: {
        label: "action.save",
        action: "notes.save",
        args: { form: "$value.fm" },
        then: "stay",
      },
    },
    { type: "progress", id: "p", source: "summary", fields: ["done", "total"] },
    { type: "kv", id: "kv", source: "summary", fields: ["open", "today"] },
    { type: "badges", id: "bd", source: "summary", field: "badges" },
    { type: "text", id: "tx", source: "summary", field: "note" },
  ],
};

const EN: Record<string, string> = {
  "screen.queue.title": "Review queue",
  "filter.status": "Status",
  "filter.search": "Search",
  "status.open": "Open",
  "status.skipped": "Skipped",
  "notice.keys": "Press ? for the keys.",
  "action.accept": "Accept",
  "action.fix_everywhere": "Fix everywhere",
  "action.skip": "Skip",
  "action.save": "Save",
  "column.word": "Word",
  "column.count": "Count",
  "column.at": "When",
  "column.state": "State",
  "column.clip": "Clip",
  "field.text": "Note",
  "field.mode": "Matching",
  "field.on": "On",
  "mode.exact": "Exact",
  open: "Open",
  today: "Today",
  "confirm.skip": "Skip this word?",
};
const AR: Record<string, string> = {
  "screen.queue.title": "طابور المراجعة",
  "filter.status": "الحالة",
  "filter.search": "بحث",
  "status.open": "مفتوحة",
  "status.skipped": "متخطاة",
  "notice.keys": "اضغط ? لرؤية الاختصارات.",
  "action.accept": "قبول",
  "action.fix_everywhere": "صحّح في كل مكان",
  "action.skip": "تخطٍّ",
  "action.save": "حفظ",
  "column.word": "الكلمة",
  "column.count": "العدد",
  "column.at": "الوقت",
  "column.state": "الحالة",
  "column.clip": "المقطع",
  "field.text": "ملاحظة",
  "field.mode": "المطابقة",
  "field.on": "مفعّل",
  "mode.exact": "تامة",
  open: "مفتوحة",
  today: "اليوم",
  "confirm.skip": "أتتخطى هذه الكلمة؟",
};

export function screenAnswer(
  lang: "en" | "ar",
  doc: ScreenDocument = EVERY_BLOCK,
  over: Partial<ScreenAnswer> = {}
): ScreenAnswer {
  return {
    plugin: PLUGIN,
    name: lang === "ar" ? "المراجعة والتصحيح" : "Review & correct",
    id: "queue",
    path: "/review",
    role: "reviewer",
    version: "1.0.0",
    state: "on",
    lang,
    dir: lang === "ar" ? "rtl" : "ltr",
    document: doc,
    strings: lang === "ar" ? AR : EN,
    actions: { "flags.resolve": { undo: "flags.reopen" }, "fix.start": { undo: "fix.undo_run" } },
    ...over,
  };
}

/** Two flags: Arabic lines, one flagged word each, with candidates. */
export const FLAGS = [
  {
    id: "f1",
    original: "تيميه",
    video_title: "درس العقيدة",
    direction: "rtl",
    context: "قال ابن تيميه رحمه الله",
    span: { char_start: 8, char_len: 5, reasons: ["not_in_dictionary"] },
    candidates: ["تيمية", { text: "تيميّة", source: "dictionary" }],
    library_id: "lib-1",
  },
  {
    id: "f2",
    original: "<b>x</b>",
    video_title: "<i>title</i>",
    direction: "ltr",
    context: "a line with <b>x</b> in it",
    span: { char_start: 12, char_len: 8 },
    candidates: [],
    library_id: "lib-1",
  },
];

export const ROWS = [
  { id: "r1", word: "كتاب", count: 3, at: 75, state: "open" },
  { id: "r2", word: "<script>", count: 1200, at: 3661, state: "done" },
];

export const MATCHES = [
  { id: "m1", context: "ابن تيميه قال", direction: "rtl", video_title: "درس" },
  { id: "m2", context: "شيخ الإسلام ابن تيميه", direction: "rtl", video_title: "محاضرة" },
];

export const SUMMARY = {
  open: 12,
  today: 3,
  done: 4,
  total: 10,
  badges: ["new", { text: "ok", tone: "good" }],
  note: "<b>x</b>",
};

/** The fake plugin API: the answer of each action of the fixture. */
export function answerAction(name: string, args: Record<string, unknown>): unknown {
  switch (name) {
    case "flags.list":
      return { result: { rows: FLAGS.map((f) => ({ ...f })), more: false } };
    case "flags.summary":
      return { result: { rows: [SUMMARY], more: false } };
    case "rows.list":
      return { result: { rows: ROWS, more: false } };
    case "similar.search":
      return { result: { rows: MATCHES, more: false } };
    case "flags.clip":
      return {
        result: {
          url: `/stream/clip?flag=${String(args.flag)}`,
          start: 1,
          end: 3,
          expires_at: "2026-12-07T12:00:00Z",
        },
      };
    case "flags.resolve":
      return { result: { count: 1 }, undo_args: { flag: args.flag } };
    default:
      return { result: { count: 1 } };
  }
}

export interface FakeCall {
  method: string;
  path: string;
  body: unknown;
}

/** A refusal the fake home answers: throw one from an `action` override. */
export class Refusal {
  constructor(
    readonly status: number,
    readonly code: string
  ) {}
}

/**
 * The fake home behind fetch: the screen in the asked language, each action's answer
 * (`action` answers first when it returns something; a thrown Refusal is a problem), and
 * a record of every call.
 */
export function fakeHome(
  opts: {
    answer?: (lang: "en" | "ar") => unknown;
    action?: (name: string, args: Record<string, unknown>) => unknown;
  } = {}
) {
  const calls: FakeCall[] = [];
  const json = (status: number, body: unknown, problem = false) =>
    new Response(JSON.stringify(body), {
      status,
      headers: { "Content-Type": problem ? "application/problem+json" : "application/json" },
    });
  const fetchMock = async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = new URL(String(input), "http://home.test");
    const method = (init?.method ?? "GET").toUpperCase();
    const body: unknown = typeof init?.body === "string" ? JSON.parse(init.body) : undefined;
    calls.push({ method, path: url.pathname + url.search, body });
    if (/^\/api\/plugins\/[^/]+\/screens\/[^/]+$/.test(url.pathname)) {
      const lang = url.searchParams.get("lang") === "ar" ? "ar" : "en";
      return json(200, opts.answer ? opts.answer(lang) : screenAnswer(lang));
    }
    const act = /^\/api\/plugins\/[^/]+\/actions\/([^/]+)$/.exec(url.pathname);
    if (act) {
      const name = decodeURIComponent(act[1]!);
      const args = (body ?? {}) as Record<string, unknown>;
      try {
        const over = opts.action?.(name, args);
        return json(200, over !== undefined ? over : answerAction(name, args));
      } catch (e) {
        if (!(e instanceof Refusal)) throw e;
        return json(e.status, { title: e.code, status: e.status, code: e.code }, true);
      }
    }
    if (url.pathname === "/api/plugin-screens") return json(200, { screens: [ENTRY] });
    return json(404, { title: "not found", status: 404 }, true);
  };
  return {
    calls,
    fetchMock,
    actions: () =>
      calls
        .filter((c) => c.path.includes("/actions/"))
        .map((c) => ({ name: decodeURIComponent(c.path.split("/actions/")[1]!), args: c.body })),
  };
}

export const ENTRY: ScreenEntry = {
  plugin: PLUGIN,
  name: "Review & correct",
  id: "queue",
  path: "/review",
  apps: ["web"],
  role: "reviewer",
  db: "any",
  version: "1.0.0",
  state: "on",
  nav: { section: "manage", label: "screen.queue.nav", text: "Review", icon: "check", order: 10 },
};
