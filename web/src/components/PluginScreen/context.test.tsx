// Story 62.04: what every block reads: a row's key, a value as plain text, key caps.
import { render } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { EMPTY_SCOPE, Kbd, rowKey, shown } from "./context";

describe("screen context", () => {
  it("keys a row by its id, else its place", () => {
    expect(rowKey({ id: "f1" }, 3)).toBe("f1");
    expect(rowKey({ id: 7 }, 3)).toBe("7");
    expect(rowKey({ id: { x: 1 } }, 3)).toBe("#3");
    expect(rowKey(null, 0)).toBe("#0");
  });
  it("shows a value as plain text", () => {
    expect(shown("<b>x</b>")).toBe("<b>x</b>");
    expect(shown("\u202Egnol")).toBe("gnol");
  });
  it("writes key caps left to right", () => {
    const { container } = render(<Kbd caps="Ctrl+Enter" />);
    expect(container.querySelector("kbd")!.getAttribute("dir")).toBe("ltr");
  });
  it("shows a key the plugin has no words for as itself", () => {
    expect(EMPTY_SCOPE.word("a.b")).toBe("a.b");
    expect(EMPTY_SCOPE.wordOr("a.b", "fallback")).toBe("fallback");
  });
});
