// Story 62.04: the queue block, a listbox whose active item is aria-activedescendant, each
// item in its own direction.
import { Queue, optionId } from "./Queue";
import { FLAGS } from "../../../test/fixtures/pluginScreen";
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

const common = { more: false, loading: false, onMore: () => {}, label: "Queue" };

describe("Queue", () => {
  it("marks the active item and picks one on click", () => {
    const onSelect = vi.fn();
    renderBlock(
      <Queue
        block={blockOf("q", "queue")}
        rows={FLAGS}
        index={1}
        onSelect={onSelect}
        {...common}
      />,
      {
        lang: "ar",
      }
    );
    const list = screen.getByRole("listbox", { name: "Queue" });
    expect(list.getAttribute("aria-activedescendant")).toBe(optionId("q", 1));
    const opts = screen.getAllByRole("option");
    expect(opts[1]!.getAttribute("aria-selected")).toBe("true");
    expect(opts[0]!.querySelector("bdi")!.getAttribute("dir")).toBe("rtl");
    // a hostile title is text
    expect(opts[1]!.textContent).toContain("<i>title</i>");
    fireEvent.click(opts[0]!);
    expect(onSelect).toHaveBeenCalledWith(0);
  });
  it("says when it is empty", () => {
    renderBlock(
      <Queue block={blockOf("q", "queue")} rows={[]} index={0} onSelect={() => {}} {...common} />
    );
    expect(screen.queryByRole("listbox")).toBeNull();
  });
});
