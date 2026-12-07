// Story 62.04: the header block shows a record's fields in the person's numbers.
import { Header } from "./Header";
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

describe("Header", () => {
  it("shows each field with the plugin's word, in Arabic", () => {
    const { container } = renderBlock(
      <Header block={blockOf("h", "header")} record={{ open: 12, today: "<b>x</b>" }} />,
      { lang: "ar", scope: scopeOf({ word: (k) => ({ open: "مفتوحة" })[k] ?? k }) }
    );
    expect(container.textContent).toContain("مفتوحة");
    expect(container.textContent).toContain("12");
    expect(container.textContent).toContain("<b>x</b>");
    expect(container.querySelector("b")).toBeNull();
  });
  it("shows a dash for a missing field", () => {
    const { container } = renderBlock(<Header block={blockOf("h", "header")} record={null} />);
    expect(container.querySelectorAll("dd")[0]!.textContent).toBe("—");
  });
});
