// Story 62.04: the filters block, a select of the plugin's options and a search box.
import { createRef } from "react";
import { Filters } from "./Filters";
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

describe("Filters", () => {
  it("offers the plugin's options and reports a change", () => {
    const onChange = vi.fn();
    const words: Record<string, string> = { "filter.status": "Status", "status.open": "Open" };
    renderBlock(
      <Filters
        block={blockOf("f", "filters")}
        values={{ status: "open" }}
        onChange={onChange}
        search={createRef()}
      />,
      { scope: scopeOf({ word: (k) => words[k] ?? k }) }
    );
    const select = screen.getByLabelText("Status") as HTMLSelectElement;
    expect(select.value).toBe("open");
    expect([...select.options].map((o) => o.textContent)).toContain("Open");
    fireEvent.change(select, { target: { value: "skipped" } });
    expect(onChange).toHaveBeenCalledWith("status", "skipped");
    fireEvent.change(screen.getByRole("searchbox"), { target: { value: "تيمية" } });
    expect(onChange).toHaveBeenCalledWith("q", "تيمية");
  });
  it("is a labelled group in Arabic", () => {
    renderBlock(
      <Filters
        block={blockOf("f", "filters")}
        values={{}}
        onChange={() => {}}
        search={createRef()}
      />,
      { lang: "ar" }
    );
    expect(screen.getByRole("group").getAttribute("aria-label")).toMatch(/[\u0600-\u06FF]/);
  });
});
