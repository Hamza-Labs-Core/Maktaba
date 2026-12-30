// The transcript_line block (story 62.04; the Studio's line editor and the word panel's
// sentence, WordPanel.tsx): one line in its own direction, its flagged words marked (a box
// and an underline, not colour alone) and described by their reasons, and, when editable,
// a labelled text box to correct it. Its text is `$value.<id>`; what changed, word by word,
// is `$sel.<id>.changed` (diffSpans.ts), shown under the box as "before → after" with the
// way on to Fix everywhere, so a correction leads straight to fixing it everywhere.
//
// E puts the cursor on the flagged word, Esc leaves the box, Alt+Space replays the clip and
// Enter runs the screen's Enter button (useScreenKeys).
import { useId, type MutableRefObject } from "react";
import { bidiIsolate, useI18n } from "../../../lib/i18n";
import { pluralKey } from "../../../lib/plural";
import { field } from "../bind";
import { Kbd, named, useScreen } from "../context";
import type { ChangedSpan, TranscriptLineBlock } from "../types";

export interface FlagSpan {
  char_start: number;
  char_len: number;
  reasons: string[];
}

/** A flags binding's value as spans: one span object or a list of them; anything else none. */
export function flagSpans(v: unknown): FlagSpan[] {
  const list = Array.isArray(v) ? v : v && typeof v === "object" ? [v] : [];
  const out: FlagSpan[] = [];
  for (const x of list.slice(0, 20)) {
    const start = field(x, ["char_start"]);
    const len = field(x, ["char_len"]);
    if (typeof start !== "number" || typeof len !== "number" || start < 0 || len <= 0) continue;
    const r = field(x, ["reasons"]) ?? field(x, ["reason"]);
    const reasons = (Array.isArray(r) ? r : [r]).filter(
      (s): s is string => typeof s === "string" && s !== ""
    );
    out.push({ char_start: Math.floor(start), char_len: Math.floor(len), reasons });
  }
  return out.sort((a, b) => a.char_start - b.char_start);
}

/** The line cut at its flags: [text, flag or null] pieces, in code points. */
function pieces(text: string, flags: FlagSpan[]): Array<[string, FlagSpan | null]> {
  const cps = Array.from(text);
  const out: Array<[string, FlagSpan | null]> = [];
  let at = 0;
  for (const f of flags) {
    if (f.char_start < at || f.char_start >= cps.length) continue;
    if (f.char_start > at) out.push([cps.slice(at, f.char_start).join(""), null]);
    const end = Math.min(cps.length, f.char_start + f.char_len);
    out.push([cps.slice(f.char_start, end).join(""), f]);
    at = end;
  }
  if (at < cps.length) out.push([cps.slice(at).join(""), null]);
  return out;
}

export function TranscriptLine({
  block,
  source,
  value,
  onChange,
  dir,
  flags,
  changed,
  field: box,
  fixCaps,
  onReset,
}: {
  block: TranscriptLineBlock;
  source: string;
  value: string;
  onChange: (v: string) => void;
  dir: "rtl" | "ltr" | "auto";
  flags: FlagSpan[];
  changed: ChangedSpan[];
  field: MutableRefObject<HTMLTextAreaElement | null>;
  /** the key caps of the Fix everywhere button for this line, when the screen has one */
  fixCaps: string | null;
  onReset: () => void;
}) {
  const scope = useScreen();
  const { busy } = scope;
  const { t, locale, n } = useI18n();
  const id = useId();
  const textId = `${id}-text`;
  const changesId = `${id}-changes`;
  if (!source && !block.editable)
    return (
      <p className="mkt-pscreen-empty" data-block={block.id}>
        {t("pluginScreen.line.none")}
      </p>
    );
  return (
    <section className="mkt-pscreen-line" data-block={block.id} aria-labelledby={textId}>
      <h2 className="mkt-pscreen-sr" id={textId}>
        {t("pluginScreen.line.title")}
      </h2>
      <p className="mkt-review-sentence mkt-pscreen-line__text" dir={dir}>
        {pieces(source, flags).map(([s, f], i) =>
          f ? (
            <span key={i}>
              <mark className="mkt-review-mark" aria-describedby={`${id}-why-${i}`}>
                {s}
              </mark>
              {/* the reasons describe the mark; hidden, they are read as its description only */}
              <span id={`${id}-why-${i}`} hidden>
                {f.reasons.length > 0
                  ? f.reasons
                      .map((r) => named(scope, [`reason.${r}`], r))
                      .join(t("pluginScreen.line.and"))
                  : t("pluginScreen.line.flagged")}
              </span>
            </span>
          ) : (
            <bdi key={i}>{s}</bdi>
          )
        )}
      </p>
      {block.editable && (
        <>
          <label className="mkt-review-edit mkt-pscreen-line__edit">
            <span>
              {t("pluginScreen.line.label")} <Kbd caps="E" />
            </span>
            <textarea
              ref={box}
              data-screen-line=""
              dir={dir}
              rows={2}
              value={value}
              disabled={busy}
              aria-describedby={changed.length > 0 ? changesId : undefined}
              onChange={(e) => onChange(e.target.value.replace(/[\r\n]+/g, " "))}
            />
          </label>
          <div id={changesId} className="mkt-pscreen-changes" aria-live="polite">
            {changed.length > 0 && (
              <>
                <p>
                  {t(pluralKey(locale, "pluginScreen.line.changes", changed.length), {
                    count: n(changed.length),
                  })}
                </p>
                <ul>
                  {changed.map((c, i) => (
                    <li key={i} dir={dir}>
                      {t("pluginScreen.line.change", {
                        before: bidiIsolate(c.before || "∅"),
                        after: bidiIsolate(c.after || "∅"),
                      })}
                    </li>
                  ))}
                </ul>
                <p className="mkt-pscreen-changes__next">
                  {fixCaps && (
                    <span>
                      {t("pluginScreen.line.fixHint")} <Kbd caps={fixCaps} />
                    </span>
                  )}{" "}
                  <button type="button" onClick={onReset} disabled={busy}>
                    {t("pluginScreen.line.reset")}
                  </button>
                </p>
              </>
            )}
          </div>
        </>
      )}
    </section>
  );
}
