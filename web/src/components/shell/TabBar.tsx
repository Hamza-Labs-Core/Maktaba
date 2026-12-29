// The phone's tab bar (up to 640 px): Home, Libraries, Guide, Search and More.
import { Link, useLocation } from "react-router-dom";
import { useI18n } from "../../lib/i18n";
import { MORE_PATH, currentEntry, tabEntries } from "../../nav/entries";
import { NavIcon } from "../../nav/icons";
import { useNavLabel, useShellNav, type Dot } from "../../nav/ShellNav";
import { NavDot, dotNote } from "./NavBits";

export function TabBar() {
  const { t } = useI18n();
  const { who, hasUpdate, healthDown } = useShellNav();
  const { pathname } = useLocation();
  const label = useNavLabel();
  const tabs = tabEntries(who);
  const current = currentEntry(tabs, pathname);
  // Settings, Updates and System health are behind More on a phone
  const more: Dot | null = healthDown ? "health" : hasUpdate ? "update" : null;
  return (
    <nav className="mkt-shell__tabbar" aria-label={t("nav.primary")}>
      {tabs.map((e) => {
        const dot = e.to === MORE_PATH ? more : null;
        return (
          <Link
            key={e.to}
            to={e.to}
            className={e === current ? "mkt-tab active" : "mkt-tab"}
            aria-current={e === current ? "page" : undefined}
            aria-describedby={dotNote(dot)}
          >
            <span className="mkt-tab__icon" aria-hidden="true">
              <NavIcon name={e.icon} />
              <NavDot dot={dot} />
            </span>
            <span className="mkt-tab__label">{label(e)}</span>
          </Link>
        );
      })}
    </nav>
  );
}
