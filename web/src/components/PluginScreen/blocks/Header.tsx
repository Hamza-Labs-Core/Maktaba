// The header block (story 62.04): a source's counts beside the screen's title, each named
// by the plugin's word for its field (header.<field>, else <field>; the field itself, made
// readable, when it has none).
import { useI18n } from "../../../lib/i18n";
import { field } from "../bind";
import { named, shown, useScreen } from "../context";
import type { HeaderBlock, Row } from "../types";

export function Header({ block, record }: { block: HeaderBlock; record: Row | null }) {
  const scope = useScreen();
  const { n } = useI18n();
  return (
    <dl className="mkt-pscreen-header" data-block={block.id}>
      {block.fields.map((f) => {
        const v = field(record, f.split("."));
        return (
          <div key={f}>
            <dt>{named(scope, [`header.${f}`, f], f)}</dt>
            <dd>{typeof v === "number" && Number.isFinite(v) ? n(v) : shown(v) || "—"}</dd>
          </div>
        );
      })}
    </dl>
  );
}
