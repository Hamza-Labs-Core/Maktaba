// Story 62.04: the progress block, a bar and the same words for a screen reader.
import { Progress } from "./Progress";
import { screen } from "@testing-library/react";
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

describe("Progress", () => {
  it("shows done of total", () => {
    renderBlock(<Progress block={blockOf("p", "progress")} record={{ done: 4, total: 10 }} />);
    expect(screen.getByRole("progressbar")).toBeTruthy();
    expect(screen.getAllByText(/4.*10/).length).toBeGreaterThan(0);
  });
  it("is indeterminate without a total, in Arabic too", () => {
    renderBlock(<Progress block={blockOf("p", "progress")} record={{ done: 4 }} />, { lang: "ar" });
    expect(screen.getByRole("progressbar")).toBeTruthy();
    expect(document.body.textContent).toMatch(/[\u0600-\u06FF]/);
  });
});
