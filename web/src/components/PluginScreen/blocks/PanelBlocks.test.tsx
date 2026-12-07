// Story 62.04: kv, badges and text draw as a plugin panel's blocks, values as plain text.
import { Badges, Kv, Text } from "./PanelBlocks";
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

const record = {
  open: 12,
  today: 3,
  badges: ["new", { text: "ok", tone: "good" }],
  note: "<b>x</b>",
};

describe("panel blocks", () => {
  it("draws kv with the plugin's labels", () => {
    const { container } = renderBlock(<Kv block={blockOf("kv", "kv")} record={record} />, {
      scope: scopeOf({ word: (k) => (k === "open" ? "Open" : k) }),
    });
    expect(container.textContent).toContain("Open");
    expect(container.textContent).toContain("12");
  });
  it("draws badges from strings and objects", () => {
    const { container } = renderBlock(<Badges block={blockOf("bd", "badges")} record={record} />);
    expect(container.textContent).toContain("new");
    expect(container.textContent).toContain("ok");
  });
  it("draws text as text", () => {
    const { container } = renderBlock(<Text block={blockOf("tx", "text")} record={record} />);
    expect(container.textContent).toContain("<b>x</b>");
    expect(container.querySelector("b")).toBeNull();
  });
});
