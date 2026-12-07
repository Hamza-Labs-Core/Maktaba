// The progress block (story 62.04, README §7.3): a run's or a deletion's progress from a
// source's row, its first two fields the done and the total (`done`, `total` when it names
// none). A progressbar, with the count read out politely as it changes.
import { ProgressBar } from "@ds/components/ProgressBar/ProgressBar";
import { useI18n } from "../../../lib/i18n";
import { field } from "../bind";
import type { ProgressBlock, Row } from "../types";

const num = (v: unknown) => (typeof v === "number" && Number.isFinite(v) ? v : null);

export function Progress({ block, record }: { block: ProgressBlock; record: Row | null }) {
  const { t, n } = useI18n();
  const [doneField = "done", totalField = "total"] = block.fields ?? [];
  const done = num(field(record, doneField.split(".")));
  const total = num(field(record, totalField.split(".")));
  const known = done !== null && total !== null && total > 0;
  const pct = known ? Math.min(100, (done / total) * 100) : 0;
  const text = known
    ? t("pluginScreen.progress.of", { done: n(done), total: n(total) })
    : t("pluginScreen.progress.unknown");
  return (
    <div className="mkt-pscreen-progress" data-block={block.id}>
      <ProgressBar value={pct} indeterminate={!known} label={text} />
      <p aria-live="polite">{text}</p>
    </div>
  );
}
