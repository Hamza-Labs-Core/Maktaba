// The lines block (story 62.04; Find Similar's matches made generic, Similar.tsx): a paged
// list of transcript lines, each with its clip, its checkbox and its video's title. A
// listbox (several may be checked) whose active line is aria-activedescendant: J/K move,
// X checks the active line, P plays its clip. The active line's own buttons follow the
// list, so a pointer reaches the same. `$sel.<id>` is the active line, `$checked.<id>` the
// keys of the checked ones.
import type { MutableRefObject } from "react";
import { useI18n } from "../../../lib/i18n";
import { bindDir, bindText } from "../bind";
import { Kbd, rowKey, useScreen } from "../context";
import type { LinesBlock, Row } from "../types";
import { More } from "./More";
import { optionId } from "./Queue";

export function Lines({
  block,
  rows,
  index,
  onSelect,
  checked,
  onToggle,
  more,
  loading,
  onMore,
  label,
  list,
}: {
  block: LinesBlock;
  rows: Row[];
  index: number;
  onSelect: (i: number) => void;
  checked: readonly string[];
  onToggle: (key: string) => void;
  more: boolean;
  loading: boolean;
  onMore: () => void;
  label: string;
  list?: MutableRefObject<HTMLUListElement | null>;
}) {
  const { bind, playClip, playing } = useScreen();
  const { t } = useI18n();
  if (rows.length === 0 && !loading)
    return (
      <p className="mkt-pscreen-empty" data-block={block.id}>
        {t("pluginScreen.empty")}
      </p>
    );
  const active = rows[index];
  const activeKey = active ? rowKey(active, index) : "";
  return (
    <div className="mkt-pscreen-lines" data-block={block.id}>
      <ul
        ref={list}
        role="listbox"
        tabIndex={0}
        aria-label={label}
        aria-multiselectable={block.select ? true : undefined}
        aria-activedescendant={rows.length > 0 ? optionId(block.id, index) : undefined}
        className="mkt-pscreen-list"
      >
        {rows.map((row, i) => {
          const ctx = { ...bind, row };
          const key = rowKey(row, i);
          const on = checked.includes(key);
          const title = block.title ? bindText(block.title, ctx) : "";
          return (
            <li
              key={key}
              id={optionId(block.id, i)}
              role="option"
              aria-selected={block.select ? on : i === index}
              aria-current={block.select && i === index ? "true" : undefined}
              className="mkt-pscreen-option mkt-pscreen-line-row"
              onClick={() => onSelect(i)}
            >
              {block.select && (
                <span
                  aria-hidden="true"
                  className={`mkt-pscreen-check${on ? " mkt-pscreen-check--on" : ""}`}
                  onClick={(e) => {
                    e.stopPropagation();
                    onSelect(i);
                    onToggle(key);
                  }}
                >
                  {on ? "☑" : "☐"}
                </span>
              )}
              <bdi dir={bindDir(block.dir, ctx)} className="mkt-pscreen-option__primary">
                {bindText(block.text, ctx)}
              </bdi>
              {title && (
                <bdi dir="auto" className="mkt-pscreen-option__secondary">
                  {title}
                </bdi>
              )}
              {playing === `${block.id}:${key}` && (
                <span className="mkt-pscreen-badge">{t("pluginScreen.clip.playing")}</span>
              )}
            </li>
          );
        })}
      </ul>
      {active && (block.select || block.clip) && (
        <div
          className="mkt-pscreen-rowbar"
          role="group"
          aria-label={t("pluginScreen.lines.active")}
        >
          {block.select && (
            <button
              type="button"
              aria-pressed={checked.includes(activeKey)}
              onClick={() => onToggle(activeKey)}
            >
              {t("pluginScreen.lines.check")} <Kbd caps="X" />
            </button>
          )}
          {block.clip && (
            <button
              type="button"
              onClick={() => playClip(block.clip!, active, `${block.id}:${activeKey}`)}
            >
              {t("pluginScreen.clip.play")} <Kbd caps="P" />
            </button>
          )}
        </div>
      )}
      <More more={more} loading={loading} onMore={onMore} />
    </div>
  );
}
