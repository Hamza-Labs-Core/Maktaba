// Story 62.04: the lines block: several lines may be checked; the active line's buttons
// check it and play its clip, real buttons outside the listbox.
import { Lines } from "./Lines";
import { MATCHES } from "../../../test/fixtures/pluginScreen";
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

const common = { more: true, loading: false, onMore: () => {}, label: "Lines" };

describe("Lines", () => {
  it("checks the active line and plays its clip", () => {
    const onToggle = vi.fn();
    const playClip = vi.fn();
    renderBlock(
      <Lines
        block={blockOf("ls", "lines")}
        rows={MATCHES}
        index={1}
        onSelect={() => {}}
        checked={["m1"]}
        onToggle={onToggle}
        {...common}
      />,
      { scope: scopeOf({ playClip }) }
    );
    const list = screen.getByRole("listbox", { name: "Lines" });
    expect(list.getAttribute("aria-multiselectable")).toBe("true");
    const opts = screen.getAllByRole("option");
    expect(opts[0]!.getAttribute("aria-selected")).toBe("true");
    expect(opts[1]!.getAttribute("aria-current")).toBe("true");
    fireEvent.click(screen.getByRole("button", { name: /Check/ }));
    expect(onToggle).toHaveBeenCalledWith("m2");
    fireEvent.click(screen.getByRole("button", { name: /Play clip/ }));
    expect(playClip).toHaveBeenCalledWith(blockOf("ls", "lines").clip, MATCHES[1], "ls:m2");
    expect(screen.getAllByRole("button")).toHaveLength(3);
  });
});
