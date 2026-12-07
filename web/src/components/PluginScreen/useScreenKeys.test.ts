// Story 62.04: a screen's keys, with the cases of the review queue's keys (keys.test.ts) and
// the Studio's (studioKeys.test.ts): physical keys whatever the layout types, letters off
// in a field, Enter and Space left to a focused button.
import { renderHook } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { EVERY_BLOCK } from "../../test/fixtures/pluginScreen";
import type { ScreenDocument } from "./types";
import {
  capsOf,
  chordOf,
  isLineField,
  keysOf,
  normaliseChord,
  screenKeyAction,
  useScreenKeys,
} from "./useScreenKeys";

const keys = keysOf(EVERY_BLOCK);

function ev(init: KeyboardEventInit, target?: Element): KeyboardEvent {
  const e = new KeyboardEvent("keydown", { key: "x", bubbles: true, ...init });
  if (target) Object.defineProperty(e, "target", { value: target });
  return e;
}

function el(tag: string, attrs: Record<string, string> = {}): HTMLElement {
  const x = document.createElement(tag);
  for (const [k, v] of Object.entries(attrs)) x.setAttribute(k, v);
  return x;
}

const line = () => el("textarea", { "data-screen-line": "" });

describe("keysOf", () => {
  it("collects the blocks, the buttons' keys and the clip's", () => {
    expect(keys.types.has("queue")).toBe(true);
    expect(keys.buttons.get("Enter")).toBe("a:0");
    expect(keys.buttons.get("KeyF")).toBe("a:1");
    expect(keys.buttons.get("KeyS")).toBe("a:2");
    expect(keys.slow).toBe(0.75);
    expect(keys.loop).toBe(true);
    expect(keys.nudge).toBe(0.5);
    expect(keys.form).toBe("fm");
    expect(keys.search).toBe(true);
  });
  it("writes a chord's modifiers in one order", () => {
    expect(normaliseChord("Shift+Mod+KeyD")).toBe("Mod+Shift+KeyD");
    expect(chordOf(ev({ code: "KeyD", metaKey: true, shiftKey: true }))).toBe("Mod+Shift+KeyD");
    expect(capsOf("Mod+KeyD")).toBe("Ctrl+D");
    expect(capsOf("Mod+KeyD", true)).toBe("⌘+D");
    expect(capsOf("Digit3")).toBe("3");
  });
});

describe("screenKeyAction: an Arabic layout acts as a Latin one", () => {
  it("maps J, K, Space, Enter, F and the digits by their physical keys", () => {
    expect(screenKeyAction(ev({ code: "KeyJ", key: "ت" }), keys)).toEqual({ kind: "next" });
    expect(screenKeyAction(ev({ code: "KeyK", key: "ن" }), keys)).toEqual({ kind: "prev" });
    expect(screenKeyAction(ev({ code: "Space", key: " " }), keys)).toEqual({
      kind: "play",
      rate: 1,
    });
    expect(screenKeyAction(ev({ code: "Enter", key: "Enter" }), keys)).toEqual({
      kind: "button",
      id: "a:0",
    });
    expect(screenKeyAction(ev({ code: "KeyF", key: "ب" }), keys)).toEqual({
      kind: "button",
      id: "a:1",
    });
    expect(screenKeyAction(ev({ code: "Digit2", key: "٢" }), keys)).toEqual({
      kind: "candidate",
      n: 1,
    });
    expect(screenKeyAction(ev({ code: "Digit6", key: "٦" }), keys)).toBeNull();
  });

  it("has the queue's and the Studio's keys", () => {
    expect(screenKeyAction(ev({ code: "ArrowDown" }), keys)).toEqual({ kind: "next" });
    expect(screenKeyAction(ev({ code: "ArrowUp" }), keys)).toEqual({ kind: "prev" });
    expect(screenKeyAction(ev({ code: "Space", shiftKey: true }), keys)).toEqual({
      kind: "play",
      rate: 0.75,
    });
    expect(screenKeyAction(ev({ code: "KeyR", key: "ق" }), keys)).toEqual({ kind: "replay" });
    expect(screenKeyAction(ev({ code: "KeyL", key: "م" }), keys)).toEqual({ kind: "loop" });
    expect(screenKeyAction(ev({ code: "BracketLeft" }), keys)).toEqual({
      kind: "nudge",
      delta: -0.5,
    });
    expect(screenKeyAction(ev({ code: "BracketRight" }), keys)).toEqual({
      kind: "nudge",
      delta: 0.5,
    });
    expect(screenKeyAction(ev({ code: "KeyE", key: "ث" }), keys)).toEqual({ kind: "edit" });
    expect(screenKeyAction(ev({ code: "KeyS", key: "س" }), keys)).toEqual({
      kind: "button",
      id: "a:2",
    });
    expect(screenKeyAction(ev({ code: "KeyU" }), keys)).toEqual({ kind: "undo" });
    expect(screenKeyAction(ev({ code: "KeyZ", ctrlKey: true }), keys)).toEqual({ kind: "undo" });
    expect(screenKeyAction(ev({ code: "KeyZ", metaKey: true }), keys)).toEqual({ kind: "undo" });
    expect(screenKeyAction(ev({ code: "Slash", shiftKey: true }), keys)).toEqual({ kind: "help" });
    expect(screenKeyAction(ev({ code: "Slash" }), keys)).toEqual({ kind: "search" });
    expect(screenKeyAction(ev({ code: "KeyX" }), keys)).toEqual({ kind: "check" });
    expect(screenKeyAction(ev({ code: "KeyP" }), keys)).toEqual({ kind: "playRow" });
    expect(screenKeyAction(ev({ code: "Enter", ctrlKey: true }), keys)).toEqual({
      kind: "submit",
      form: "fm",
    });
  });

  it("leaves a key alone when the screen has no block for it", () => {
    const bare: ScreenDocument = {
      screen: 1,
      title: "t",
      layout: "list",
      blocks: [{ type: "notice", id: "n", text: "n.t" }],
    };
    const k = keysOf(bare);
    for (const code of ["KeyJ", "Space", "KeyE", "Digit1", "KeyX", "Slash", "KeyL"])
      expect(screenKeyAction(ev({ code }), k), code).toBeNull();
    // the keys every screen has
    expect(screenKeyAction(ev({ code: "KeyU" }), k)).toEqual({ kind: "undo" });
    expect(screenKeyAction(ev({ code: "Slash", shiftKey: true }), k)).toEqual({ kind: "help" });
  });
});

describe("screenKeyAction in fields", () => {
  it("types letters in the line and saves with Enter (or Mod+Enter)", () => {
    expect(screenKeyAction(ev({ code: "KeyJ", key: "ت" }, line()), keys)).toBeNull();
    expect(screenKeyAction(ev({ code: "KeyF" }, line()), keys)).toBeNull();
    expect(screenKeyAction(ev({ code: "Digit1" }, line()), keys)).toBeNull();
    expect(screenKeyAction(ev({ code: "Enter" }, line()), keys)).toEqual({
      kind: "button",
      id: "a:0",
    });
    expect(screenKeyAction(ev({ code: "Enter", ctrlKey: true }, line()), keys)).toEqual({
      kind: "button",
      id: "a:0",
    });
    expect(screenKeyAction(ev({ code: "Enter", shiftKey: true }, line()), keys)).toBeNull();
  });
  it("allows Alt+Space and Escape in the line", () => {
    expect(screenKeyAction(ev({ code: "Space", altKey: true }, line()), keys)).toEqual({
      kind: "replay",
    });
    expect(screenKeyAction(ev({ code: "Escape" }, line()), keys)).toEqual({ kind: "leave" });
    expect(isLineField(line())).toBe(true);
    expect(isLineField(el("textarea"))).toBe(false);
  });
  it("leaves other fields alone, but Mod+Enter in a form's field submits it", () => {
    const input = el("input");
    expect(screenKeyAction(ev({ code: "KeyJ" }, input), keys)).toBeNull();
    expect(screenKeyAction(ev({ code: "Enter" }, input), keys)).toBeNull();
    expect(screenKeyAction(ev({ code: "Space" }, el("select")), keys)).toBeNull();
    const editable = el("div");
    Object.defineProperty(editable, "isContentEditable", { value: true });
    expect(screenKeyAction(ev({ code: "KeyJ" }, editable), keys)).toBeNull();
    const form = el("form", { "data-screen-form": "fm" });
    const field = el("input");
    form.append(field);
    expect(screenKeyAction(ev({ code: "Enter", metaKey: true }, field), keys)).toEqual({
      kind: "submit",
      form: "fm",
    });
  });
});

describe("screenKeyAction on a focused button or link", () => {
  it("does not take Enter or Space from a button or a link", () => {
    for (const tag of ["button", "a"]) {
      expect(screenKeyAction(ev({ code: "Enter" }, el(tag)), keys), tag).toBeNull();
      expect(screenKeyAction(ev({ code: "Space" }, el(tag)), keys), tag).toBeNull();
    }
    const inside = el("span");
    el("button").append(inside);
    expect(screenKeyAction(ev({ code: "Space" }, inside), keys)).toBeNull();
  });
  it("still takes the other keys there", () => {
    expect(screenKeyAction(ev({ code: "KeyJ" }, el("button")), keys)).toEqual({ kind: "next" });
  });
  it("takes no Alt chord outside the line", () => {
    expect(screenKeyAction(ev({ code: "KeyJ", altKey: true }), keys)).toBeNull();
  });
});

describe("useScreenKeys", () => {
  it("runs the act and keeps the key from the page, only while enabled", () => {
    const handler = vi.fn();
    const { rerender, unmount } = renderHook(({ on }) => useScreenKeys(keys, on, handler), {
      initialProps: { on: true },
    });
    const e = new KeyboardEvent("keydown", {
      code: "KeyJ",
      key: "ت",
      bubbles: true,
      cancelable: true,
    });
    window.dispatchEvent(e);
    expect(handler).toHaveBeenCalledWith({ kind: "next" }, e);
    expect(e.defaultPrevented).toBe(true);
    rerender({ on: false });
    window.dispatchEvent(new KeyboardEvent("keydown", { code: "KeyJ", bubbles: true }));
    expect(handler).toHaveBeenCalledTimes(1);
    unmount();
  });
});
