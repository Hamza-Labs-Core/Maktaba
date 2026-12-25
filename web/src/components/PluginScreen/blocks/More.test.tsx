// Story 62.04: a list's next page.
import { More } from "./More";
import { fireEvent, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { renderBlock } from "../../../test/screenBlock";

afterEach(() => {
  vi.restoreAllMocks();
  localStorage.clear();
});

describe("More", () => {
  it("asks for the next page", () => {
    const onMore = vi.fn();
    renderBlock(<More more loading={false} onMore={onMore} />);
    fireEvent.click(screen.getByRole("button"));
    expect(onMore).toHaveBeenCalled();
  });
  it("says it is loading, and is nothing at the end", () => {
    renderBlock(<More more loading onMore={() => {}} />);
    expect(screen.getByRole("status")).toBeTruthy();
  });
  it("is nothing at the end", () => {
    const { container } = renderBlock(<More more={false} loading={false} onMore={() => {}} />);
    expect(container.querySelector("button, [role=status]")).toBeNull();
  });
});
