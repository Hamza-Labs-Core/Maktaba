// The account button at the end of the header and its menu (Epic 11 story 11.15): the
// account's pages, theme and language, and signing out.
import { useCallback, useState } from "react";
import { useLocation, useNavigate } from "react-router-dom";
import { Menu, type MenuItem } from "@ds/components/Menu/Menu";
import { useToast } from "@ds/components/Toast/Toast";
import type { User } from "../../lib/auth";
import { BASE } from "../../lib/basePath";
import { useI18n } from "../../lib/i18n";
import { readMode, setMode, type ThemeMode } from "../../lib/theme";
import { accountEntries, currentEntry } from "../../nav/entries";
import { NavIcon } from "../../nav/icons";
import { sumOf, useNavLabel, useShellNav } from "../../nav/ShellNav";
import { NavCount } from "./NavBits";
import { useSignOut } from "./useSignOut";

const MODES: ThemeMode[] = ["light", "dark", "system"];

export function AccountMenu({ user }: { user: User }) {
  const { t, locale, setLocale } = useI18n();
  const toast = useToast();
  const go = useNavigate();
  const { pathname } = useLocation();
  const nav = useShellNav();
  const label = useNavLabel();
  const [mode, setLocalMode] = useState<ThemeMode>(readMode);
  const signOut = useSignOut(
    useCallback(
      () => toast.show({ id: "sign-out", tone: "warn", message: t("homeOffline.signOut") }),
      [toast, t]
    )
  );
  const entries = accountEntries(nav.who);
  const current = currentEntry(entries, pathname);
  const waiting = sumOf(nav, entries).count;
  const nextLocale = locale === "en" ? "ar" : "en";

  const items: MenuItem[] = [
    ...entries.map((e) => ({
      id: e.to,
      label: label(e),
      href: BASE + e.to,
      icon: <NavIcon name={e.icon} />,
      meta: nav.count(e.to) > 0 ? <NavCount count={nav.count(e.to)} to={e.to} /> : undefined,
      current: e === current,
      onSelect: () => go(e.to),
    })),
    {
      id: "theme",
      separatorBefore: true,
      label: t("settings.theme"),
      icon: <NavIcon name="theme" />,
      meta: t(`settings.theme.${mode}`),
      keepOpen: true,
      onSelect: () => {
        const next = MODES[(MODES.indexOf(mode) + 1) % MODES.length]!;
        setMode(next);
        setLocalMode(next);
      },
    },
    {
      id: "language",
      label: t("settings.language"),
      icon: <NavIcon name="globe" />,
      // the language it changes to, in its own words
      meta: <span lang={nextLocale}>{t(`settings.language.${nextLocale}`)}</span>,
      keepOpen: true,
      onSelect: () => setLocale(nextLocale),
    },
    {
      id: "sign-out",
      separatorBefore: true,
      label: t("nav.signOut"),
      icon: <NavIcon name="signOut" />,
      onSelect: () => void signOut(),
    },
  ];

  return (
    <Menu
      className="mkt-account"
      triggerClassName="mkt-account__button"
      triggerLabel={
        t("nav.accountMenu", { name: user.username }) +
        (waiting > 0 ? ` (${t("nav.waiting", { count: waiting })})` : "")
      }
      align="end"
      trigger={
        <>
          <span aria-hidden="true">{[...user.username.trim()][0]?.toLocaleUpperCase() ?? "?"}</span>
          {waiting > 0 && <span className="mkt-nav-dot mkt-account__dot" aria-hidden="true" />}
        </>
      }
      header={<bdi>{user.username}</bdi>}
      items={items}
    />
  );
}
