// A plugin screen's keys (Epic 62 story 62.04, README §5.6): the keys the review queue
// (pages/review/keys.ts) and the Studio (studioKeys.ts) have, made generic. Physical keys
// (KeyboardEvent.code), so an Arabic layout's ت is still J and the digits are the digits
// whatever the layout types; J/K mean next and previous in either direction of the page.
//
// A block's keys are on only while the screen has that block (the schema's x-keys); a
// button's key comes from the screen and may not take a block's (the validators refuse the
// clash). Letters are off while a field has focus, except in the line being corrected:
// there Enter (or Mod+Enter) runs the button keyed Enter, Alt+Space replays the clip and
// Esc leaves the field. Enter and Space on a focused button or link are the browser's.
import { useWindowKeydown } from "../../lib/useWindowKeydown";
import type { Block, Button, ScreenDocument } from "./types";

export type ScreenAct =
  | {
      kind:
        | "next"
        | "prev"
        | "check"
        | "playRow"
        | "replay"
        | "loop"
        | "edit"
        | "leave"
        | "undo"
        | "help"
        | "search";
    }
  | { kind: "play"; rate: number }
  | { kind: "nudge"; delta: number }
  | { kind: "candidate"; n: number }
  | { kind: "button"; id: string }
  | { kind: "submit"; form: string };

/** What a screen's keys act on, from its document (keysOf). */
export interface ScreenKeys {
  types: ReadonlySet<Block["type"]>;
  /** a button's chord (normalised) → its id, `<block>:<index>` */
  buttons: ReadonlyMap<string, string>;
  /** the clip's slow rate (Shift+Space) */
  slow: number;
  loop: boolean;
  /** seconds a bracket moves the clip, 0 for none */
  nudge: number;
  /** the id of the form whose submit Mod+Enter runs, when there is one */
  form: string | null;
  /** whether a filters block has a search field (`/` focuses it) */
  search: boolean;
}

/** The id a button has in keys and in the DOM. */
export const buttonId = (block: string, index: number) => `${block}:${index}`;

/** A chord written as the schema writes a button's key, its modifiers in a fixed order. */
export function normaliseChord(key: string): string {
  const parts = key.split("+");
  const code = parts.pop() ?? "";
  const mods = new Set(parts);
  return [mods.has("Mod") && "Mod", mods.has("Shift") && "Shift", mods.has("Alt") && "Alt", code]
    .filter(Boolean)
    .join("+");
}

/** The chord of a key press, in the same form. */
export function chordOf(e: KeyboardEvent): string {
  return [(e.ctrlKey || e.metaKey) && "Mod", e.shiftKey && "Shift", e.altKey && "Alt", e.code]
    .filter(Boolean)
    .join("+");
}

/** The keys of a screen. */
export function keysOf(doc: ScreenDocument): ScreenKeys {
  const types = new Set<Block["type"]>();
  const buttons = new Map<string, string>();
  let slow = 0.75;
  let loop = false;
  let nudge = 0;
  let form: string | null = null;
  let search = false;
  const addButtons = (block: string, list: Button[] | undefined) =>
    (list ?? []).forEach((b, i) => {
      if (b.key) buttons.set(normaliseChord(b.key), buttonId(block, i));
    });
  for (const b of doc.blocks) {
    types.add(b.type);
    switch (b.type) {
      case "actions":
        addButtons(b.id, b.buttons);
        break;
      case "table":
        addButtons(b.id, b.buttons);
        break;
      case "form":
        if (!form) form = b.id;
        if (b.submit.key) buttons.set(normaliseChord(b.submit.key), buttonId(b.id, 0));
        break;
      case "clip_player": {
        const under = (b.rates ?? []).filter((r) => r < 1);
        if (under.length > 0) slow = Math.max(...under);
        loop = b.loop === true;
        nudge = (b.nudge_ms ?? 0) / 1000;
        break;
      }
      case "filters":
        if (b.fields.some((f) => f.kind === "search")) search = true;
        break;
    }
  }
  return { types, buttons, slow, loop, nudge, form, search };
}

const TYPING = new Set(["INPUT", "SELECT", "TEXTAREA"]);

/** Whether an element is the text field of a transcript_line. */
export function isLineField(el: Element | null | undefined): boolean {
  return !!el && el.tagName === "TEXTAREA" && el.hasAttribute("data-screen-line");
}

/** The act of a key press on a screen with `keys`, or null when the screen leaves it be. */
export function screenKeyAction(e: KeyboardEvent, keys: ScreenKeys): ScreenAct | null {
  const target = e.target as HTMLElement | null;
  const mod = e.ctrlKey || e.metaKey;
  const chord = chordOf(e);
  const has = (t: Block["type"]) => keys.types.has(t);
  if (isLineField(target)) {
    if (e.code === "Escape") return { kind: "leave" };
    if (e.altKey && e.code === "Space" && has("clip_player")) return { kind: "replay" };
    if (e.code === "Enter" && !e.shiftKey && !e.altKey) {
      const id = keys.buttons.get("Enter");
      return id ? { kind: "button", id } : null;
    }
    return null;
  }
  if (target && (TYPING.has(target.tagName) || target.isContentEditable)) {
    const form = target.closest?.("[data-screen-form]")?.getAttribute("data-screen-form");
    if (mod && e.code === "Enter" && form) return { kind: "submit", form };
    return null;
  }
  if (
    (e.code === "Enter" || e.code === "Space") &&
    target?.closest?.("button, a, [role='button'], summary")
  )
    return null;
  const button = keys.buttons.get(chord);
  if (button) return { kind: "button", id: button };
  if (chord === "Mod+Enter" && keys.form) return { kind: "submit", form: keys.form };
  if (mod) return e.code === "KeyZ" && !e.altKey ? { kind: "undo" } : null;
  if (e.altKey) return null;
  if (chord === "Shift+Slash") return { kind: "help" };
  if (chord === "Slash") return keys.search ? { kind: "search" } : null;
  if (chord === "KeyU") return { kind: "undo" };
  if (has("queue") || has("lines")) {
    if (chord === "KeyJ" || chord === "ArrowDown") return { kind: "next" };
    if (chord === "KeyK" || chord === "ArrowUp") return { kind: "prev" };
  }
  if (has("table") || has("lines")) {
    if (chord === "KeyX") return { kind: "check" };
    if (chord === "KeyP") return { kind: "playRow" };
  }
  if (has("clip_player")) {
    if (chord === "Space") return { kind: "play", rate: 1 };
    if (chord === "Shift+Space") return { kind: "play", rate: keys.slow };
    if (chord === "KeyR") return { kind: "replay" };
    if (chord === "KeyL" && keys.loop) return { kind: "loop" };
    if (keys.nudge > 0 && chord === "BracketLeft") return { kind: "nudge", delta: -keys.nudge };
    if (keys.nudge > 0 && chord === "BracketRight") return { kind: "nudge", delta: keys.nudge };
  }
  if (has("transcript_line") && chord === "KeyE") return { kind: "edit" };
  if (has("word_picker")) {
    const digit = /^Digit([1-5])$/.exec(chord);
    if (digit) return { kind: "candidate", n: Number(digit[1]) - 1 };
  }
  return null;
}

/**
 * The screen's keys on the window while `enabled` (off while a dialog of its own is open:
 * the dialog has its keys). The handler of the render on screen runs (useWindowKeydown).
 */
export function useScreenKeys(
  keys: ScreenKeys | null,
  enabled: boolean,
  handler: (act: ScreenAct, e: KeyboardEvent) => void
): void {
  useWindowKeydown((e: KeyboardEvent) => {
    if (!keys || !enabled || e.defaultPrevented) return;
    const act = screenKeyAction(e, keys);
    if (!act) return;
    e.preventDefault();
    e.stopPropagation();
    handler(act, e);
  }, true);
}

/** A chord as its key caps read: "Ctrl+F", "Shift+Space", "1". */
export function capsOf(chord: string, mac = false): string {
  return normaliseChord(chord)
    .split("+")
    .map((p) =>
      p === "Mod"
        ? mac
          ? "⌘"
          : "Ctrl"
        : p.startsWith("Key")
          ? p.slice(3)
          : p.startsWith("Digit")
            ? p.slice(5)
            : p === "Escape"
              ? "Esc"
              : p === "Slash"
                ? "/"
                : p === "BracketLeft"
                  ? "["
                  : p === "BracketRight"
                    ? "]"
                    : p
    )
    .join("+");
}
