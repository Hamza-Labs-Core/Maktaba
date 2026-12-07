// Story 62.04: the key sheet lists the keys of the screen's own blocks and buttons.
import { render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { I18nProvider } from "../../lib/i18n";
import { EVERY_BLOCK } from "../../test/fixtures/pluginScreen";
import { ShortcutSheet, sheetRows } from "./ShortcutSheet";
import type { ScreenDocument } from "./types";

afterEach(() => localStorage.clear());

describe("sheetRows", () => {
  it("lists the blocks' keys and the buttons' own", () => {
    const rows = sheetRows(EVERY_BLOCK, (k) => (k === "action.accept" ? "Accept" : k));
    const caps = rows.map((r) => r.caps);
    for (const c of [
      "J / ↓",
      "X",
      "Space",
      "L",
      "[ / ]",
      "E",
      "1–5",
      "Enter",
      "F",
      "S",
      "Ctrl+Enter",
      "/",
      "?",
    ])
      expect(caps, c).toContain(c);
    expect(rows.find((r) => r.caps === "Enter")!.text).toBe("Accept");
  });
  it("lists only undo and help for a screen without keys", () => {
    const bare: ScreenDocument = {
      screen: 1,
      title: "t",
      layout: "list",
      blocks: [{ type: "notice", id: "n", text: "x" }],
    };
    expect(sheetRows(bare, (k) => k).map((r) => r.caps)).toEqual(["U, Ctrl+Z", "?"]);
  });
});

describe("ShortcutSheet", () => {
  it("is a dialog of key caps in Arabic", () => {
    localStorage.setItem("mkt:locale", "ar");
    const onClose = vi.fn();
    render(
      <I18nProvider>
        <ShortcutSheet doc={EVERY_BLOCK} word={(k) => k} onClose={onClose} />
      </I18nProvider>
    );
    const dialog = screen.getByRole("dialog");
    expect(dialog.querySelectorAll("kbd").length).toBeGreaterThan(5);
    for (const k of dialog.querySelectorAll("kbd")) expect(k.getAttribute("dir")).toBe("ltr");
  });
});
