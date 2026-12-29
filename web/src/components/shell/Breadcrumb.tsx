// "Manage / System" above a Manage page (Epic 11 story 11.15): the way back to the Overview,
// on a phone too, where there is no side menu. The page's own title follows it.
import { Link } from "react-router-dom";
import { useI18n } from "../../lib/i18n";
import { MANAGE_PATH } from "../../nav/entries";
import { useNavLabel, useShellNav } from "../../nav/ShellNav";

export function Breadcrumb() {
  const { t } = useI18n();
  const { current } = useShellNav();
  const label = useNavLabel();
  if (!current) return null;
  return (
    <nav className="mkt-crumbs" aria-label={t("nav.breadcrumb")}>
      <ol>
        <li>
          <Link to={MANAGE_PATH}>{t("nav.admin")}</Link>
        </li>
        <li>{label(current.group)}</li>
      </ol>
    </nav>
  );
}
