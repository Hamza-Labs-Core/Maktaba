// Story 62.04: the notice block is a note in the plugin's words, a warning named as one.
import { Notice } from "./Notice";
import { screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { renderBlock, scopeOf } from "../../../test/screenBlock";
import { EVERY_BLOCK } from "../../../test/fixtures/pluginScreen";
import type { Block } from "../types";

const blockOf = <T extends Block["type"]>(id: string, _type: T) =>
  EVERY_BLOCK.blocks.find((b) => b.id === id) as Extract<Block, { type: T }>;

afterEach(() => {
  vi.restoreAllMocks();
  localStorage.clear();
});

describe("Notice", () => {
  it("is a note in the plugin's words", () => {
    renderBlock(<Notice block={blockOf("n", "notice")} />, {
      scope: scopeOf({ word: (k) => (k === "notice.keys" ? "Press ? for the keys." : k) }),
    });
    expect(screen.getByRole("note").textContent).toBe("Press ? for the keys.");
  });
  it("says a warning is one, not by colour alone", () => {
    renderBlock(<Notice block={{ type: "notice", id: "w", text: "x", tone: "warning" }} />, {
      lang: "ar",
    });
    expect(screen.getByRole("note").textContent).toMatch(/^[\u0600-\u06FF]/);
  });
});
