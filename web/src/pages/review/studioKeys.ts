// Listen-and-Correct Studio keyboard shortcuts (Epic 61, story 61.02).
// Physical keys (KeyboardEvent.code) so Arabic keyboard layouts work identically.
export type StudioAct =
  | { kind: "next" | "prev" | "replay" | "loop" | "verify" | "skip" | "edit" | "undo" | "leave" }
  | { kind: "play"; rate: number }
  | { kind: "nudge"; delta: number };

export function studioKeyAction(e: KeyboardEvent, inField: boolean): StudioAct | null {
  const mod = e.ctrlKey || e.metaKey;
  if (inField) {
    if (mod && e.code === "Enter") return { kind: "verify" };
    if (e.altKey && e.code === "Space") return { kind: "replay" };
    if (e.code === "Escape") return { kind: "leave" };
    return null;
  }
  if (e.altKey) return null;
  const target = e.target as HTMLElement | null;
  if (
    target &&
    (target.tagName === "INPUT" ||
      target.tagName === "SELECT" ||
      target.tagName === "TEXTAREA" ||
      target.isContentEditable)
  )
    return null;
  if (
    (e.code === "Enter" || e.code === "Space") &&
    target &&
    (target.tagName === "BUTTON" ||
      target.tagName === "A" ||
      Boolean(target.closest?.("button, a, [role='button']")))
  )
    return null;
  if (mod) return e.code === "KeyZ" ? { kind: "undo" } : null;
  switch (e.code) {
    case "KeyJ":
    case "ArrowDown":
      return { kind: "next" };
    case "KeyK":
    case "ArrowUp":
      return { kind: "prev" };
    case "Space":
      return { kind: "play", rate: e.shiftKey ? 0.75 : 1 };
    case "KeyR":
      return { kind: "replay" };
    case "KeyL":
      return { kind: "loop" };
    case "BracketLeft":
      return { kind: "nudge", delta: -0.5 };
    case "BracketRight":
      return { kind: "nudge", delta: 0.5 };
    case "Enter":
      return { kind: "verify" };
    case "KeyE":
      return { kind: "edit" };
    case "KeyS":
      return { kind: "skip" };
    case "KeyU":
      return { kind: "undo" };
  }
  return null;
}
