// A paged block's next page (story 62.04): "Load more" while the source says there is more,
// and the loading state while it reads.
import { useI18n } from "../../../lib/i18n";

export function More({
  more,
  loading,
  onMore,
}: {
  more: boolean;
  loading: boolean;
  onMore: () => void;
}) {
  const { t } = useI18n();
  if (loading)
    return (
      <p role="status" className="mkt-pscreen-loading">
        {t("pluginScreen.loading")}
      </p>
    );
  if (!more) return null;
  return (
    <button type="button" className="mkt-pscreen-more" onClick={onMore}>
      {t("pluginScreen.more")}
    </button>
  );
}
