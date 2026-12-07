// Story 62.04: the word_picker block, a radio group of candidates numbered 1 to 5.
import { WordPicker, candidatesOf } from "./WordPicker";
import { fireEvent, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { renderBlock } from "../../../test/screenBlock";
import { EVERY_BLOCK } from "../../../test/fixtures/pluginScreen";
import type { Block } from "../types";

const blockOf = <T extends Block["type"]>(id: string, _type: T) =>
  EVERY_BLOCK.blocks.find((b) => b.id === id) as Extract<Block, { type: T }>;

afterEach(() => {
  vi.restoreAllMocks();
  localStorage.clear();
});

describe("WordPicker", () => {
  it("reads candidates, at most five", () => {
    expect(candidatesOf(["a", { text: "b", source: "dictionary" }, 3, { text: " " }])).toEqual([
      { text: "a", source: "" },
      { text: "b", source: "dictionary" },
    ]);
    expect(candidatesOf(["1", "2", "3", "4", "5", "6"])).toHaveLength(5);
    expect(candidatesOf("x")).toEqual([]);
  });
  it("picks a candidate", () => {
    const onPick = vi.fn();
    renderBlock(
      <WordPicker
        block={blockOf("pick", "word_picker")}
        candidates={candidatesOf(["تيمية", "تيميّة"])}
        picked={1}
        onPick={onPick}
        dir="rtl"
      />,
      { lang: "ar" }
    );
    const radios = screen.getAllByRole("radio") as HTMLInputElement[];
    expect(radios[1]!.checked).toBe(true);
    fireEvent.click(radios[0]!);
    expect(onPick).toHaveBeenCalledWith(0);
    expect(screen.getByRole("radiogroup")).toBeTruthy();
  });
});
