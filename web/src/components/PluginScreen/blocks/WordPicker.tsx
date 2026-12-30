// The word_picker block (story 62.04; the word panel's candidates, WordPanel.tsx): up to five
// candidates for the flagged word of a transcript_line, a radiogroup; 1–5 pick one, which
// puts it in the line in place of the flagged word.
import { useId } from "react";
import { useI18n } from "../../../lib/i18n";
import { field } from "../bind";
import { Kbd, named, useScreen } from "../context";
import type { WordPickerBlock } from "../types";

export interface Candidate {
  text: string;
  source: string;
}

/** A candidates binding's value: strings or {text, source}, at most five. */
export function candidatesOf(v: unknown): Candidate[] {
  const list = Array.isArray(v) ? v : [];
  const out: Candidate[] = [];
  for (const x of list) {
    const text = typeof x === "string" ? x : field(x, ["text"]);
    if (typeof text !== "string" || !text.trim()) continue;
    const source = field(x, ["source"]);
    out.push({ text, source: typeof source === "string" ? source : "" });
    if (out.length === 5) break;
  }
  return out;
}

export function WordPicker({
  block,
  candidates,
  picked,
  onPick,
  dir,
}: {
  block: WordPickerBlock;
  candidates: Candidate[];
  /** the candidate the line now holds, -1 for none */
  picked: number;
  onPick: (i: number) => void;
  dir: "rtl" | "ltr" | "auto";
}) {
  const scope = useScreen();
  const { busy } = scope;
  const { t } = useI18n();
  const id = useId();
  if (candidates.length === 0) return null;
  return (
    <div
      role="radiogroup"
      aria-labelledby={`${id}-label`}
      className="mkt-pscreen-picker"
      data-block={block.id}
    >
      <p id={`${id}-label`}>{t("pluginScreen.picker.label")}</p>
      {candidates.map((c, i) => (
        <label key={`${c.text}-${i}`} className="mkt-pscreen-picker__option">
          <input
            type="radio"
            name={`${id}-candidate`}
            checked={picked === i}
            disabled={busy}
            onChange={() => onPick(i)}
          />
          <Kbd caps={String(i + 1)} /> <bdi dir={dir}>{c.text}</bdi>
          {c.source && <small> {named(scope, [`source.${c.source}`], c.source)}</small>}
        </label>
      ))}
    </div>
  );
}
