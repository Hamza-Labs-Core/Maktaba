// A plugin screen whose plugin is off (Epic 62 story 62.04, README §5.5): "{name} is off.",
// with the way to turn it on for an admin (Settings → Components). Shown at a path of a
// plugin that is off (to an admin; anyone else gets the app's 404), and when an action of
// an open screen answers plugin_off.
import { Link } from "react-router-dom";
import { COMPONENTS_PATH } from "../../lib/capabilities";
import { bidiIsolate, useI18n } from "../../lib/i18n";

export function ScreenOffPage({ name, admin }: { name: string; admin: boolean }) {
  const { t } = useI18n();
  return (
    <section className="mkt-page mkt-pscreen-off" data-testid="screen-off">
      <h1>{t("pluginScreen.off.title", { name: bidiIsolate(name) })}</h1>
      <p>{admin ? t("pluginScreen.off.admin") : t("pluginScreen.off.viewer")}</p>
      {admin && (
        <Link className="mkt-btn mkt-btn--primary" to={COMPONENTS_PATH}>
          {t("pluginScreen.off.turnOn")}
        </Link>
      )}
    </section>
  );
}
