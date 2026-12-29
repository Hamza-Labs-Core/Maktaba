// The phone's way to everything the tab bar has no room for (/more): Series, Playlists, the
// account's pages, one link to Manage for whoever has it, and signing out. On a wide screen
// the side menu and the account menu list them already.
import { useCallback, useState } from "react";
import { Link } from "react-router-dom";
import { useI18n } from "../../lib/i18n";
import { MANAGE_PATH, moreEntries } from "../../nav/entries";
import { NavIcon } from "../../nav/icons";
import { sumOf, useNavLabel, useShellNav } from "../../nav/ShellNav";
import { NavCount, NavDot, dotNote } from "./NavBits";
import { useSignOut } from "./useSignOut";

export function MoreMenu() {
  const { t } = useI18n();
  const nav = useShellNav();
  const label = useNavLabel();
  const [refused, setRefused] = useState(false);
  const signOut = useSignOut(useCallback(() => setRefused(true), []));
  const manage = sumOf(
    nav,
    nav.groups.flatMap((g) => g.items)
  );
  return (
    <section className="mkt-page mkt-more">
      {/* the menu lists Help itself, so no "?" beside the title */}
      <h1>{t("nav.more")}</h1>
      <ul className="mkt-more__list">
        {moreEntries(nav.who).map((e) => (
          <li key={e.to}>
            <Link to={e.to} className="mkt-more__link">
              <NavIcon name={e.icon} />
              {label(e)}
              <NavCount count={nav.count(e.to)} to={e.to} />
            </Link>
          </li>
        ))}
      </ul>
      {nav.hasManage && (
        <ul className="mkt-more__list">
          <li>
            <Link
              to={MANAGE_PATH}
              className="mkt-more__link"
              aria-describedby={dotNote(manage.dot)}
            >
              <NavIcon name="grid" />
              {t("nav.admin")}
              <NavDot dot={manage.dot} />
              <NavCount count={manage.count} />
            </Link>
          </li>
        </ul>
      )}
      <button
        type="button"
        className="mkt-btn mkt-btn--ghost mkt-more__signout"
        onClick={() => void signOut()}
      >
        {t("nav.signOut")}
      </button>
      {refused && (
        <p className="mkt-alert" role="alert">
          {t("homeOffline.signOut")}
        </p>
      )}
    </section>
  );
}
