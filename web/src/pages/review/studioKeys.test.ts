import { describe, expect, it } from "vitest";
import { studioKeyAction } from "./studioKeys";

const ev = (init: KeyboardEventInit) => new KeyboardEvent("keydown", init);

describe("studioKeyAction", () => {
  it("maps physical keys identically under Arabic layouts", () => {
    expect(studioKeyAction(ev({ code: "KeyJ", key: "ت" }), false)).toEqual({ kind: "next" });
    expect(studioKeyAction(ev({ code: "KeyK", key: "ن" }), false)).toEqual({ kind: "prev" });
    expect(studioKeyAction(ev({ code: "KeyL", key: "م" }), false)).toEqual({ kind: "loop" });
    expect(studioKeyAction(ev({ code: "Space", shiftKey: true }), false)).toEqual({
      kind: "play",
      rate: 0.75,
    });
    expect(studioKeyAction(ev({ code: "BracketLeft" }), false)).toEqual({
      kind: "nudge",
      delta: -0.5,
    });
    expect(studioKeyAction(ev({ code: "BracketRight" }), false)).toEqual({
      kind: "nudge",
      delta: 0.5,
    });
  });

  it("suppresses letters while typing but allows Ctrl+Enter, Alt+Space, and Escape", () => {
    expect(studioKeyAction(ev({ code: "KeyJ", key: "j" }), true)).toBeNull();
    expect(studioKeyAction(ev({ code: "Enter", ctrlKey: true }), true)).toEqual({ kind: "verify" });
    expect(studioKeyAction(ev({ code: "Space", altKey: true }), true)).toEqual({ kind: "replay" });
    expect(studioKeyAction(ev({ code: "Escape" }), true)).toEqual({ kind: "leave" });
  });

  it("does not intercept Enter or Space when focus is on a button or link", () => {
    const btn = document.createElement("button");
    const enterOnBtn = ev({ code: "Enter" });
    Object.defineProperty(enterOnBtn, "target", { value: btn });
    expect(studioKeyAction(enterOnBtn, false)).toBeNull();

    const spaceOnBtn = ev({ code: "Space" });
    Object.defineProperty(spaceOnBtn, "target", { value: btn });
    expect(studioKeyAction(spaceOnBtn, false)).toBeNull();

    const link = document.createElement("a");
    const enterOnLink = ev({ code: "Enter" });
    Object.defineProperty(enterOnLink, "target", { value: link });
    expect(studioKeyAction(enterOnLink, false)).toBeNull();

    // Non-activation shortcuts (like J) still work when a button happens to be focused.
    const nextOnBtn = ev({ code: "KeyJ" });
    Object.defineProperty(nextOnBtn, "target", { value: btn });
    expect(studioKeyAction(nextOnBtn, false)).toEqual({ kind: "next" });
  });
});
