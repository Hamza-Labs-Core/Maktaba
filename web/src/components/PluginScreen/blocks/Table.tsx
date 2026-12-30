// The table block (story 62.04): up to 8 columns of kinds text, number, time, badge and clip
// (a play button calling the clip action with the row's arguments), an optional checkbox
// per row (`$checked.<id>`), and up to 4 buttons per row. The focused row is `$sel.<id>`:
// X toggles its checkbox and P plays its clip.
import { useI18n } from "../../../lib/i18n";
import { bindText, bindValue, parseBinding } from "../bind";
import { named, rowKey, shown, useScreen } from "../context";
import type { Column, Row, TableBlock } from "../types";
import { ButtonView } from "./Actions";
import { More } from "./More";
import { languageName } from "./pickers";

function clock(sec: number): string {
  const s = Math.max(0, Math.floor(sec));
  const h = Math.floor(s / 3600);
  const mm = String(Math.floor((s % 3600) / 60)).padStart(h ? 2 : 1, "0");
  const ss = String(s % 60).padStart(2, "0");
  return h ? `${h}:${mm}:${ss}` : `${mm}:${ss}`;
}

function Cell({ c, row, rowId, block }: { c: Column; row: Row; rowId: string; block: string }) {
  const scope = useScreen();
  const { bind, playClip, playing } = scope;
  const { t, n, formatDate, locale } = useI18n();
  const ctx = { ...bind, row };
  switch (c.kind) {
    case "number": {
      const v = bindValue(c.value, ctx);
      return <td>{typeof v === "number" && Number.isFinite(v) ? n(v) : shown(v)}</td>;
    }
    case "time": {
      const v = bindValue(c.value, ctx);
      const text =
        typeof v === "number" && Number.isFinite(v)
          ? clock(v)
          : typeof v === "string" && !Number.isNaN(Date.parse(v))
            ? formatDate(v)
            : shown(v);
      return (
        <td>
          <bdi dir="ltr">{text}</bdi>
        </td>
      );
    }
    case "badge": {
      // a value the plugin names a word for (badge.<value>) reads in the person's language
      const v = bindText(c.value, ctx);
      return (
        <td>{v && <bdi className="mkt-pscreen-badge">{named(scope, [`badge.${v}`], v)}</bdi>}</td>
      );
    }
    case "clip": {
      const key = `${block}:${rowId}`;
      return (
        <td>
          {c.clip && (
            <button
              type="button"
              aria-pressed={playing === key}
              onClick={() => playClip(c.clip!, row, key)}
            >
              {t("pluginScreen.clip.play")}
            </button>
          )}
        </td>
      );
    }
    default: {
      const v = shown(bindText(c.value, ctx));
      // a row's `language` is a code: its name reads in the person's language
      const b = c.value ? parseBinding(c.value) : null;
      const isLanguage = b?.root === "row" && b.path[b.path.length - 1] === "language";
      return (
        <td>
          <bdi dir="auto">{isLanguage && v ? languageName(v, locale) : v}</bdi>
        </td>
      );
    }
  }
}

export function Table({
  block,
  rows,
  index,
  onSelect,
  checked,
  onToggle,
  more,
  loading,
  onMore,
}: {
  block: TableBlock;
  rows: Row[];
  index: number;
  onSelect: (i: number) => void;
  checked: readonly string[];
  onToggle: (key: string) => void;
  more: boolean;
  loading: boolean;
  onMore: () => void;
}) {
  const { word } = useScreen();
  const { t } = useI18n();
  if (rows.length === 0 && !loading)
    return (
      <p className="mkt-pscreen-empty" data-block={block.id}>
        {t("pluginScreen.empty")}
      </p>
    );
  const columns = block.columns.slice(0, 8);
  const buttons = (block.buttons ?? []).slice(0, 4);
  return (
    <div className="mkt-pscreen-table" data-block={block.id}>
      <table className="mkt-table">
        <thead>
          <tr>
            {block.select && (
              <th scope="col">
                <span className="mkt-pscreen-sr">{t("pluginScreen.table.check")}</span>
              </th>
            )}
            {columns.map((c, i) => (
              <th key={i} scope="col">
                {word(c.label)}
              </th>
            ))}
            {buttons.length > 0 && (
              <th scope="col">
                <span className="mkt-pscreen-sr">{t("pluginScreen.table.actions")}</span>
              </th>
            )}
          </tr>
        </thead>
        <tbody>
          {rows.map((row, i) => {
            const key = rowKey(row, i);
            return (
              <tr
                key={key}
                aria-current={i === index ? "true" : undefined}
                className={i === index ? "mkt-pscreen-row--active" : undefined}
                onClick={() => onSelect(i)}
                onFocus={() => onSelect(i)}
              >
                {block.select && (
                  <td>
                    <input
                      type="checkbox"
                      aria-label={t("pluginScreen.table.checkRow", { n: i + 1 })}
                      checked={checked.includes(key)}
                      onChange={() => onToggle(key)}
                    />
                  </td>
                )}
                {columns.map((c, j) => (
                  <Cell key={j} c={c} row={row} rowId={key} block={block.id} />
                ))}
                {buttons.length > 0 && (
                  <td className="mkt-pscreen-rowbuttons">
                    {buttons.map((b, j) => (
                      <ButtonView key={j} button={b} id={`${block.id}:${j}`} row={row} />
                    ))}
                  </td>
                )}
              </tr>
            );
          })}
        </tbody>
      </table>
      <More more={more} loading={loading} onMore={onMore} />
    </div>
  );
}
