// Story 62.04: a screen with every block, in English and Arabic, drawn from a fake home:
// mirrored in Arabic with the clip's time controls left to right, hostile values as text,
// no axe violation, a correction leading to Fix everywhere, keyboard work with undo, and
// the plugin turned off while the screen is open.
import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { ToastProvider } from "@ds/components/Toast/Toast";
import { I18nProvider } from "../../lib/i18n";
import { axeViolations } from "../../test/axe";
import { TestAuth, memberUser } from "../../test/pageHarness";
import {
  EVERY_BLOCK,
  PLUGIN,
  Refusal,
  fakeHome,
  screenAnswer,
} from "../../test/fixtures/pluginScreen";
import { PluginScreen, readSource, undoStack } from "./PluginScreen";

function show(lang: "en" | "ar", home = fakeHome()) {
  localStorage.setItem("mkt:locale", lang);
  vi.spyOn(globalThis, "fetch").mockImplementation(home.fetchMock);
  const view = render(
    <I18nProvider>
      <ToastProvider>
        <TestAuth user={memberUser}>
          <MemoryRouter initialEntries={["/review"]}>
            <Routes>
              <Route path="/review" element={<PluginScreen plugin={PLUGIN} screen="queue" />} />
            </Routes>
          </MemoryRouter>
        </TestAuth>
      </ToastProvider>
    </I18nProvider>
  );
  return { ...view, home };
}

async function ready() {
  await screen.findByRole("heading", { level: 1 });
  await screen.findAllByRole("option");
  await waitFor(() => expect(document.querySelector("[data-block=t] tbody tr")).not.toBeNull());
}

const key = (code: string, init: KeyboardEventInit = {}) =>
  act(() => {
    window.dispatchEvent(
      new KeyboardEvent("keydown", { code, key: "x", bubbles: true, cancelable: true, ...init })
    );
  });

beforeEach(() => {
  undoStack(PLUGIN).length = 0;
});
afterEach(() => {
  vi.restoreAllMocks();
  localStorage.clear();
});

describe("PluginScreen draws every block", () => {
  it.each(["en", "ar"] as const)("in %s, from the plugin's words", async (lang) => {
    const { container } = show(lang);
    await ready();
    const words = screenAnswer(lang).strings;
    expect(screen.getByRole("heading", { level: 1 }).textContent).toBe(words["screen.queue.title"]);
    for (const b of EVERY_BLOCK.blocks)
      expect(container.querySelector(`[data-block="${b.id}"]`), b.id).not.toBeNull();
    expect(screen.getByRole("button", { name: new RegExp(words["action.accept"]!) })).toBeTruthy();
    expect(screen.getByRole("listbox", { name: words["screen.queue.title"] })).toBeTruthy();
    expect(screen.getByRole("columnheader", { name: words["column.word"] })).toBeTruthy();
  });

  it("is mirrored in Arabic, the clip's time controls left to right", async () => {
    const { container } = show("ar");
    await ready();
    expect(document.documentElement.dir).toBe("rtl");
    // the line reads right to left, in its own direction
    expect(container.querySelector("textarea[data-screen-line]")?.getAttribute("dir")).toBe("rtl");
    await waitFor(() =>
      expect(container.querySelector("[data-block=clip] [dir=ltr][role=group]")).not.toBeNull()
    );
    for (const k of container.querySelectorAll("kbd")) expect(k.getAttribute("dir")).toBe("ltr");
  });

  it("names a record's state with the words the home sent, and leaves its text alone", async () => {
    const doc = {
      ...EVERY_BLOCK,
      blocks: EVERY_BLOCK.blocks.map((b) =>
        b.type === "kv" ? { ...b, fields: ["state", "note"] } : b
      ),
    };
    const { strings } = screenAnswer("ar");
    const words = { ...strings, "kv.state": "الحالة", "kv.state.done": "انتهت" };
    const home = fakeHome({
      answer: (lang) => screenAnswer(lang, doc, { strings: words }),
      action: (name) =>
        name === "flags.summary"
          ? { result: { rows: [{ state: "done", note: "done" }], more: false } }
          : undefined,
    });
    const { container } = show("ar", home);
    await ready();
    const values = () =>
      [...container.querySelectorAll("[data-block=kv] dd")].map((d) => d.textContent);
    await waitFor(() => expect(values()).toEqual(["انتهت", "done"]));
    expect(container.querySelector("[data-block=kv] dt")!.textContent).toBe("الحالة");
  });

  it("shows a hostile value as text", async () => {
    const { container } = show("en");
    await ready();
    expect(container.textContent).toContain("<b>x</b>");
    expect(container.textContent).toContain("<script>");
    expect(container.querySelector("section b, section script, section i")).toBeNull();
  });

  it.each(["en", "ar"] as const)(
    "has no axe violation in %s",
    async (lang) => {
      const { container } = show(lang);
      await ready();
      expect(await axeViolations(container)).toEqual([]);
    },
    30_000
  );
});

describe("PluginScreen: a correction leads to Fix everywhere", () => {
  it("shows what changed as one span and opens the dialog with it", async () => {
    const { container, home } = show("en");
    await ready();
    const fix = screen.getByRole("button", { name: /Fix everywhere/ }) as HTMLButtonElement;
    expect(fix.disabled).toBe(true);
    const box = container.querySelector("textarea[data-screen-line]") as HTMLTextAreaElement;
    expect(box.value).toBe("قال ابن تيميه رحمه الله");
    fireEvent.change(box, { target: { value: "قال ابن تيمية رحمه الله" } });
    expect(container.querySelector(".mkt-pscreen-changes")?.textContent).toContain("تيميه");
    expect(container.querySelector(".mkt-pscreen-changes")?.textContent).toContain("تيمية");
    expect(fix.disabled).toBe(false);
    // Accept sends the corrected line and its one change
    fireEvent.click(screen.getByRole("button", { name: /Accept/ }));
    await waitFor(() => expect(home.actions().some((a) => a.name === "flags.resolve")).toBe(true));
    const resolve = home.actions().find((a) => a.name === "flags.resolve")!;
    expect(resolve.args).toEqual({
      flag: "f1",
      text: "قال ابن تيمية رحمه الله",
      changed: [{ before: "تيميه", after: "تيمية", char_start: 8, char_len: 5 }],
    });
  });

  it("opens Fix everywhere from F with the change", async () => {
    const { container } = show("en");
    await ready();
    const box = container.querySelector("textarea[data-screen-line]") as HTMLTextAreaElement;
    fireEvent.change(box, { target: { value: "قال ابن تيمية رحمه الله" } });
    key("KeyF", { key: "ب" });
    const dialog = await screen.findByRole("dialog");
    expect(dialog.textContent).toContain("تيمية");
  });

  it("puts a candidate in the line with its digit", async () => {
    const { container } = show("en");
    await ready();
    key("Digit1", { key: "١" });
    const box = container.querySelector("textarea[data-screen-line]") as HTMLTextAreaElement;
    expect(box.value).toBe("قال ابن تيمية رحمه الله");
  });
});

describe("PluginScreen by keyboard", () => {
  it("moves, accepts, and undoes", async () => {
    const { home } = show("en");
    await ready();
    const list = screen.getByRole("listbox", { name: "Review queue" });
    expect(list.getAttribute("aria-activedescendant")).toBe("pscreen-q-opt-0");
    key("KeyJ", { key: "ت" });
    expect(list.getAttribute("aria-activedescendant")).toBe("pscreen-q-opt-1");
    key("KeyK");
    expect(list.getAttribute("aria-activedescendant")).toBe("pscreen-q-opt-0");
    key("Enter");
    await waitFor(() => expect(home.actions().some((a) => a.name === "flags.resolve")).toBe(true));
    // the item left the queue, the next is active
    await waitFor(() => expect(within(list).getAllByRole("option")).toHaveLength(1));
    expect(undoStack(PLUGIN)).toHaveLength(1);
    key("KeyU");
    await waitFor(() =>
      expect(home.actions().find((a) => a.name === "flags.reopen")?.args).toEqual({ flag: "f1" })
    );
    expect(undoStack(PLUGIN)).toHaveLength(0);
  });

  it("opens the key sheet with ?", async () => {
    show("ar");
    await ready();
    key("Slash", { shiftKey: true, key: "؟" });
    const sheet = await screen.findByRole("dialog");
    expect(within(sheet).getAllByText((_, el) => el?.tagName === "KBD").length).toBeGreaterThan(3);
  });

  it("asks before an action whose plugin asks for a confirm", async () => {
    const home = fakeHome({
      answer: (lang) =>
        screenAnswer(lang, EVERY_BLOCK, { actions: { "flags.skip": { confirm: "confirm.skip" } } }),
    });
    show("en", home);
    await ready();
    key("KeyS");
    const dialog = await screen.findByRole("dialog");
    expect(dialog.textContent).toContain("Skip this word?");
    expect(home.actions().some((a) => a.name === "flags.skip")).toBe(false);
    fireEvent.click(within(dialog).getByRole("button", { name: /Yes|Do it|Continue/i }));
    await waitFor(() => expect(home.actions().some((a) => a.name === "flags.skip")).toBe(true));
  });
});

describe("PluginScreen when the plugin is turned off", () => {
  it("shows the off state on the next action", async () => {
    const home = fakeHome({
      action: (name) => {
        if (name === "flags.skip") throw new Refusal(409, "plugin_off");
        return undefined;
      },
    });
    show("en", home);
    await ready();
    fireEvent.click(screen.getAllByRole("button", { name: /^Skip/ })[0]!);
    const off = await screen.findByTestId("screen-off");
    expect(off.textContent?.replace(/[\u2068\u2069]/g, "")).toContain("Review & correct is off.");
    // a reviewer is not shown the way to turn it on
    expect(within(off).queryByRole("link")).toBeNull();
  });

  it("names a refusal in the person's language", async () => {
    const home = fakeHome({
      action: (name) => {
        if (name === "flags.skip") throw new Refusal(403, "plugin_action_library");
        return undefined;
      },
    });
    show("ar", home);
    await ready();
    fireEvent.click(screen.getAllByRole("button", { name: /^تخطٍّ/ })[0]!);
    const alert = await screen.findByRole("alert");
    expect(alert.textContent).not.toMatch(/plugin_action_library/);
    expect(alert.textContent).toMatch(/[؀-ۿ]/);
  });
});

describe("readSource", () => {
  it("reads rows, a record, and where the next page starts", () => {
    expect(readSource({ rows: [{ id: "a" }], more: true }, null)).toMatchObject({
      rows: [{ id: "a" }],
      more: true,
    });
    const next = readSource({ rows: [{ id: "b" }], more: false }, [{ id: "a" }]);
    expect(next.rows).toEqual([{ id: "a" }, { id: "b" }]);
    expect(readSource({ open: 3 }, null).record).toEqual({ open: 3 });
  });
});
