// Story 62.04: the actions block: each button shows its key, Fix everywhere waits for a change.
import { Actions } from "./Actions";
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

describe("Actions", () => {
  it("shows keys and runs a button", () => {
    const run = vi.fn();
    renderBlock(<Actions block={blockOf("a", "actions")} />, { scope: scopeOf({ run }) });
    const accept = screen.getByRole("button", { name: /action.accept/ });
    expect(accept.getAttribute("aria-keyshortcuts")).toBe("Enter");
    expect(accept.querySelector("kbd")!.getAttribute("dir")).toBe("ltr");
    fireEvent.click(accept);
    expect(run).toHaveBeenCalledWith(blockOf("a", "actions").buttons[0], "a:0", undefined);
  });
  it("keeps Fix everywhere off until the line changed", () => {
    const { unmount } = renderBlock(<Actions block={blockOf("a", "actions")} />);
    expect(
      (screen.getByRole("button", { name: /action.fix_everywhere/ }) as HTMLButtonElement).disabled
    ).toBe(true);
    unmount();
    renderBlock(<Actions block={blockOf("a", "actions")} />, {
      scope: scopeOf({
        bind: { changed: { line: [{ before: "a", after: "b", char_start: 0, char_len: 1 }] } },
      }),
    });
    expect(
      (screen.getByRole("button", { name: /action.fix_everywhere/ }) as HTMLButtonElement).disabled
    ).toBe(false);
  });
});
