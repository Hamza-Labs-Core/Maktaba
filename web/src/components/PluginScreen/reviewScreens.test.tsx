// Story 62.08: the tests of the hand-written review pages (Review, Studio, Similar, Rules),
// ported to the review plugin's own screens: the screen documents, words and action table
// are read from plugins/first-party/review, and a fake home answers the actions as the
// review host ops do.
import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { ToastProvider } from "@ds/components/Toast/Toast";
import { I18nProvider } from "../../lib/i18n";
import { TestAuth, adminUser, memberUser } from "../../test/pageHarness";
import { PLUGIN, Refusal, fakeHome } from "../../test/fixtures/pluginScreen";
import { PluginScreen, undoStack } from "./PluginScreen";
import { resetLibraryOptions } from "./blocks/pickers";
import type { ActionInfo, ScreenAnswer, ScreenDocument } from "./types";

// the jobs stream, played by the tests (story 62.09: a run's progress follows its job)
const jobs = vi.hoisted(() => ({
  listeners: [] as ((ev: { type: string; at: string }) => void)[],
}));
vi.mock("../../lib/ws", () => ({
  subscribe: (_channel: string, fn: (ev: { type: string; at: string }) => void) => {
    jobs.listeners.push(fn);
    return () => {
      jobs.listeners = jobs.listeners.filter((l) => l !== fn);
    };
  },
}));

const FS = "node:fs";
const { readFileSync } = (await import(/* @vite-ignore */ FS)) as {
  readFileSync: (path: string, encoding: "utf8") => string;
};
const ROOT = "../plugins/first-party/review"; // vitest runs in web/

const read = <T,>(path: string) => JSON.parse(readFileSync(`${ROOT}/${path}`, "utf8")) as T;
const WORDS = {
  en: read<Record<string, string>>("i18n/en.json"),
  ar: read<Record<string, string>>("i18n/ar.json"),
};

/** The manifest's [[trusted.action]] tables: each action's undo and confirm. */
function actionTable(): Record<string, ActionInfo> {
  const out: Record<string, ActionInfo> = {};
  const manifest = readFileSync(`${ROOT}/manifest.toml`, "utf8");
  for (const table of manifest.split(/^\[\[trusted\.action\]\]\s*$/m).slice(1)) {
    const body = table.split(/^\[/m)[0]!;
    const get = (k: string) => new RegExp(`^${k}\\s*=\\s*"([^"]*)"`, "m").exec(body)?.[1];
    const name = get("name");
    if (!name) continue;
    const info: ActionInfo = {};
    const undo = get("undo");
    const confirm = get("confirm");
    if (undo) info.undo = undo;
    if (confirm) info.confirm = confirm;
    out[name] = info;
  }
  return out;
}
const ACTIONS = actionTable();

const PATHS: Record<string, string> = {
  queue: "/review",
  studio: "/review/studio",
  eval: "/review/eval/:setId",
  similar: "/review/similar",
  rules: "/review/rules",
  runs: "/review/runs",
};

function answer(id: string, lang: "en" | "ar"): ScreenAnswer {
  return {
    plugin: PLUGIN,
    name: lang === "ar" ? "المراجعة والتصحيح" : "Review & correct",
    id,
    path: PATHS[id]!,
    role: "reviewer",
    version: "1.0.0",
    state: "on",
    lang,
    dir: lang === "ar" ? "rtl" : "ltr",
    document: read<ScreenDocument>(`ui/screens/${id}.json`),
    strings: WORDS[lang],
    actions: ACTIONS,
  };
}

/** An answer of an action, as the door wraps a host op's result. */
const ok = (result: unknown, undo_args?: Record<string, unknown>) =>
  undo_args ? { result, undo_args } : { result };

function show(
  id: string,
  at: string,
  action: (name: string, args: Record<string, unknown>) => unknown,
  opts: { lang?: "en" | "ar"; admin?: boolean } = {}
) {
  const lang = opts.lang ?? "en";
  localStorage.setItem("mkt:locale", lang);
  const home = fakeHome({
    answer: (l) => answer(id, l),
    action: (name, args) => {
      const out = action(name, args);
      if (out !== undefined) return out;
      if (name.endsWith(".clip") || name === "clip.segment")
        return ok({ url: "/stream/clip/v?sig=x", start: 0, end: 3, expires_at: "" });
      if (name === "summary") return ok({ open: 0, libraries: [], languages: {} });
      if (name === "flags.get") return ok({ before: "", after: "", verse: null });
      return ok({});
    },
  });
  vi.spyOn(globalThis, "fetch").mockImplementation(async (input, init) => {
    if (String(input).includes("/api/libraries/summary"))
      return new Response(
        JSON.stringify({ items: [{ id: LIB, name: "Lessons", poster_video_ids: [] }] }),
        { status: 200, headers: { "Content-Type": "application/json" } }
      );
    return home.fetchMock(input, init);
  });
  render(
    <I18nProvider>
      <ToastProvider>
        <TestAuth user={opts.admin ? adminUser : memberUser}>
          <MemoryRouter initialEntries={[at]}>
            <Routes>
              <Route
                path={PATHS[id]!}
                element={<PluginScreen plugin={PLUGIN} screen={id} params={params(at, id)} />}
              />
            </Routes>
          </MemoryRouter>
        </TestAuth>
      </ToastProvider>
    </I18nProvider>
  );
  return home;
}

function params(at: string, id: string): Record<string, string> {
  if (id === "eval") return { setId: at.split("/").pop()! };
  return {};
}

const key = (code: string, init: KeyboardEventInit = {}) =>
  act(() => {
    window.dispatchEvent(
      new KeyboardEvent("keydown", { code, key: "x", bubbles: true, cancelable: true, ...init })
    );
  });

const LIB = "11111111-1111-4111-8111-111111111111";

function flag(id: string, extra: Record<string, unknown> = {}) {
  return {
    id,
    kind: "word",
    video_id: "v",
    video_title: "درس",
    library_id: LIB,
    original: "الصلوة",
    context: "قال الصلوة خير",
    language: "ar",
    direction: "rtl",
    span: { char_start: 4, char_len: 6, reasons: ["not_in_dictionary"] },
    candidates: [
      { text: "الصلوات", source: "dictionary", score: 0.5 },
      { text: "الصلاة", source: "dictionary", score: 0.5 },
    ],
    ...extra,
  };
}

const lineBox = () =>
  document.querySelector("textarea[data-screen-line]") as HTMLTextAreaElement | null;

beforeEach(() => {
  undoStack(PLUGIN).length = 0;
  resetLibraryOptions();
  HTMLMediaElement.prototype.play = vi.fn(() => Promise.resolve());
  HTMLMediaElement.prototype.pause = vi.fn();
});
afterEach(() => {
  vi.restoreAllMocks();
  localStorage.clear();
});

describe("the queue screen (Review.test.tsx, ported)", () => {
  it("corrects with the second candidate on 2, saves with Enter, then undoes with U", async () => {
    const home = show("queue", "/review", (name) => {
      if (name === "flags.list")
        return ok({
          items: [flag("a"), flag("b", { original: "teh", context: "teh cat", direction: "ltr" })],
          next_cursor: null,
        });
      if (name === "flags.resolve")
        return ok({ status: "corrected", changed: 1, edit_id: "e1" }, { edit_id: "e1" });
      return undefined;
    });
    await waitFor(() => expect(lineBox()?.value).toBe("قال الصلوة خير"));
    // the sentence reads right to left
    expect(lineBox()!.getAttribute("dir")).toBe("rtl");
    key("Digit2", { key: "٢" });
    expect(lineBox()!.value).toBe("قال الصلاة خير");
    key("Enter");
    await waitFor(() =>
      expect(home.actions().find((a) => a.name === "flags.resolve")?.args).toEqual({
        id: "a",
        line: "قال الصلاة خير",
      })
    );
    await waitFor(() => expect(lineBox()?.value).toBe("teh cat"));
    key("KeyU", { key: "ع" });
    await waitFor(() =>
      expect(home.actions().find((a) => a.name === "transcript.undo")?.args).toEqual({
        edit_id: "e1",
      })
    );
  });

  it("marks a name with the physical N key on an Arabic layout", async () => {
    const home = show("queue", "/review", (name) => {
      if (name === "flags.list") return ok({ items: [flag("a")], next_cursor: null });
      if (name === "flags.resolve") return ok({ status: "name", changed: 1 });
      return undefined;
    });
    await waitFor(() => expect(lineBox()?.value).toBe("قال الصلوة خير"));
    key("KeyN", { key: "ى" });
    await waitFor(() =>
      expect(home.actions().find((a) => a.name === "flags.resolve")?.args).toEqual({
        id: "a",
        action: "name",
      })
    );
  });

  it("shows the verse's word and the Tanzil credit", async () => {
    show("queue", "/review", (name) => {
      if (name === "flags.list")
        return ok({ items: [flag("q", { reasons: ["quran_mismatch"] })], next_cursor: null });
      if (name === "flags.get")
        return ok({
          before: "",
          after: "",
          verse: { label_ar: "الفاتحة ٢", label_en: "Al-Faatiha 1:2", expected: "العالمين" },
        });
      return undefined;
    });
    expect(await screen.findByText("Al-Faatiha 1:2")).toBeInTheDocument();
    expect(screen.getByText("العالمين")).toBeInTheDocument();
    expect(screen.getByText(/Tanzil Project/)).toBeInTheDocument();
  });

  it("says the account may not review, when the home refuses", async () => {
    show("queue", "/review", (name) => {
      if (name === "flags.list") throw new Refusal(403, "plugin_action_forbidden");
      return undefined;
    });
    expect(await screen.findByText("Your account may not do this.")).toBeInTheDocument();
  });

  it("says there is nothing to review, and offers Find similar", async () => {
    show("queue", "/review", (name) =>
      name === "flags.list" ? ok({ items: [], next_cursor: null }) : undefined
    );
    expect(await screen.findByText("Nothing here.")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /Find similar/ })).toBeInTheDocument();
  });

  it("reads the next page from next_cursor", async () => {
    const home = show("queue", "/review", (name, args) => {
      if (name !== "flags.list") return undefined;
      return args.cursor === "c2"
        ? ok({ items: [flag("c"), flag("d")], next_cursor: null })
        : ok({ items: [flag("a"), flag("b")], next_cursor: "c2" });
    });
    await waitFor(() => expect(lineBox()?.value).toBe("قال الصلوة خير"));
    key("KeyJ");
    await waitFor(() =>
      expect(
        home
          .actions()
          .some(
            (a) => a.name === "flags.list" && (a.args as Record<string, unknown>).cursor === "c2"
          )
      ).toBe(true)
    );
    await waitFor(() =>
      expect(within(screen.getByRole("listbox")).getAllByRole("option")).toHaveLength(4)
    );
  });
});

describe("the studio and eval screens (Studio.test.tsx, ported)", () => {
  it("lists eval sets on /review/studio", async () => {
    show(
      "studio",
      "/review/studio",
      (name) =>
        name === "eval.sets"
          ? ok({
              items: [
                {
                  id: "es1",
                  name: "ar-eval-v1",
                  language: "ar",
                  total_items: 100,
                  verified_items: 25,
                  pending_items: 75,
                },
              ],
            })
          : undefined,
      { admin: true }
    );
    expect(await screen.findByText("ar-eval-v1")).toBeInTheDocument();
  });

  it.each(["en", "ar"] as const)(
    "in %s, opens the set on its first pending clip, edits right to left, verifies with Enter and undoes with U",
    async (lang) => {
      const item = (id: string, seq: number, text: string) => ({
        id,
        video_id: "v1",
        video_title: "درس",
        segment_seq: seq,
        start_sec: seq * 5,
        end_sec: seq * 5 + 5,
        current_text: text,
        direction: "rtl",
        status: "pending",
      });
      const home = show(
        "eval",
        "/review/eval/es1",
        (name) => {
          if (name === "eval.items")
            return ok({
              items: [item("i1", 0, "قال الشيخ رحمه الله"), item("i2", 1, "الحمد لله")],
            });
          if (name === "eval.verify")
            return ok({ status: "verified", edit_id: "e1" }, { set: "es1", item: "i1" });
          return undefined;
        },
        { lang }
      );
      await waitFor(() => expect(lineBox()?.value).toBe("قال الشيخ رحمه الله"));
      expect(lineBox()!.getAttribute("dir")).toBe("rtl");
      if (lang === "ar") expect(document.documentElement.dir).toBe("rtl");
      await waitFor(() =>
        expect(home.actions().find((a) => a.name === "clip.segment")?.args).toEqual({
          video: "v1",
          seq: 0,
          start: 0,
          end: 5,
        })
      );
      fireEvent.change(lineBox()!, { target: { value: "قال الإمام رحمه الله" } });
      lineBox()!.blur();
      key("Enter");
      await waitFor(() =>
        expect(home.actions().find((a) => a.name === "eval.verify")?.args).toEqual({
          set: "es1",
          item: "i1",
          action: "verify",
          text: "قال الإمام رحمه الله",
          before: "قال الشيخ رحمه الله",
        })
      );
      await waitFor(() => expect(lineBox()?.value).toBe("الحمد لله"));
      key("KeyU", { key: "ع" });
      await waitFor(() =>
        expect(home.actions().find((a) => a.name === "eval.undo")?.args).toEqual({
          set: "es1",
          item: "i1",
        })
      );
    }
  );
});

describe("the similar screen (Similar.test.tsx, ported)", () => {
  const match = (seq: number, text: string, kind: string) => ({
    id: `t1:${seq}:4:7`,
    transcript_id: "t1",
    video_id: "v1",
    video_title: "درس الحديث",
    library_id: LIB,
    segment_seq: seq,
    char_start: 4,
    char_len: 7,
    matched_text: text,
    context: `روى ${text} الحديث`,
    match_kind: kind,
    start_sec: 12,
    end_sec: 16,
    direction: "rtl",
  });

  it("fixes the checked matches with a rule, in one batch that U undoes", async () => {
    const home = show("similar", "/review/similar", (name, args) => {
      if (name === "similar.search")
        return args.query
          ? ok({
              items: [match(2, "البخارى", "folded"), match(3, "البخري", "fuzzy")],
              total: 2,
              next_cursor: null,
            })
          : ok({ items: [], total: 0, next_cursor: null });
      if (name === "similar.apply")
        return ok(
          { batch_id: "b1", applied: 1, skipped_stale: 0, failed: 0, rule_id: "r1" },
          { batch_id: "b1" }
        );
      return undefined;
    });
    const search = await screen.findByLabelText("Find phrase");
    fireEvent.change(search, { target: { value: "البخارى" } });
    expect(await screen.findByText("روى البخارى الحديث")).toBeInTheDocument();
    expect(screen.getByText("روى البخري الحديث")).toBeInTheDocument();
    // nothing is checked until the reviewer checks it (X checks the active line)
    const lines = within(document.querySelector("[data-block=m]") as HTMLElement).getAllByRole(
      "option"
    );
    expect(lines.map((l) => l.getAttribute("aria-selected"))).toEqual(["false", "false"]);
    key("KeyX");
    await waitFor(() => expect(lines[0]!.getAttribute("aria-selected")).toBe("true"));
    fireEvent.change(screen.getByLabelText(/Replace with/), { target: { value: "البخاري" } });
    fireEvent.click(screen.getByLabelText(/Also save as learned rule/));
    fireEvent.click(screen.getByRole("button", { name: /Fix checked/ }));
    // the manifest asks to confirm
    fireEvent.click(await screen.findByRole("button", { name: "Yes, go ahead" }));
    await waitFor(() =>
      expect(home.actions().find((a) => a.name === "similar.apply")?.args).toEqual(
        expect.objectContaining({
          keys: ["t1:2:4:7"],
          query: "البخارى",
          fix: expect.objectContaining({ replacement: "البخاري", save_rule: true }),
        })
      )
    );
    key("KeyU");
    await waitFor(() =>
      expect(home.actions().find((a) => a.name === "transcript.undo_batch")?.args).toEqual({
        batch_id: "b1",
      })
    );
  });

  it("shows the op's refusal and leaves the matches as they were", async () => {
    show("similar", "/review/similar", (name, args) => {
      if (name === "similar.search")
        return args.query
          ? ok({ items: [match(2, "البخارى", "folded")], total: 1, next_cursor: null })
          : ok({ items: [], total: 0, next_cursor: null });
      if (name === "similar.apply") throw new Refusal(403, "plugin_action_library");
      return undefined;
    });
    fireEvent.change(await screen.findByLabelText("Find phrase"), {
      target: { value: "البخارى" },
    });
    expect(await screen.findByText("روى البخارى الحديث")).toBeInTheDocument();
    key("KeyX");
    fireEvent.change(screen.getByLabelText(/Replace with/), { target: { value: "البخاري" } });
    fireEvent.click(screen.getByRole("button", { name: /Fix checked/ }));
    fireEvent.click(await screen.findByRole("button", { name: "Yes, go ahead" }));
    expect(
      await screen.findByText("This touches a library you may not change.")
    ).toBeInTheDocument();
    expect(undoStack(PLUGIN)).toHaveLength(0);
    expect(screen.getByText("روى البخارى الحديث")).toBeInTheDocument();
  });
});

describe("the rules screen (Rules.test.tsx, ported)", () => {
  it("lists, adds a library rule, disables and deletes", async () => {
    const home = show("rules", "/review/rules", (name) => {
      if (name === "rules.list")
        return ok({
          items: [
            {
              id: "r1",
              scope: "library",
              scope_id: LIB,
              language: "ar",
              wrong: "البخارى",
              right_text: "البخاري",
              match_mode: "exact",
              action: "auto_apply",
              enabled: true,
              hits: 4,
            },
          ],
        });
      if (name === "rules.create") return ok({ id: "r2" }, { id: "r2" });
      return undefined;
    });
    expect(await screen.findByText("البخارى")).toBeInTheDocument();
    const form = within(document.querySelector("[data-screen-form=add]") as HTMLElement);
    // a reviewer is offered library rules only
    const scope = form.getByLabelText(/^Scope/) as HTMLSelectElement;
    expect([...scope.options].map((o) => o.value)).toEqual(["library"]);
    fireEvent.change(form.getByLabelText(/Heard \(wrong\)/), { target: { value: "الصلوة" } });
    fireEvent.change(form.getByLabelText(/Correction \(right\)/), {
      target: { value: "الصلاة" },
    });
    await waitFor(() =>
      expect(
        [...(form.getByLabelText(/^Library/) as HTMLSelectElement).options].map((o) => o.value)
      ).toContain(LIB)
    );
    fireEvent.change(form.getByLabelText(/^Library/), { target: { value: LIB } });
    fireEvent.change(form.getByLabelText(/^Language/), { target: { value: "ar" } });
    fireEvent.change(form.getByLabelText(/^Behavior/), { target: { value: "auto_apply" } });
    fireEvent.click(screen.getByRole("button", { name: /Add rule/ }));
    await waitFor(() =>
      expect(home.actions().find((a) => a.name === "rules.create")?.args).toEqual({
        form: expect.objectContaining({
          wrong: "الصلوة",
          right_text: "الصلاة",
          scope: "library",
          scope_id: LIB,
          language: "ar",
          match_mode: "folded",
          action: "auto_apply",
        }),
      })
    );
    fireEvent.click(screen.getByRole("button", { name: /Disable/ }));
    await waitFor(() =>
      expect(home.actions().find((a) => a.name === "rules.update")?.args).toEqual({
        id: "r1",
        enabled: false,
      })
    );
    fireEvent.click(screen.getByRole("button", { name: /Delete/ }));
    fireEvent.click(await screen.findByRole("button", { name: "Yes, go ahead" }));
    await waitFor(() =>
      expect(home.actions().find((a) => a.name === "rules.delete")?.args).toEqual({ id: "r1" })
    );
  });

  it("applies a rule to existing transcripts after asking (story 62.10)", async () => {
    const home = show("rules", "/review/rules", (name) => {
      if (name === "rules.list")
        return ok({
          items: [
            {
              id: "r1",
              scope: "library",
              scope_id: LIB,
              language: "ar",
              wrong: "البخارى",
              right_text: "البخاري",
              match_mode: "exact",
              action: "auto_apply",
              enabled: true,
              hits: 4,
            },
          ],
        });
      if (name === "rules.apply_existing")
        return ok({ group_id: "g1", runs: [] }, { group_id: "g1" });
      return undefined;
    });
    expect(await screen.findByText("البخارى")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Apply to existing transcripts" }));
    expect(await screen.findByText(WORDS.en["confirm.rule_apply"]!)).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Yes, go ahead" }));
    await waitFor(() =>
      expect(home.actions().find((a) => a.name === "rules.apply_existing")?.args).toEqual({
        id: "r1",
      })
    );
  });

  it("answers 403 when a reviewer's rule is not their library's", async () => {
    show("rules", "/review/rules", (name) => {
      if (name === "rules.list") return ok({ items: [] });
      if (name === "rules.create") throw new Refusal(403, "plugin_action_library");
      return undefined;
    });
    await screen.findByText("Nothing here.");
    const form = within(document.querySelector("[data-screen-form=add]") as HTMLElement);
    fireEvent.change(form.getByLabelText(/Heard \(wrong\)/), { target: { value: "الصلوة" } });
    fireEvent.change(form.getByLabelText(/Correction \(right\)/), {
      target: { value: "الصلاة" },
    });
    fireEvent.change(form.getByLabelText(/^Language/), { target: { value: "ar" } });
    fireEvent.click(screen.getByRole("button", { name: /Add rule/ }));
    expect(
      await screen.findByText("This touches a library you may not change.")
    ).toBeInTheDocument();
  });
});

describe("the runs screen (story 62.09)", () => {
  const run = (over: Record<string, unknown> = {}) => ({
    id: "run-1",
    group_id: "group-1",
    library_id: LIB,
    library: "Lessons",
    before: "البخارى",
    after: "البخاري",
    change: "البخارى → البخاري",
    match_mode: "exact",
    state: "running",
    active: true,
    listed: true,
    videos_done: 10,
    videos_total: 40,
    applied: 12,
    skipped_stale: 1,
    undone: 0,
    undo_skipped: 0,
    created_by: "admin",
    created_at: "2026-12-07T10:00:00Z",
    error: "",
    filters: { q: "البخاري", library: LIB },
    ...over,
  });

  it.each(["en", "ar"] as const)(
    "in %s, shows a run's state in words and follows its job's progress",
    async (lang) => {
      let reads = 0;
      let finished = false;
      const home = show(
        "runs",
        "/review/runs",
        (name, args) => {
          if (name === "runs.list") return ok({ items: [run()], next_cursor: null });
          if (name === "runs.get") {
            if (!args.id) return ok({});
            reads++;
            return ok(finished ? run({ state: "done", active: false, videos_done: 40 }) : run());
          }
          return undefined;
        },
        { lang }
      );
      const words = WORDS[lang];
      expect(await screen.findByText(words["badge.running"]!)).toBeInTheDocument();
      expect(await screen.findByText(words["kv.applied"]!)).toBeInTheDocument();
      expect(screen.getByRole("progressbar")).toBeInTheDocument();
      // the selected run is read with its id
      await waitFor(() =>
        expect(
          home
            .actions()
            .filter((a) => a.name === "runs.get")
            .map((a) => a.args)
        ).toContainEqual({
          id: "run-1",
          blank_ok: true,
        })
      );
      // while it is active, a job event reads it again (once, soon after)
      await waitFor(() => expect(jobs.listeners.length).toBeGreaterThan(0));
      const before = reads;
      finished = true;
      act(() => {
        for (const l of jobs.listeners) l({ type: "job.progress", at: "" });
        for (const l of jobs.listeners) l({ type: "job.progress", at: "" });
      });
      await waitFor(() => expect(reads).toBe(before + 1), { timeout: 3000 });
      // done: no longer followed
      await waitFor(() => expect(jobs.listeners.length).toBe(0));
    }
  );

  it.each(["en", "ar"] as const)(
    "in %s, offers the rules catch-up per library and starts it after asking (story 62.10)",
    async (lang) => {
      const home = show(
        "runs",
        "/review/runs",
        (name) => {
          if (name === "runs.list") return ok({ items: [], next_cursor: null });
          if (name === "rules.catchup_offer")
            return ok({ items: [{ library_id: LIB, library: "Lessons", marked: 30 }] });
          if (name === "rules.catchup")
            return ok({ group_id: "g1", runs: [], rule_ids: [] }, { group_id: "g1" });
          return undefined;
        },
        { lang }
      );
      const words = WORDS[lang];
      expect(await screen.findByText(words["notice.rules_catchup"]!)).toBeInTheDocument();
      const row = within(
        (await screen.findAllByText("Lessons")).find((e) => e.closest("tr"))!.closest("tr")!
      );
      expect(row.getByText("30")).toBeInTheDocument();
      fireEvent.click(row.getByRole("button", { name: words["action.rules_catchup"]! }));
      expect(await screen.findByText(words["confirm.rules_catchup"]!)).toBeInTheDocument();
      fireEvent.click(
        screen.getByRole("button", { name: lang === "ar" ? /نعم/ : "Yes, go ahead" })
      );
      await waitFor(() =>
        expect(home.actions().find((a) => a.name === "rules.catchup")?.args).toEqual({
          library: LIB,
        })
      );
    }
  );

  it("undoes a run, its whole group, and cancels, each after asking", async () => {
    const home = show("runs", "/review/runs", (name) => {
      if (name === "runs.list") return ok({ items: [run()], next_cursor: null });
      if (name === "runs.get") return ok(run({ active: false }));
      if (name === "fix.undo_run" || name === "fix.cancel") return ok({ runs: [] });
      return undefined;
    });
    const row = within(
      (await screen.findAllByText("البخارى → البخاري")).find((e) => e.closest("tr"))!.closest("tr")!
    );
    fireEvent.click(row.getByRole("button", { name: "Undo run" }));
    expect(await screen.findByText(WORDS.en["confirm.undo_run"]!)).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Yes, go ahead" }));
    await waitFor(() =>
      expect(home.actions().find((a) => a.name === "fix.undo_run")?.args).toEqual({
        run_id: "run-1",
      })
    );
    const again = within(
      (await screen.findAllByText("البخارى → البخاري")).find((e) => e.closest("tr"))!.closest("tr")!
    );
    fireEvent.click(again.getByRole("button", { name: "Undo all its libraries" }));
    fireEvent.click(await screen.findByRole("button", { name: "Yes, go ahead" }));
    await waitFor(() =>
      expect(home.actions().filter((a) => a.name === "fix.undo_run")[1]?.args).toEqual({
        group_id: "group-1",
      })
    );
    const last = within(
      (await screen.findAllByText("البخارى → البخاري")).find((e) => e.closest("tr"))!.closest("tr")!
    );
    fireEvent.click(last.getByRole("button", { name: "Cancel" }));
    await waitFor(() =>
      expect(home.actions().find((a) => a.name === "fix.cancel")?.args).toEqual({
        run_id: "run-1",
      })
    );
  });
});
