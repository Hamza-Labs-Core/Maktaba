// Story 62.04: the transcript_line block: the flagged word marked and described, the box
// to correct it, and what changed shown with the way on to Fix everywhere.
import { createRef, type ComponentProps } from "react";
import { TranscriptLine, flagSpans } from "./TranscriptLine";
import { fireEvent, screen } from "@testing-library/react";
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

const src = "قال ابن تيميه رحمه الله";

function line(over: Partial<ComponentProps<typeof TranscriptLine>> = {}) {
  return (
    <TranscriptLine
      block={blockOf("line", "transcript_line")}
      source={src}
      value={src}
      onChange={() => {}}
      dir="rtl"
      flags={flagSpans({ char_start: 8, char_len: 5, reasons: ["not_in_dictionary"] })}
      changed={[]}
      field={createRef()}
      fixCaps="F"
      onReset={() => {}}
      {...over}
    />
  );
}

describe("TranscriptLine", () => {
  it("reads flags safely", () => {
    expect(
      flagSpans([
        { char_start: 4, char_len: 2, reason: "x" },
        { char_start: -1, char_len: 2 },
        "no",
      ])
    ).toEqual([{ char_start: 4, char_len: 2, reasons: ["x"] }]);
  });
  it("marks the flagged word, described by its reasons", () => {
    const { container } = renderBlock(line(), {
      lang: "ar",
      scope: scopeOf({
        wordOr: (k, f) => (k === "reason.not_in_dictionary" ? "ليست في القاموس" : f),
      }),
    });
    const mark = container.querySelector("mark")!;
    expect(mark.textContent).toBe("تيميه");
    const why = document.getElementById(mark.getAttribute("aria-describedby")!)!;
    expect(why.textContent).toBe("ليست في القاموس");
    expect(container.querySelector("textarea")!.getAttribute("dir")).toBe("rtl");
  });
  it("strips new lines from the edit", () => {
    const onChange = vi.fn();
    const { container } = renderBlock(line({ onChange }));
    fireEvent.change(container.querySelector("textarea")!, { target: { value: "a\nb" } });
    expect(onChange).toHaveBeenCalledWith("a b");
  });
  it("shows what changed and the key to fix it everywhere", () => {
    const onReset = vi.fn();
    const { container } = renderBlock(
      line({
        value: "قال ابن تيمية رحمه الله",
        changed: [{ before: "تيميه", after: "تيمية", char_start: 8, char_len: 5 }],
        onReset,
      })
    );
    const box = container.querySelector(".mkt-pscreen-changes")!;
    expect(box.textContent).toContain("تيميه");
    expect(box.textContent).toContain("تيمية");
    expect(box.querySelector("kbd")!.textContent).toBe("F");
    expect(container.querySelector("textarea")!.getAttribute("aria-describedby")).toBe(box.id);
    fireEvent.click(screen.getByRole("button"));
    expect(onReset).toHaveBeenCalled();
  });
});
