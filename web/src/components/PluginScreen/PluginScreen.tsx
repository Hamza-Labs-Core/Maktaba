// A plugin's screen, drawn from data (Epic 62 story 62.04, README §5): the screen@1 document
// GET /api/plugins/{id}/screens/{screen} answers, with its strings in the person's
// language. This loads it, reads its sources through the plugin's actions, keeps the
// selection, the checked rows, the filters, the line being corrected, the forms and the
// undo stack, and lays out its blocks with Maktaba's own components: the review pages'
// player, line editor and lists made generic. A plugin's values are only ever text here
// (React escapes them; nothing under PluginScreen/ sets HTML, which lint enforces).
//
// The core flow: correct a line (transcript_line), save it (the Enter button), then Fix
// everywhere (F) opens FixDialog with what changed.
import { useToast } from "@ds/components/Toast/Toast";
import { useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { useNavigate, useSearchParams } from "react-router-dom";
import { Modal } from "@ds/components/Modal/Modal";
import { ApiError } from "../../lib/api";
import { useAuth } from "../../lib/auth";
import { fromCodePoints } from "../../lib/codepoints";
import { useI18n } from "../../lib/i18n";
import { subscribe } from "../../lib/ws";
import { NotFound } from "../../pages/NotFound";
import { followDownload, isPluginOff, screenErrorText, screensApi, type ActionAnswer } from "./api";
import { bindArgs, bindDir, bindText, bindValue, field, type BindContext } from "./bind";
import { Actions } from "./blocks/Actions";
import { ClipBlock, clipOf } from "./blocks/ClipBlock";
import type { ClipControls } from "./blocks/ClipPlayer";
import { Filters } from "./blocks/Filters";
import { Form } from "./blocks/Form";
import { Header } from "./blocks/Header";
import { Lines } from "./blocks/Lines";
import { Notice } from "./blocks/Notice";
import { Badges, Kv, Text } from "./blocks/PanelBlocks";
import { Progress } from "./blocks/Progress";
import { Queue } from "./blocks/Queue";
import { Table } from "./blocks/Table";
import { flagSpans, TranscriptLine } from "./blocks/TranscriptLine";
import { candidatesOf, WordPicker } from "./blocks/WordPicker";
import { rowKey, ScreenProvider, type ScreenScope } from "./context";
import { diffSpans } from "./diffSpans";
import { FixDialog } from "./FixDialog";
import { ScreenOffPage } from "./ScreenOffPage";
import { pathOf, usePluginScreens, withQuery } from "./screens";
import { ShortcutSheet } from "./ShortcutSheet";
import type {
  Block,
  Button,
  Call,
  ChangedSpan,
  FormBlock,
  Row,
  ScreenAnswer,
  ScreenDocument,
  Source,
  TranscriptLineBlock,
} from "./types";
import { capsOf, keysOf, useScreenKeys, type ScreenAct } from "./useScreenKeys";
import "./PluginScreen.css";

/** What a source read: a page's rows (and whether there is more), or one record. */
interface SourceData {
  rows: Row[];
  record: Row | null;
  more: boolean;
  cursor: unknown;
  loading: boolean;
}

/** One undoable step: the action that undoes it and its arguments. */
export interface UndoEntry {
  action: string;
  args: Record<string, unknown>;
  label: string;
}

/** How often an active progress block's sources are read again (story 62.09). */
export const PROGRESS_POLL_MS = 5000;

/** Each plugin's undo stack, for this tab (U and Mod+Z pop it). */
const undoStacks = new Map<string, UndoEntry[]>();

export function undoStack(plugin: string): UndoEntry[] {
  let s = undoStacks.get(plugin);
  if (!s) {
    s = [];
    undoStacks.set(plugin, s);
  }
  return s;
}

/**
 * A source's answer: a statement's {rows, more}, a host op's page {items, next_cursor}
 * (more while next_cursor is not null; story 62.08), or a host op's own object.
 */
export function readSource(result: unknown, prev: Row[] | null): Omit<SourceData, "loading"> {
  const rows = field(result, ["rows"]);
  const items = field(result, ["items"]);
  if (!Array.isArray(rows) && Array.isArray(items)) {
    const page = items.filter((r): r is Row => !!r && typeof r === "object" && !Array.isArray(r));
    const all = prev ? [...prev, ...page] : page;
    const next = field(result, ["next_cursor"]);
    return {
      rows: all,
      record: all[0] ?? null,
      more: next != null && next !== "",
      cursor: next ?? null,
    };
  }
  if (Array.isArray(rows)) {
    const page = rows.filter((r): r is Row => !!r && typeof r === "object" && !Array.isArray(r));
    const all = prev ? [...prev, ...page] : page;
    const last = page[page.length - 1];
    const next = field(result, ["next"]) ?? field(result, ["cursor"]);
    return {
      rows: all,
      record: all[0] ?? null,
      more: field(result, ["more"]) === true,
      cursor: next ?? field(last, ["cursor"]) ?? field(last, ["id"]) ?? null,
    };
  }
  const record =
    result && typeof result === "object" && !Array.isArray(result) ? (result as Row) : null;
  return { rows: [], record, more: false, cursor: null };
}

const LIST_TYPES = new Set(["queue", "lines", "table"]);
const TOP_TYPES = new Set(["header", "filters", "notice"]);

/** A line with one span of it replaced, in code points. */
function replaceSpan(text: string, start: number, len: number, by: string): string {
  const cps = Array.from(text);
  cps.splice(start, len, ...Array.from(by));
  return cps.join("");
}

type Dialog =
  | { kind: "help" }
  | { kind: "confirm"; text: string; go: () => void }
  | { kind: "fix"; spans: ChangedSpan[]; library: string | null };

export function PluginScreen({
  plugin,
  screen,
  params = {},
  name,
}: {
  plugin: string;
  screen: string;
  params?: Readonly<Record<string, string | undefined>>;
  /** the plugin's name, for the off page before the screen has answered */
  name?: string;
}) {
  const { t, locale } = useI18n();
  const { user } = useAuth();
  const admin = !!user?.is_admin;
  const toast = useToast();
  const navigate = useNavigate();
  const entries = usePluginScreens();
  const [search, setSearch] = useSearchParams();

  const [answer, setAnswer] = useState<ScreenAnswer | null>(null);
  const [status, setStatus] = useState<
    "loading" | "ready" | "off" | "missing" | "forbidden" | "failed"
  >("loading");
  const [attempt, setAttempt] = useState(0);
  const [data, setData] = useState<Record<string, SourceData>>({});
  const [sel, setSel] = useState<Record<string, number>>({});
  const [checked, setChecked] = useState<Record<string, string[]>>({});
  const [edits, setEdits] = useState<Record<string, { source: string; value: string }>>({});
  const [forms, setForms] = useState<Record<string, Record<string, unknown>>>({});
  const [files, setFiles] = useState<Record<string, Record<string, File | null>>>({});
  const [busy, setBusy] = useState(false);
  const [notice, setNotice] = useState<string | null>(null);
  const [live, setLive] = useState("");
  const [dialog, setDialog] = useState<Dialog | null>(null);
  const [reload, setReload] = useState(0);
  const [playing, setPlaying] = useState<string | null>(null);

  const player = useRef<ClipControls | null>(null);
  const lineBox = useRef<HTMLTextAreaElement | null>(null);
  const listRef = useRef<HTMLUListElement | null>(null);
  const searchBox = useRef<HTMLInputElement | null>(null);
  const rowAudio = useRef<HTMLAudioElement | null>(null);
  const reads = useRef<Record<string, number>>({});
  const lastKeys = useRef<Record<string, string>>({});

  // ---- the document ---------------------------------------------------------------------
  useEffect(() => {
    let gone = false;
    setStatus("loading");
    screensApi.screen(plugin, screen, locale).then(
      (a) => {
        if (gone) return;
        setAnswer(a);
        setStatus(a.state === "off" ? "off" : "ready");
      },
      (e: unknown) => {
        if (gone) return;
        if (isPluginOff(e)) setStatus("off");
        else if (e instanceof ApiError && e.status === 404) setStatus("missing");
        else if (e instanceof ApiError && e.status === 403) setStatus("forbidden");
        else setStatus("failed");
      }
    );
    return () => {
      gone = true;
    };
  }, [plugin, screen, locale, attempt]);

  const doc: ScreenDocument | null = status === "ready" && answer ? answer.document : null;
  const words = answer?.strings ?? {};
  const word = useCallback((k: string) => words[k] || k, [words]);
  const wordOr = useCallback((k: string, f: string) => words[k] || f, [words]);
  const hasWords = useCallback(
    (p: string) => Object.keys(words).some((k) => k.startsWith(p)),
    [words]
  );
  const keys = useMemo(() => (doc ? keysOf(doc) : null), [doc]);
  const blocks = doc?.blocks ?? [];

  // ---- filters (kept in the address, so a filtered screen can be shared) -----------------
  const filterKeys = useMemo(
    () => blocks.flatMap((b) => (b.type === "filters" ? b.fields.map((f) => f.key) : [])),
    [blocks]
  );
  const filters = useMemo(() => {
    const out: Record<string, string> = {};
    for (const k of filterKeys) out[k] = search.get(k) ?? "";
    return out;
  }, [filterKeys, search]);
  const setFilter = (k: string, v: string) => {
    const next = new URLSearchParams(search);
    if (v) next.set(k, v);
    else next.delete(k);
    setSearch(next, { replace: true });
    setSel({});
    setChecked({});
  };

  // ---- the selection of each list ---------------------------------------------------------
  const listBlocks = blocks.filter(
    (b): b is Extract<Block, { type: "queue" | "lines" | "table" }> => LIST_TYPES.has(b.type)
  );
  const rowsOf = (source: string) => data[source]?.rows ?? [];
  const indexOf = (id: string, n: number) => Math.max(0, Math.min(sel[id] ?? 0, n - 1));
  const selRows: Record<string, Row | null> = {};
  for (const b of listBlocks) {
    const rows = rowsOf(b.source);
    selRows[b.id] = rows[indexOf(b.id, rows.length)] ?? null;
  }
  const primary =
    listBlocks.find((b) => b.type === "queue") ?? listBlocks.find((b) => b.type === "lines");

  const base: BindContext = { params, filters, sel: selRows, checked };

  // ---- sources ---------------------------------------------------------------------------
  const sources = doc?.sources ?? {};
  const sourceArgs: Record<string, Record<string, unknown>> = {};
  for (const [name, s] of Object.entries(sources)) sourceArgs[name] = bindArgs(s.args, base);
  const sourceKey = JSON.stringify(sourceArgs);

  const readOne = useCallback(
    (name: string, s: Source, args: Record<string, unknown>, append: boolean) => {
      const seq = (reads.current[name] ?? 0) + 1;
      reads.current[name] = seq;
      setData((d) => ({
        ...d,
        [name]: {
          ...(d[name] ?? { rows: [], record: null, more: false, cursor: null }),
          loading: true,
        },
      }));
      const prev = append ? (data[name]?.rows ?? []) : null;
      const cursor = append ? data[name]?.cursor : undefined;
      screensApi
        .action(plugin, s.action, append && cursor != null ? { ...args, cursor } : args)
        .then(
          (a) => {
            if (reads.current[name] !== seq) return;
            setData((d) => ({ ...d, [name]: { ...readSource(a.result, prev), loading: false } }));
          },
          (e: unknown) => {
            if (reads.current[name] !== seq) return;
            setData((d) => ({ ...d, [name]: { ...(d[name] as SourceData), loading: false } }));
            if (isPluginOff(e)) setStatus("off");
            else setNotice(screenErrorText(e, t, admin));
          }
        );
    },
    [plugin, data, t, admin]
  );

  useEffect(() => {
    if (!doc) return;
    for (const [name, s] of Object.entries(sources)) {
      const k = `${JSON.stringify(sourceArgs[name])}#${reload}`;
      if (lastKeys.current[name] === k) continue;
      lastKeys.current[name] = k;
      readOne(name, s, sourceArgs[name]!, false);
    }
  }, [doc, sourceKey, reload]);

  const recordOf = (source: string | undefined) => (source ? (data[source]?.record ?? null) : null);

  // ---- live progress (story 62.09) ---------------------------------------------------------
  // While a progress block's record says it is active (a fix run waiting or working), the
  // sources are read again every 5 s, and sooner when a job reports progress.
  const progressLive = blocks.some(
    (b) => b.type === "progress" && field(recordOf(b.source), ["active"]) === true
  );
  useEffect(() => {
    if (!progressLive) return;
    const timer = setInterval(() => setReload((r) => r + 1), PROGRESS_POLL_MS);
    let soon: ReturnType<typeof setTimeout> | null = null;
    const off = subscribe("jobs", (ev) => {
      if (soon || !ev.type.startsWith("job.")) return;
      soon = setTimeout(() => {
        soon = null;
        setReload((r) => r + 1);
      }, 1000);
    });
    return () => {
      clearInterval(timer);
      if (soon) clearTimeout(soon);
      off();
    };
  }, [progressLive]);

  // ---- lines, forms and the values they bind -----------------------------------------------
  const values: Record<string, unknown> = {};
  const changed: Record<string, ChangedSpan[]> = {};
  const lineSource: Record<string, string> = {};
  for (const b of blocks) {
    if (b.type === "transcript_line") {
      const src = bindText(b.text, base);
      const e = edits[b.id];
      const value = e && e.source === src ? e.value : src;
      lineSource[b.id] = src;
      values[b.id] = value;
      changed[b.id] = b.editable ? diffSpans(src, value) : [];
    } else if (b.type === "form") {
      const record = recordOf(b.source);
      const initial: Record<string, unknown> = {};
      for (const f of b.fields) {
        const v = f.value !== undefined ? bindValue(f.value, base) : field(record, [f.key]);
        if (v !== undefined && v !== null) initial[f.key] = v;
      }
      values[b.id] = { ...initial, ...(forms[b.id] ?? {}) };
    }
  }
  const bind: BindContext = { ...base, values, changed };

  // ---- running buttons ---------------------------------------------------------------------
  const go = (
    screenId: string,
    extra: Record<string, unknown> = {},
    query: Record<string, unknown> = {}
  ) => {
    const entry = entries?.find((e) => e.plugin === plugin && e.id === screenId);
    if (!entry) {
      setNotice(t("pluginScreen.noScreen"));
      return;
    }
    navigate(withQuery(entry, pathOf(entry, { ...params, ...extra }), query));
  };

  const pushUndo = (entry: UndoEntry, message: string) => {
    undoStack(plugin).push(entry);
    toast.show({
      id: `pscreen-undo-${undoStack(plugin).length}`,
      tone: "success",
      message: (
        <span className="mkt-review-toast">
          <span>{message}</span>
          <button type="button" onClick={() => void undo()}>
            {t("review.undo")}
          </button>
        </span>
      ),
    });
  };

  const undo = async () => {
    const entry = undoStack(plugin).pop();
    if (!entry) {
      setLive(t("pluginScreen.undo.none"));
      return;
    }
    try {
      await screensApi.action(plugin, entry.action, entry.args);
      toast.show({ id: "pscreen-undone", tone: "info", message: t("review.undone") });
      setReload((r) => r + 1);
    } catch (e) {
      if (isPluginOff(e)) setStatus("off");
      else toast.show({ id: "pscreen-undone", tone: "warn", message: t("review.undoFailed") });
    }
  };

  /** Moves the primary list on, the item just done leaving it (then: next). */
  const advance = () => {
    if (!primary) return;
    const rows = rowsOf(primary.source);
    const i = indexOf(primary.id, rows.length);
    setData((d) => {
      const s = d[primary.source];
      if (!s) return d;
      const left = s.rows.filter((_, j) => j !== i);
      return { ...d, [primary.source]: { ...s, rows: left, record: left[0] ?? null } };
    });
    setSel((s) => ({ ...s, [primary.id]: Math.min(i, Math.max(0, rows.length - 2)) }));
    // the next item, where the keys work
    requestAnimationFrame(() => listRef.current?.focus());
    if (rows.length <= 2 && data[primary.source]?.more) {
      readOne(primary.source, sources[primary.source]!, sourceArgs[primary.source]!, true);
    }
  };

  const formOf = (id: string): FormBlock | null => {
    const b = blocks.find((x) => x.id === id.split(":")[0]);
    return b && b.type === "form" ? b : null;
  };

  const perform = async (button: Button, id: string, row?: Row) => {
    const action = button.action!;
    setBusy(true);
    setNotice(null);
    try {
      let ctx: BindContext = row ? { ...bind, row } : bind;
      const form = formOf(id);
      if (form) {
        const vals = { ...(values[form.id] as Record<string, unknown>) };
        for (const f of form.fields) {
          if (f.kind === "file") {
            const file = files[form.id]?.[f.key];
            if (file) vals[f.key] = await screensApi.upload(plugin, file);
          }
          if (f.required && (vals[f.key] === undefined || vals[f.key] === "")) {
            setNotice(t("pluginScreen.form.required", { field: word(f.label) }));
            return;
          }
        }
        ctx = { ...ctx, values: { ...values, [form.id]: vals } };
      }
      const a: ActionAnswer = await screensApi.action(plugin, action, bindArgs(button.args, ctx));
      const undoName = answer?.actions?.[action]?.undo;
      const label = word(button.label);
      if (undoName && a.undo_args && typeof a.undo_args === "object") {
        pushUndo(
          { action: undoName, args: a.undo_args as Record<string, unknown>, label },
          t("pluginScreen.done", { label })
        );
      } else setLive(t("pluginScreen.done", { label }));
      const then = button.then ?? "refresh";
      if (then === "next") advance();
      else if (then === "refresh") setReload((r) => r + 1);
      else if (then === "download") {
        if (!(await followDownload(plugin, a.result))) setNotice(t("pluginScreen.noDownload"));
      } else if (then.startsWith("navigate:")) {
        // the answer's fields are the next screen's path parameters, and its filters (story
        // 62.09: a run's "Show lines" opens Find Similar on the run's words and library)
        const r = a.result && typeof a.result === "object" ? (a.result as Row) : {};
        const filters = field(r, ["filters"]);
        go(
          then.slice("navigate:".length),
          r,
          filters && typeof filters === "object" ? (filters as Row) : {}
        );
      }
      if (form) {
        setForms((f) => ({ ...f, [form.id]: {} }));
        setFiles((f) => ({ ...f, [form.id]: {} }));
      }
    } catch (e) {
      if (isPluginOff(e)) setStatus("off");
      else setNotice(screenErrorText(e, t, admin));
    } finally {
      setBusy(false);
    }
  };

  const run = (button: Button, id: string, row?: Row) => {
    if (busy) return;
    if (button.fix) {
      const spans = changed[button.fix.line] ?? [];
      if (spans.length === 0) {
        setLive(t("pluginScreen.fix.needsChange"));
        return;
      }
      const lib = bindValue(button.fix.library, bind);
      setDialog({ kind: "fix", spans, library: typeof lib === "string" && lib ? lib : null });
      return;
    }
    if (!button.action) {
      if (button.navigate) go(button.navigate);
      return;
    }
    const confirmKey = button.confirm ?? answer?.actions?.[button.action]?.confirm;
    if (confirmKey) {
      setDialog({
        kind: "confirm",
        text: word(confirmKey),
        go: () => void perform(button, id, row),
      });
      return;
    }
    void perform(button, id, row);
  };

  const playClip = (call: Call, row: Row, key: string) => {
    const audio = rowAudio.current;
    if (!audio) return;
    if (playing === key) {
      audio.pause();
      setPlaying(null);
      return;
    }
    screensApi.action(plugin, call.action, bindArgs(call.args, { ...bind, row })).then(
      (a) => {
        const clip = clipOf(a.result);
        if (!clip) return;
        audio.src = clip.url;
        void audio.play?.()?.catch?.(() => undefined);
        setPlaying(key);
      },
      (e: unknown) => (isPluginOff(e) ? setStatus("off") : setNotice(screenErrorText(e, t, admin)))
    );
  };

  // ---- word picking --------------------------------------------------------------------------
  const lineBlock = (id: string) =>
    blocks.find((b): b is TranscriptLineBlock => b.type === "transcript_line" && b.id === id);
  const pickFor = (lineId: string) => {
    const line = lineBlock(lineId);
    const flag = line ? flagSpans(bindValue(line.flags, base))[0] : undefined;
    return { line, flag, src: lineSource[lineId] ?? "" };
  };
  const pick = (pickerId: string, i: number) => {
    const picker = blocks.find((b) => b.id === pickerId);
    if (!picker || picker.type !== "word_picker") return;
    const cand = candidatesOf(bindValue(picker.candidates, base))[i];
    const { line, flag, src } = pickFor(picker.for);
    if (!cand || !line || !flag) return;
    const value = replaceSpan(src, flag.char_start, flag.char_len, cand.text);
    setEdits((e) => ({ ...e, [line.id]: { source: src, value } }));
  };

  // ---- keys ----------------------------------------------------------------------------------
  const firstOf = <K extends Block["type"]>(
    type: K,
    pred: (b: Extract<Block, { type: K }>) => boolean = () => true
  ) =>
    blocks.find(
      (b): b is Extract<Block, { type: K }> =>
        b.type === type && pred(b as Extract<Block, { type: K }>)
    );

  const toggle = (blockId: string, key: string) =>
    setChecked((c) => {
      const now = c[blockId] ?? [];
      return { ...c, [blockId]: now.includes(key) ? now.filter((k) => k !== key) : [...now, key] };
    });

  const moveBy = (delta: number) => {
    if (!primary) return;
    const rows = rowsOf(primary.source);
    if (rows.length === 0) return;
    const i = indexOf(primary.id, rows.length);
    const next = Math.max(0, Math.min(rows.length - 1, i + delta));
    setSel((s) => ({ ...s, [primary.id]: next }));
    document
      .getElementById(`pscreen-${primary.id}-opt-${next}`)
      ?.scrollIntoView?.({ block: "nearest" });
    if (
      delta > 0 &&
      next >= rows.length - 2 &&
      data[primary.source]?.more &&
      !data[primary.source]?.loading
    )
      readOne(primary.source, sources[primary.source]!, sourceArgs[primary.source]!, true);
  };

  const editLine = () => {
    const box = lineBox.current;
    if (!box) return;
    box.focus();
    const line = blocks.find(
      (b): b is TranscriptLineBlock => b.type === "transcript_line" && !!b.editable
    );
    if (!line) return;
    const flag = flagSpans(bindValue(line.flags, base))[0];
    const value = String(values[line.id] ?? "");
    if (flag && value === lineSource[line.id]) {
      const from = fromCodePoints(value, flag.char_start);
      const to = fromCodePoints(value, flag.char_start + flag.char_len);
      box.setSelectionRange?.(from, to);
    } else box.setSelectionRange?.(value.length, value.length);
  };

  const buttonById = (id: string): { button: Button; row?: Row } | null => {
    const [blockId, n] = id.split(":");
    const b = blocks.find((x) => x.id === blockId);
    const i = Number(n);
    if (!b) return null;
    if (b.type === "actions") return b.buttons[i] ? { button: b.buttons[i]! } : null;
    if (b.type === "form") return { button: b.submit };
    if (b.type === "table") {
      const row = selRows[b.id];
      return b.buttons?.[i] && row ? { button: b.buttons[i]!, row } : null;
    }
    return null;
  };

  useScreenKeys(keys, status === "ready" && dialog === null, (act: ScreenAct) => {
    switch (act.kind) {
      case "next":
        moveBy(1);
        break;
      case "prev":
        moveBy(-1);
        break;
      case "check": {
        const b = firstOf("lines", (x) => !!x.select) ?? firstOf("table", (x) => !!x.select);
        const row = b ? selRows[b.id] : null;
        if (b && row) toggle(b.id, rowKey(row, indexOf(b.id, rowsOf(b.source).length)));
        break;
      }
      case "playRow": {
        const lines = firstOf("lines", (x) => !!x.clip);
        const table = firstOf("table", (x) => x.columns.some((c) => c.kind === "clip" && !!c.clip));
        const b = lines ?? table;
        const row = b ? selRows[b.id] : null;
        if (!b || !row) break;
        const call = b.type === "lines" ? b.clip! : b.columns.find((c) => c.kind === "clip")!.clip!;
        playClip(call, row, `${b.id}:${rowKey(row, indexOf(b.id, rowsOf(b.source).length))}`);
        break;
      }
      case "play":
        player.current?.toggle(act.rate);
        break;
      case "replay":
        player.current?.replay();
        break;
      case "loop":
        player.current?.toggleLoop?.();
        break;
      case "nudge":
        player.current?.nudge?.(act.delta);
        break;
      case "edit":
        editLine();
        break;
      case "leave":
        (document.activeElement as HTMLElement | null)?.blur?.();
        break;
      case "undo":
        void undo();
        break;
      case "help":
        setDialog({ kind: "help" });
        break;
      case "search":
        searchBox.current?.focus();
        break;
      case "candidate": {
        const picker = firstOf("word_picker");
        if (picker) pick(picker.id, act.n);
        break;
      }
      case "button": {
        const found = buttonById(act.id);
        if (found) run(found.button, act.id, found.row);
        break;
      }
      case "submit": {
        const form = blocks.find((b) => b.id === act.form && b.type === "form") as
          FormBlock | undefined;
        if (form) run(form.submit, `${form.id}:0`);
        break;
      }
    }
  });

  // ---- the states before a screen ------------------------------------------------------------
  const pluginName = answer?.name || name || plugin;
  if (status === "off") return <ScreenOffPage name={pluginName} admin={admin} plugin={plugin} />;
  if (status === "missing") return <NotFound />;
  if (status === "forbidden")
    return (
      <section className="mkt-page mkt-pscreen">
        <p role="alert">{t("plugins.error.plugin_action_forbidden")}</p>
      </section>
    );
  if (status === "failed")
    return (
      <section className="mkt-page mkt-pscreen">
        <p role="alert">{t("pluginScreen.loadFailed")}</p>
        <button type="button" className="mkt-btn" onClick={() => setAttempt((a) => a + 1)}>
          {t("common.retry")}
        </button>
      </section>
    );
  if (!doc)
    return (
      <section className="mkt-page mkt-pscreen" aria-busy="true">
        <p role="status">{t("pluginScreen.loading")}</p>
      </section>
    );

  // ---- the blocks ------------------------------------------------------------------------------
  const fixCapsFor = (lineId: string): string | null => {
    for (const b of blocks) {
      if (b.type !== "actions") continue;
      const f = b.buttons.find((x) => x.fix?.line === lineId && x.key);
      if (f) return capsOf(f.key!);
    }
    return null;
  };

  const renderBlock = (b: Block): ReactNode => {
    switch (b.type) {
      case "header":
        return <Header key={b.id} block={b} record={recordOf(b.source)} />;
      case "filters":
        return (
          <Filters key={b.id} block={b} values={filters} onChange={setFilter} search={searchBox} />
        );
      case "queue":
      case "lines": {
        const rows = rowsOf(b.source);
        const s = data[b.source];
        const common = {
          rows,
          index: indexOf(b.id, rows.length),
          onSelect: (i: number) => setSel((x) => ({ ...x, [b.id]: i })),
          more: !!s?.more,
          loading: s ? s.loading : true,
          onMore: () => readOne(b.source, sources[b.source]!, sourceArgs[b.source]!, true),
          label: b.type === "queue" ? word(doc.title) : t("pluginScreen.lines.label"),
          list: b.id === primary?.id ? listRef : undefined,
        };
        return b.type === "queue" ? (
          <Queue key={b.id} block={b} {...common} />
        ) : (
          <Lines
            key={b.id}
            block={b}
            {...common}
            checked={checked[b.id] ?? []}
            onToggle={(k) => toggle(b.id, k)}
          />
        );
      }
      case "table": {
        const rows = rowsOf(b.source);
        const s = data[b.source];
        return (
          <Table
            key={b.id}
            block={b}
            rows={rows}
            index={indexOf(b.id, rows.length)}
            onSelect={(i) => setSel((x) => ({ ...x, [b.id]: i }))}
            checked={checked[b.id] ?? []}
            onToggle={(k) => toggle(b.id, k)}
            more={!!s?.more}
            loading={s ? s.loading : true}
            onMore={() => readOne(b.source, sources[b.source]!, sourceArgs[b.source]!, true)}
          />
        );
      }
      case "clip_player":
        return (
          <ClipBlock
            key={b.id}
            block={b}
            controls={player}
            onError={(e) => (isPluginOff(e) ? setStatus("off") : undefined)}
          />
        );
      case "transcript_line": {
        const src = lineSource[b.id] ?? "";
        return (
          <TranscriptLine
            key={b.id}
            block={b}
            source={src}
            value={String(values[b.id] ?? "")}
            onChange={(v) => setEdits((e) => ({ ...e, [b.id]: { source: src, value: v } }))}
            dir={bindDir(b.dir, base)}
            flags={flagSpans(bindValue(b.flags, base))}
            changed={changed[b.id] ?? []}
            field={lineBox}
            fixCaps={fixCapsFor(b.id)}
            onReset={() => setEdits((e) => ({ ...e, [b.id]: { source: src, value: src } }))}
          />
        );
      }
      case "word_picker": {
        const cands = candidatesOf(bindValue(b.candidates, base));
        const { line, flag, src } = pickFor(b.for);
        const value = String(values[b.for] ?? "");
        const picked = flag
          ? cands.findIndex(
              (c) => replaceSpan(src, flag.char_start, flag.char_len, c.text) === value
            )
          : -1;
        return (
          <WordPicker
            key={b.id}
            block={b}
            candidates={cands}
            picked={picked}
            onPick={(i) => pick(b.id, i)}
            dir={line ? bindDir(line.dir, base) : "auto"}
          />
        );
      }
      case "actions":
        return <Actions key={b.id} block={b} />;
      case "form":
        return (
          <Form
            key={b.id}
            block={b}
            values={(values[b.id] as Record<string, unknown>) ?? {}}
            onChange={(k, v) => setForms((f) => ({ ...f, [b.id]: { ...(f[b.id] ?? {}), [k]: v } }))}
            onFile={(k, file) =>
              setFiles((f) => ({ ...f, [b.id]: { ...(f[b.id] ?? {}), [k]: file } }))
            }
          />
        );
      case "progress":
        return <Progress key={b.id} block={b} record={recordOf(b.source)} />;
      case "kv":
        return <Kv key={b.id} block={b} record={recordOf(b.source)} />;
      case "badges":
        return <Badges key={b.id} block={b} record={recordOf(b.source)} />;
      case "text":
        return <Text key={b.id} block={b} record={recordOf(b.source)} />;
      case "notice":
        return <Notice key={b.id} block={b} />;
      default:
        return null;
    }
  };

  const scope: ScreenScope = {
    plugin,
    word,
    wordOr,
    hasWords,
    bind,
    busy,
    admin,
    run,
    playClip,
    playing,
  };

  const workbench = doc.layout === "workbench";
  const top = workbench ? blocks.filter((b) => TOP_TYPES.has(b.type)) : [];
  const side = workbench ? blocks.filter((b) => LIST_TYPES.has(b.type)) : [];
  const main = workbench
    ? blocks.filter((b) => !TOP_TYPES.has(b.type) && !LIST_TYPES.has(b.type))
    : blocks;

  return (
    <ScreenProvider scope={scope}>
      <section
        className={`mkt-page mkt-pscreen mkt-pscreen--${doc.layout}`}
        aria-labelledby="pscreen-title"
        data-screen={`${plugin}/${screen}`}
      >
        <header className="mkt-pscreen-head">
          <h1 id="pscreen-title">{word(doc.title)}</h1>
          <button type="button" className="mkt-btn" onClick={() => setDialog({ kind: "help" })}>
            {t("pluginScreen.keys.open")} <kbd dir="ltr">?</kbd>
          </button>
        </header>
        {notice && (
          <p role="alert" className="mkt-pscreen-error">
            {notice}
          </p>
        )}
        <p aria-live="polite" className="mkt-pscreen-sr">
          {live}
        </p>
        {workbench ? (
          <>
            {top.map(renderBlock)}
            <div className="mkt-pscreen-bench">
              {side.length > 0 && (
                <div className="mkt-pscreen-bench__list">{side.map(renderBlock)}</div>
              )}
              <div className="mkt-pscreen-bench__main">{main.map(renderBlock)}</div>
            </div>
          </>
        ) : (
          <div className="mkt-pscreen-body">{main.map(renderBlock)}</div>
        )}
        <audio
          ref={rowAudio}
          hidden
          onEnded={() => setPlaying(null)}
          data-testid="pscreen-row-audio"
        />
      </section>
      {dialog?.kind === "help" && (
        <ShortcutSheet doc={doc} word={word} onClose={() => setDialog(null)} />
      )}
      {dialog?.kind === "confirm" && (
        <Modal
          open
          onClose={() => setDialog(null)}
          title={t("pluginScreen.confirm.title")}
          footer={
            <>
              <button type="button" className="mkt-btn" onClick={() => setDialog(null)}>
                {t("common.cancel")}
              </button>
              <button
                type="button"
                className="mkt-btn mkt-btn--primary"
                autoFocus
                onClick={() => {
                  const goOn = dialog.go;
                  setDialog(null);
                  goOn();
                }}
              >
                {t("pluginScreen.confirm.yes")}
              </button>
            </>
          }
        >
          <p>{dialog.text}</p>
        </Modal>
      )}
      {dialog?.kind === "fix" && (
        <FixDialog
          plugin={plugin}
          spans={dialog.spans}
          library={dialog.library}
          admin={admin}
          onClose={() => setDialog(null)}
          onOff={() => {
            setDialog(null);
            setStatus("off");
          }}
          onStarted={(a, label) => {
            setDialog(null);
            const undoName = answer?.actions?.["fix.start"]?.undo;
            if (undoName && a.undo_args && typeof a.undo_args === "object")
              pushUndo(
                { action: undoName, args: a.undo_args as Record<string, unknown>, label },
                label
              );
            else toast.show({ id: "pscreen-fix", tone: "success", message: label });
          }}
        />
      )}
    </ScreenProvider>
  );
}
