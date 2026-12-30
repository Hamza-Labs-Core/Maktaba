// The queue block (story 62.04; the Review queue's list made generic): a list worked one
// item at a time, a listbox whose active item is aria-activedescendant. J/↓ and K/↑ move
// (the screen's keys); a click picks. Each item's text is in its own direction inside
// <bdi>. The selection is `$sel.<id>`.
import type { MutableRefObject } from "react";
import { useI18n } from "../../../lib/i18n";
import { bindDir, bindText } from "../bind";
import { named, rowKey, useScreen } from "../context";
import type { QueueBlock, Row } from "../types";
import { More } from "./More";

export const optionId = (block: string, index: number) => `pscreen-${block}-opt-${index}`;

export function Queue({
  block,
  rows,
  index,
  onSelect,
  more,
  loading,
  onMore,
  label,
  list,
}: {
  block: QueueBlock;
  rows: Row[];
  index: number;
  onSelect: (i: number) => void;
  more: boolean;
  loading: boolean;
  onMore: () => void;
  label: string;
  list?: MutableRefObject<HTMLUListElement | null>;
}) {
  const scope = useScreen();
  const { bind } = scope;
  const { t } = useI18n();
  if (rows.length === 0 && !loading)
    return (
      <p className="mkt-pscreen-empty" data-block={block.id}>
        {t("pluginScreen.empty")}
      </p>
    );
  return (
    <div className="mkt-pscreen-queue" data-block={block.id}>
      <ul
        ref={list}
        role="listbox"
        tabIndex={0}
        aria-label={label}
        aria-activedescendant={rows.length > 0 ? optionId(block.id, index) : undefined}
        className="mkt-pscreen-list"
      >
        {rows.map((row, i) => {
          const ctx = { ...bind, row };
          const dir = bindDir(block.dir, ctx);
          const badge = block.badge ? bindText(block.badge, ctx) : "";
          const secondary = block.secondary ? bindText(block.secondary, ctx) : "";
          return (
            <li
              key={rowKey(row, i)}
              id={optionId(block.id, i)}
              role="option"
              aria-selected={i === index}
              className="mkt-pscreen-option"
              onClick={() => onSelect(i)}
            >
              <bdi dir={dir} className="mkt-pscreen-option__primary">
                {bindText(block.primary, ctx)}
              </bdi>
              {secondary && (
                <bdi dir="auto" className="mkt-pscreen-option__secondary">
                  {secondary}
                </bdi>
              )}
              {badge && (
                <bdi dir="auto" className="mkt-pscreen-badge">
                  {named(scope, [`badge.${badge}`], badge)}
                </bdi>
              )}
            </li>
          );
        })}
      </ul>
      <More more={more} loading={loading} onMore={onMore} />
    </div>
  );
}
