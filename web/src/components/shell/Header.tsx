// The bar at the top (Epic 11 story 11.15): the name, the Watch / Manage switch, the search
// box, big screen, notifications and the account. In the desktop app it is the window's title
// bar (story 13.10): only the bar itself, the name and the empty parts drag the window ("" is
// Tauri's "this element only"); a control or a popover in it never does.
import { Component, useEffect, useRef, useState, type FormEvent, type ReactNode } from "react";
import { Link, useNavigate } from "react-router-dom";
import { useAuth } from "../../lib/auth";
import { BASE } from "../../lib/basePath";
import { useI18n } from "../../lib/i18n";
import { useShortcuts } from "../../lib/keyboard/shortcuts";
import type { AreaId } from "../../nav/entries";
import { NavIcon } from "../../nav/icons";
import { sumOf, useShellNav } from "../../nav/ShellNav";
import { BigScreenButton } from "../BigScreenButton";
import { FrameStart, WindowControls, useFrameHost } from "../DesktopFrame";
import { NotificationsBell } from "../NotificationsBell";
import { AccountMenu } from "./AccountMenu";
import { dotNote } from "./NavBits";

// A header part that throws while rendering drops out on its own instead of
// taking the whole app down (the route boundary only wraps the page).
class QuietBoundary extends Component<{ children: ReactNode }, { failed: boolean }> {
  state = { failed: false };

  static getDerivedStateFromError() {
    return { failed: true };
  }

  componentDidCatch(error: Error) {
    console.error("[shell] header part failed", error);
  }

  render() {
    return this.state.failed ? null : this.props.children;
  }
}

export function Header() {
  const { user } = useAuth();
  const { t } = useI18n();
  const frame = useFrameHost();
  const drag = frame ? "" : undefined;
  return (
    <header
      className={frame ? "mkt-shell__header mkt-shell__header--frame" : "mkt-shell__header"}
      role="banner"
      data-tauri-drag-region={drag}
    >
      {frame && <FrameStart />}
      <div className="mkt-shell__start" data-tauri-drag-region={drag}>
        <div className="mkt-shell__brand" data-tauri-drag-region={drag}>
          <img src={`${BASE}/icons/icon-192.png`} alt="" width={28} height={28} />
          {t("app.title")}
        </div>
        <AreaSwitch />
      </div>
      <SearchBox />
      <div className="mkt-shell__actions" data-tauri-drag-region={drag}>
        {user && <BigScreenButton />}
        {user && (
          <QuietBoundary>
            <NotificationsBell />
          </QuietBoundary>
        )}
        {user && <AccountMenu user={user} />}
      </div>
      {frame && <WindowControls />}
    </header>
  );
}

/** Watch | Manage: two links, each to where the person was in that area. */
function AreaSwitch() {
  const { t } = useI18n();
  const nav = useShellNav();
  if (!nav.hasManage) return null;
  // while watching, what waits in Manage still shows: a dot on the switch
  const sum = sumOf(
    nav,
    nav.groups.flatMap((g) => g.items)
  );
  const away = nav.area !== "manage";
  const dot = away ? (sum.dot ?? (sum.count > 0 ? "waiting" : null)) : null;
  const option = (area: AreaId, words: string, extra?: ReactNode, note?: string) => (
    <Link
      to={nav.areaLink(area)}
      className={nav.area === area ? "mkt-area__option active" : "mkt-area__option"}
      aria-current={nav.area === area ? "true" : undefined}
      aria-describedby={note}
    >
      {words}
      {extra}
    </Link>
  );
  return (
    <div className="mkt-area" role="group" aria-label={t("nav.area")}>
      {option("watch", t("nav.watch"))}
      {option(
        "manage",
        t("nav.admin"),
        dot && (
          <span
            className={`mkt-nav-dot mkt-nav-dot--${dot}`}
            aria-hidden="true"
            data-testid="manage-dot"
          />
        ),
        dot === "waiting" ? "mkt-shell-manage-waiting" : dotNote(dot)
      )}
      {dot === "waiting" && (
        <span id="mkt-shell-manage-waiting" hidden>
          {t("nav.waiting", { count: sum.count })}
        </span>
      )}
    </div>
  );
}

function SearchBox() {
  const { t } = useI18n();
  const go = useNavigate();
  const { focusSearchRef } = useShortcuts();
  const [q, setQ] = useState("");
  const ref = useRef<HTMLInputElement | null>(null);

  useEffect(() => {
    focusSearchRef(ref.current);
    return () => focusSearchRef(null);
  }, [focusSearchRef]);

  function onSearch(e: FormEvent) {
    e.preventDefault();
    const term = q.trim();
    go(term ? `/search?q=${encodeURIComponent(term)}` : "/search");
  }

  return (
    <form className="mkt-shell__search" role="search" onSubmit={onSearch}>
      <NavIcon name="search" />
      <input
        ref={ref}
        type="search"
        value={q}
        onChange={(e) => setQ(e.target.value)}
        placeholder={t("search.placeholder")}
        aria-label={t("nav.search")}
      />
      <kbd aria-hidden="true">/</kbd>
    </form>
  );
}
