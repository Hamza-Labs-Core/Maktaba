// The notice block (story 62.04): one sentence of the plugin's, info or warning (a warning
// is marked by its words and an icon, not colour alone).
import { useI18n } from "../../../lib/i18n";
import { useScreen } from "../context";
import type { NoticeBlock } from "../types";

export function Notice({ block }: { block: NoticeBlock }) {
  const { word } = useScreen();
  const { t } = useI18n();
  const warning = block.tone === "warning";
  return (
    <p
      role="note"
      className={`mkt-pscreen-notice${warning ? " mkt-pscreen-notice--warning" : ""}`}
      data-block={block.id}
    >
      {warning && (
        <span className="mkt-pscreen-notice__tag">{t("pluginScreen.notice.warning")} </span>
      )}
      {word(block.text)}
    </p>
  );
}
