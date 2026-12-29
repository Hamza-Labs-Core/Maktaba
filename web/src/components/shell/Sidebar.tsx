// The side menu (Epic 11 story 11.15): the watching pages and the pinned libraries, or the
// Manage groups with their filter, by the area the page belongs to.
import { useEffect, useId, useRef, useState } from "react";
import { Link, useLocation } from "react-router-dom";
import { useAuth } from "../../lib/auth";
import { useI18n } from "../../lib/i18n";
import { usePins } from "../../lib/pins";
import {
  MANAGE_PATH,
  OVERVIEW,
  currentEntry,
  filterGroups,
  fold,
  samePath,
  watchEntries,
  type NavEntry,
  type NavGroup,
} from "../../nav/entries";
import { NavIcon, type IconName } from "../../nav/icons";
import { readGroups, rememberGroup, type OpenGroups } from "../../nav/memory";
import { sumOf, useNavLabel, useShellNav } from "../../nav/ShellNav";
import { NavCount, NavDot, dotNote } from "./NavBits";

export function Sidebar() {
  return (
    <div className="mkt-shell__nav">
      {useShellNav().area === "manage" ? <ManageNav /> : <WatchNav />}
    </div>
  );
}

function SideLink({
  entry,
  current,
  icon,
}: {
  entry: NavEntry;
  current: boolean;
  icon?: IconName;
}) {
  const nav = useShellNav();
  const label = useNavLabel()(entry);
  const dot = nav.dot(entry.to);
  const ref = useRef<HTMLAnchorElement>(null);
  // a deep link far down a long menu: bring its entry into the menu's view
  useEffect(() => {
    if (current) ref.current?.scrollIntoView?.({ block: "nearest" });
  }, [current]);
  return (
    <Link
      ref={ref}
      to={entry.to}
      className={current ? "mkt-nav-link active" : "mkt-nav-link"}
      aria-current={current ? "page" : undefined}
      aria-describedby={dotNote(dot)}
      title={label}
    >
      {icon && <NavIcon name={icon} />}
      <span className="mkt-nav-link__label">{label}</span>
      <NavDot dot={dot} />
      <NavCount count={nav.count(entry.to)} to={entry.to} />
    </Link>
  );
}

function WatchNav() {
  const { t } = useI18n();
  const { user } = useAuth();
  const { who } = useShellNav();
  const { pathname } = useLocation();
  const pins = usePins(user?.id) ?? [];
  const entries = watchEntries(who);
  const pinned = pins.map((p) => ({ to: `/library/${encodeURIComponent(p.id)}`, name: p.name }));
  // a pinned library's own entry is the current one on its pages, not Libraries as well
  const current = currentEntry([...entries, ...pinned], pathname)?.to;
  return (
    <nav className="mkt-side__scroll" aria-label={t("nav.primary")}>
      {entries.map((e) => (
        <SideLink key={e.to} entry={e} icon={e.icon} current={e.to === current} />
      ))}
      {pinned.length > 0 && (
        <>
          <span className="mkt-nav-group" id="mkt-nav-pinned">
            {t("nav.pinned")}
          </span>
          <ul className="mkt-nav-pinned" aria-labelledby="mkt-nav-pinned">
            {pinned.map((p) => (
              <li key={p.to}>
                <Link
                  to={p.to}
                  className={p.to === current ? "mkt-nav-link active" : "mkt-nav-link"}
                  aria-current={p.to === current ? "page" : undefined}
                  title={p.name}
                >
                  <NavIcon name="pin" />
                  <bdi className="mkt-nav-link__label">{p.name}</bdi>
                </Link>
              </li>
            ))}
          </ul>
        </>
      )}
    </nav>
  );
}

function ManageNav() {
  const { t } = useI18n();
  const nav = useShellNav();
  const { pathname } = useLocation();
  const label = useNavLabel();
  const [query, setQuery] = useState("");
  const [open, setOpen] = useState<OpenGroups>(readGroups);
  // the group of the page on screen opens by itself, once per page: it can be closed, and a
  // link to another page of the group opens it again
  const here = nav.current?.group.id ?? null;
  const page = here && `${here} ${samePath(pathname)}`;
  const [arrived, setArrived] = useState<string | null>(null);
  if (page !== arrived) {
    setArrived(page);
    if (here) setOpen((o) => ({ ...o, [here]: true }));
  }
  const filtering = fold(query) !== "";
  const groups = filterGroups(nav.groups, query, label);
  const overview = !filtering || fold(label(OVERVIEW)).includes(fold(query));
  const nothing = groups.length === 0 && !overview;

  function toggle(id: NavGroup["id"]) {
    const next = !open[id];
    setOpen({ ...open, [id]: next });
    rememberGroup(id, next);
  }

  return (
    <>
      <div className="mkt-side__filter">
        <NavIcon name="filter" />
        <input
          type="search"
          value={query}
          onChange={(e) => setQuery(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "Escape" && query) {
              e.preventDefault();
              setQuery("");
            }
          }}
          placeholder={t("nav.filter.placeholder")}
          aria-label={t("nav.filter")}
        />
      </div>
      <nav className="mkt-side__scroll" aria-label={t("nav.admin")}>
        {overview && (
          <SideLink
            entry={OVERVIEW}
            icon={OVERVIEW.icon}
            current={samePath(pathname) === MANAGE_PATH}
          />
        )}
        {groups.map((g) => (
          <Group
            key={g.id}
            group={g}
            open={filtering || !!open[g.id]}
            // while filtering every match shows, whatever was closed
            onToggle={filtering ? undefined : () => toggle(g.id)}
          />
        ))}
        <p className="mkt-side__none" role="status">
          {nothing ? t("nav.filter.none", { q: query.trim() }) : ""}
        </p>
      </nav>
    </>
  );
}

function Group({
  group,
  open,
  onToggle,
}: {
  group: NavGroup;
  open: boolean;
  onToggle?: () => void;
}) {
  const nav = useShellNav();
  const label = useNavLabel();
  const id = useId();
  const sum = sumOf(nav, group.items);
  const dot = open ? null : sum.dot;
  return (
    <div className="mkt-side__group">
      <button
        type="button"
        className="mkt-side__toggle"
        aria-expanded={open}
        aria-controls={id}
        aria-disabled={onToggle ? undefined : true}
        aria-describedby={dotNote(dot)}
        onClick={onToggle}
      >
        <NavIcon name={group.icon} />
        <span className="mkt-nav-link__label">{label(group)}</span>
        <NavDot dot={dot} />
        {!open && <NavCount count={sum.count} />}
        <NavIcon name="chevron" className="mkt-side__chevron" />
      </button>
      <ul id={id} className="mkt-side__list" hidden={!open}>
        {open &&
          group.items.map((e) => (
            <li key={e.to}>
              <SideLink entry={e} current={e.to === nav.current?.entry.to} />
            </li>
          ))}
      </ul>
    </div>
  );
}
