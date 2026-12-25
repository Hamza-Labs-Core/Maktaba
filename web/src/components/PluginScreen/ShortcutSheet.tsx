// The shortcut sheet of a plugin screen (Epic 62 story 62.04): `?` opens it, built from the
// screen itself, its blocks' keys and its buttons' (it replaces the review queue's fixed
// sheet, pages/review/Shortcuts.tsx, retired in story 62.11). Key caps are left to right.
import { Modal } from "@ds/components/Modal/Modal";
import { useI18n } from "../../lib/i18n";
import { Kbd } from "./context";
import { capsOf, keysOf } from "./useScreenKeys";
import type { ScreenDocument } from "./types";

export interface SheetRow {
  caps: string;
  /** an app string key, or the plugin's own words (`text`) */
  key?: string;
  text?: string;
}

/** The rows of a screen's sheet, in the order a person meets them. */
export function sheetRows(doc: ScreenDocument, word: (k: string) => string): SheetRow[] {
  const keys = keysOf(doc);
  const has = (t: string) => keys.types.has(t as never);
  const rows: SheetRow[] = [];
  if (has("queue") || has("lines")) {
    rows.push({ caps: "J / ↓", key: "pluginScreen.keys.next" });
    rows.push({ caps: "K / ↑", key: "pluginScreen.keys.prev" });
  }
  if (has("table") || has("lines")) {
    rows.push({ caps: "X", key: "pluginScreen.keys.check" });
    rows.push({ caps: "P", key: "pluginScreen.keys.playRow" });
  }
  if (has("clip_player")) {
    rows.push({ caps: "Space", key: "pluginScreen.keys.play" });
    rows.push({ caps: "Shift+Space", key: "pluginScreen.keys.slow" });
    rows.push({ caps: "R", key: "pluginScreen.keys.replay" });
    if (keys.loop) rows.push({ caps: "L", key: "pluginScreen.keys.loop" });
    if (keys.nudge > 0) rows.push({ caps: "[ / ]", key: "pluginScreen.keys.nudge" });
  }
  if (has("transcript_line")) {
    rows.push({ caps: "E", key: "pluginScreen.keys.edit" });
    rows.push({ caps: "Esc", key: "pluginScreen.keys.leave" });
    if (has("clip_player")) rows.push({ caps: "Alt+Space", key: "pluginScreen.keys.replayInLine" });
  }
  if (has("word_picker")) rows.push({ caps: "1–5", key: "pluginScreen.keys.candidate" });
  for (const b of doc.blocks) {
    const buttons =
      b.type === "actions" || b.type === "table"
        ? (b.buttons ?? [])
        : b.type === "form"
          ? [b.submit]
          : [];
    for (const button of buttons) {
      if (button.key) rows.push({ caps: capsOf(button.key), text: word(button.label) });
    }
  }
  if (keys.form) rows.push({ caps: "Ctrl+Enter", key: "pluginScreen.keys.submit" });
  if (keys.search) rows.push({ caps: "/", key: "pluginScreen.keys.search" });
  rows.push({ caps: "U, Ctrl+Z", key: "pluginScreen.keys.undo" });
  rows.push({ caps: "?", key: "pluginScreen.keys.help" });
  return rows;
}

export function ShortcutSheet({
  doc,
  word,
  onClose,
}: {
  doc: ScreenDocument;
  word: (k: string) => string;
  onClose: () => void;
}) {
  const { t } = useI18n();
  return (
    <Modal open onClose={onClose} title={t("pluginScreen.keys.title")} className="mkt-pscreen-keys">
      <dl className="mkt-pscreen-keys__list">
        {sheetRows(doc, word).map((r, i) => (
          <div key={i}>
            <dt>
              <Kbd caps={r.caps} />
            </dt>
            <dd>{r.text ?? t(r.key!)}</dd>
          </div>
        ))}
      </dl>
    </Modal>
  );
}
