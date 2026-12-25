// Story 62.04: the table block, its column kinds, checkboxes and row buttons.
import { Table } from "./Table";
import { ROWS } from "../../../test/fixtures/pluginScreen";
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

const common = { more: false, loading: false, onMore: () => {}, onSelect: () => {} };

describe("Table", () => {
  it("draws each kind of column, a hostile value as text", () => {
    const { container } = renderBlock(
      <Table
        block={blockOf("t", "table")}
        rows={ROWS}
        index={0}
        checked={[]}
        onToggle={() => {}}
        {...common}
      />,
      { lang: "ar" }
    );
    const cells = [...container.querySelectorAll("tbody tr")[1]!.querySelectorAll("td")].map(
      (c) => c.textContent ?? ""
    );
    expect(cells).toContain("<script>");
    expect(cells.some((c) => /1.?200/.test(c))).toBe(true);
    // time reads left to right
    expect(container.querySelector("tbody td bdi[dir=ltr]")).not.toBeNull();
    expect(container.querySelector("tbody tr")!.getAttribute("aria-current")).toBe("true");
  });
  it("checks a row and runs a row's button with that row", () => {
    const onToggle = vi.fn();
    const run = vi.fn();
    renderBlock(
      <Table
        block={blockOf("t", "table")}
        rows={ROWS}
        index={0}
        checked={["r2"]}
        onToggle={onToggle}
        {...common}
      />,
      { scope: scopeOf({ run }) }
    );
    const boxes = screen.getAllByRole("checkbox") as HTMLInputElement[];
    expect(boxes[1]!.checked).toBe(true);
    fireEvent.click(boxes[0]!);
    expect(onToggle).toHaveBeenCalledWith("r1");
    fireEvent.click(screen.getAllByRole("button", { name: "action.skip" })[1]!);
    expect(run).toHaveBeenCalledWith(blockOf("t", "table").buttons![0], "t:0", ROWS[1]);
  });
});
