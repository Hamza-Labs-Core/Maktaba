// Story 62.04: Fix everywhere. The preview counts per library ("at least" when the count
// stopped early), the two modes and what each means for future transcripts, an admin's
// libraries and rule scope, and the run it starts.
import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { MemoryRouter } from "react-router-dom";
import { I18nProvider } from "../../lib/i18n";
import { axeViolations } from "../../test/axe";
import { PLUGIN, Refusal, fakeHome } from "../../test/fixtures/pluginScreen";
import { FixDialog, readPreview } from "./FixDialog";
import { resetLibraryOptions } from "./blocks/pickers";

const span = { before: "تيميه", after: "تيمية", char_start: 8, char_len: 5 };
const PREVIEW = {
  result: {
    per_library: [
      { library_id: "lib-1", matches: 1, videos: 1, complete: true },
      { library_id: "lib-2", matches: 40, videos: 12, complete: false },
    ],
    examples: [
      { text: "ابن تيميه قال", direction: "rtl", video_title: "درس", clip: { url: "/stream/c1" } },
      { context: "x", clip_url: "https://evil.example/a.mp3" },
    ],
  },
};

function show(
  over: {
    admin?: boolean;
    lang?: "en" | "ar";
    spans?: (typeof span)[];
    library?: string | null;
  } = {},
  home = fakeHome({
    action: (name) => {
      if (name === "fix.preview") return PREVIEW;
      if (name === "fix.start") return { result: { run: "run-1" }, undo_args: { run: "run-1" } };
      return undefined;
    },
  })
) {
  localStorage.setItem("mkt:locale", over.lang ?? "en");
  resetLibraryOptions();
  vi.spyOn(globalThis, "fetch").mockImplementation(async (input, init) => {
    if (String(input).includes("/api/libraries/summary"))
      return new Response(
        JSON.stringify({
          items: [
            { id: "lib-1", name: "Lessons" },
            { id: "lib-2", name: "Lectures" },
          ],
        }),
        { headers: { "Content-Type": "application/json" } }
      );
    return home.fetchMock(input, init);
  });
  const onStarted = vi.fn();
  const onOff = vi.fn();
  const onClose = vi.fn();
  const view = render(
    <I18nProvider>
      <MemoryRouter>
        <FixDialog
          plugin={PLUGIN}
          spans={over.spans ?? [span]}
          library={over.library === undefined ? "lib-1" : over.library}
          admin={!!over.admin}
          onClose={onClose}
          onStarted={onStarted}
          onOff={onOff}
        />
      </MemoryRouter>
    </I18nProvider>
  );
  return { ...view, home, onStarted, onOff, onClose };
}

afterEach(() => {
  vi.restoreAllMocks();
  localStorage.clear();
});

describe("readPreview", () => {
  it("reads counts and three examples, a clip only from this home", () => {
    const p = readPreview(PREVIEW.result);
    expect(p.perLibrary[1]).toEqual({
      library_id: "lib-2",
      matches: 40,
      videos: 12,
      complete: false,
    });
    expect(p.examples[0]).toEqual({
      text: "ابن تيميه قال",
      title: "درس",
      dir: "rtl",
      clip: "/stream/c1",
    });
    expect(p.examples[1]!.clip).toBeNull();
    expect(readPreview("nonsense")).toEqual({ perLibrary: [], examples: [] });
  });
});

describe("FixDialog", () => {
  it("previews the change in this library for a reviewer and starts the run", async () => {
    const { home, onStarted } = show();
    const dialog = screen.getByRole("dialog");
    expect(dialog.textContent).toContain("تيميه");
    // a reviewer has no library choice and no rule scope
    expect(within(dialog).queryByText(/Every library/)).toBeNull();
    await waitFor(() =>
      expect(home.actions().find((a) => a.name === "fix.preview")?.args).toEqual({
        before: "تيميه",
        after: "تيمية",
        match_mode: "exact",
        libraries: ["lib-1"],
      })
    );
    await waitFor(() => expect(dialog.textContent).toMatch(/at least/i));
    const start = within(dialog).getByRole("button", { name: /Start|Fix/ }) as HTMLButtonElement;
    await waitFor(() => expect(start.disabled).toBe(false));
    fireEvent.click(within(dialog).getByRole("switch"));
    fireEvent.click(start);
    await waitFor(() => expect(onStarted).toHaveBeenCalled());
    expect(home.actions().find((a) => a.name === "fix.start")?.args).toEqual({
      before: "تيميه",
      after: "تيمية",
      match_mode: "exact",
      libraries: ["lib-1"],
      future: { on: true, scope: "library" },
    });
    expect(onStarted.mock.calls[0]![0]).toEqual({
      result: { run: "run-1" },
      undo_args: { run: "run-1" },
    });
  });

  it("says what each mode does for future transcripts", async () => {
    show();
    const dialog = screen.getByRole("dialog");
    const exactText = dialog.querySelector(".mkt-pscreen-fix__future")!.textContent;
    fireEvent.click(within(dialog).getAllByRole("radio")[1]!);
    expect(dialog.querySelector(".mkt-pscreen-fix__future")!.textContent).not.toBe(exactText);
  });

  it("asks which change when the line has several", () => {
    show({ spans: [span, { before: "الايمان", after: "الإيمان", char_start: 22, char_len: 7 }] });
    expect(screen.getAllByRole("radio")).toHaveLength(4);
  });

  it("lets an admin fix all libraries with a home-wide rule", async () => {
    const { home } = show({ admin: true });
    const dialog = screen.getByRole("dialog");
    fireEvent.click(within(dialog).getByRole("radio", { name: /Every library/i }));
    await waitFor(() =>
      expect(
        home
          .actions()
          .filter((a) => a.name === "fix.preview")
          .at(-1)?.args
      ).toEqual({
        before: "تيميه",
        after: "تيمية",
        match_mode: "exact",
      })
    );
    fireEvent.click(within(dialog).getByRole("switch"));
    expect(within(dialog).getAllByRole("radio").length).toBeGreaterThan(5);
  });

  it("closes into the off state when the plugin was turned off", async () => {
    const { onOff } = show(
      {},
      fakeHome({
        action: () => {
          throw new Refusal(409, "plugin_off");
        },
      })
    );
    await waitFor(() => expect(onOff).toHaveBeenCalled());
  });

  it.each(["en", "ar"] as const)(
    "has no axe violation in %s",
    async (lang) => {
      show({ lang, admin: true });
      const dialog = screen.getByRole("dialog");
      await waitFor(() => expect(dialog.getAttribute("aria-busy") ?? "").not.toBe("true"));
      expect(await axeViolations(dialog)).toEqual([]);
    },
    30_000
  );
});
