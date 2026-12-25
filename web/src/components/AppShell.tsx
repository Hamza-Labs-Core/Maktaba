// Top-level app shell: skip-link, header (brand + global search +
// theme/lang + user), side nav (desktop) / bottom tab bar (≤640px),
// content outlet. Lives inside <RequireAuth> so it never renders
// without a user. Stories 11.7 (responsive), 11.9 (search focus ref),
// 11.10 (update toast), 11.11 (skip-link + landmarks).
import {
  Component,
  Suspense,
  useEffect,
  useRef,
  useState,
  type FormEvent,
  type ReactNode,
} from "react";
import { Outlet, NavLink, useLocation, useNavigate, useNavigationType } from "react-router-dom";
import { RouteErrorBoundary } from "./RouteErrorBoundary";
import { OfflineBanner } from "./OfflineBanner";
import { useToast } from "@ds/components/Toast/Toast";
import { useAuth } from "../lib/auth";
import { usePins } from "../lib/pins";
import { useI18n } from "../lib/i18n";
import { useShortcuts } from "../lib/keyboard/shortcuts";
import { applyServiceWorkerUpdate, type SwUpdateDetail } from "../lib/pwa";
import { ThemeToggle } from "./ThemeToggle";
import { LangToggle } from "./LangToggle";
import { BigScreenButton } from "./BigScreenButton";
import { FrameStart, WindowControls, useFrameHost } from "./DesktopFrame";
import { NotificationsBell } from "./NotificationsBell";
import { updateAvailable, useUpdateStatus } from "../lib/updates";
import { useSystemStatus } from "../lib/systemStatus";
import { useNewErrors } from "../lib/newErrors";
import { CrashReportsQuestion } from "./CrashReportsSetting";
import { UpdateBanner } from "./UpdateBanner";
import { MacPermissionsReminder } from "./MacPermissions/MacPermissionsReminder";
import { TelemetryPrompt } from "./TelemetryPrompt";
import { IS_REMOTE, SERVER_PAGES } from "../lib/edition";
import { useMyParental, type MyParental } from "../lib/parental";
import { useFeatureGate } from "../lib/capabilities";
import { useFlag } from "../lib/flags";
import { navEntries, usePluginScreens } from "./PluginScreen/screens";
import type { ScreenEntry } from "./PluginScreen/types";

// Where the update badge sits (Story 28.6): Settings in the sidebar and
// the More menu, and More in the phone tab bar (Settings lives behind it).
const BADGED: ReadonlySet<string> = new Set(["/settings", "/more"]);

// UpdateDot is the badge: a dot over the nav icon, positioned absolutely
// so it never moves the layout; the badged link is described by
// UPDATE_DESC ("Update available"), its name stays the same.
const UPDATE_DESC = "mkt-shell-update-badge";
function UpdateDot() {
  return <span className="mkt-update-dot" aria-hidden="true" data-testid="update-badge" />;
}

// The red dot on "System health" (and on More, on the phone) while the
// system status is down, for admins; HEALTH_DESC says so to a screen reader.
const HEALTH_PATH = "/admin/health";
const ERRORS_PATH = "/admin/errors";
const HEALTH_DESC = "mkt-shell-health-badge";
function HealthDot() {
  return (
    <span className="mkt-update-dot mkt-health-dot" aria-hidden="true" data-testid="health-badge" />
  );
}

// Where "/" opens (Epic 42.5): the remote edition opens on the home's status
// (pages/RemoteHome), every other edition on Home.
const HOME = IS_REMOTE
  ? ({ to: "/", key: "nav.status", icon: "♥" } as const)
  : ({ to: "/", key: "nav.home", icon: "⌂" } as const);

// Everyone's pages: watching. Running the server (processing, transcription, settings)
// is the admins' (ADMIN below), and the API refuses anyone else on those routes.
// Home ("/") matches only itself (`end`), or it would be current on every page.
const NAV = [
  HOME,
  { to: "/library", key: "nav.libraries", icon: "▦" },
  { to: "/series", key: "nav.series", icon: "▤" },
  { to: "/playlists", key: "nav.playlists", icon: "≡" },
  { to: "/guide", key: "nav.guide", icon: "▥" },
  { to: "/search", key: "nav.search", icon: "⌕" },
] as const;

// The phone tab bar: Home, Libraries, Guide, Search and "More" (Series, the account
// pages and, for admins, the admin pages live behind More: /more).
const TABS = [
  HOME,
  { to: "/library", key: "nav.libraries", icon: "▦" },
  { to: "/guide", key: "nav.guide", icon: "▥" },
  { to: "/search", key: "nav.search", icon: "⌕" },
  { to: "/more", key: "nav.more", icon: "⋯" },
] as const;

// Series and Playlists have no room on the phone tab bar: the More page lists them first.
const SERIES = NAV[2];
const PLAYLISTS = NAV[3];

// Secondary nav is sidebar-only (kept out of the compact bottom tab bar);
// these surfaces are reachable by every authenticated user. The billing and cloud
// status entries are server pages, so a player build (Epic 42.5) leaves them out.
const SERVER_SECONDARY: ReadonlySet<string> = new Set(["/settings/subscription", "/cloud/status"]);
const SECONDARY = [
  { to: "/account", key: "nav.account", icon: "◐" },
  { to: "/account/devices", key: "nav.devices", icon: "▢" },
  { to: "/account/connect", key: "nav.connectApp", icon: "⌗" },
  { to: "/account/sessions", key: "nav.sessions", icon: "⧉" },
  { to: "/account/tokens", key: "nav.tokens", icon: "⚿" },
  { to: "/account/history", key: "nav.history", icon: "◷" },
  { to: "/account/preferences", key: "nav.preferences", icon: "◑" },
  { to: "/settings/subscription", key: "nav.billing", icon: "◈" },
  { to: "/cloud/status", key: "nav.cloudStatus", icon: "☁" },
  { to: "/help", key: "nav.help", icon: "?" },
].filter((item) => SERVER_PAGES || !SERVER_SECONDARY.has(item.to));

// Epic 57 (parental controls). A restricted account gets no link to what the home
// refuses it (403 `restricted`: it mints no personal access token). A guardian who
// is not an admin gets the way to Family (their children's limits, requests, time)
// here; an admin has it in the Manage group, with the count of waiting requests. The home decides both; this only spares a dead link.
const RESTRICTED_HIDDEN: ReadonlySet<string> = new Set(["/account/tokens"]);
const FAMILY = { to: "/family", key: "nav.family", icon: "◴" };

/** The secondary entries for this account (`manage`: it has the Manage group). */
export function secondaryNav(
  parental: Pick<MyParental, "restricted" | "children">,
  manage: boolean
): ReadonlyArray<{ to: string; key: string; icon: string }> {
  if (parental.restricted) return SECONDARY.filter((item) => !RESTRICTED_HIDDEN.has(item.to));
  if (manage || parental.children.length === 0) return SECONDARY;
  // before Help, which stays last
  const help = SECONDARY.findIndex((item) => item.to === "/help");
  const at = help < 0 ? SECONDARY.length : help;
  return [...SECONDARY.slice(0, at), FAMILY, ...SECONDARY.slice(at)];
}

// Admin nav ("Manage") is sidebar-only and rendered only for admins, in the editions
// that have the server pages (not the player, Epic 42.5). The pages re-check the
// principal server-side, so this is purely a UX affordance.
// Live TV's own page only: TV changes (/admin/live-tv/changes) has its own entry
const LIVE_TV_PATH = "/admin/live-tv";

const ADMIN = [
  { to: "/queue", key: "nav.queue", icon: "⚙" },
  { to: "/transcription", key: "nav.transcription", icon: "✎" },
  // Epic 52's word review entry gave way to Review & correct's own (Epic 62 story 62.11):
  // its screens' nav joins this list (withPluginScreens) while the plugin is on
  { to: "/settings", key: "nav.settings", icon: "☰" },
  { to: "/admin/libraries", key: "nav.admin.libraries", icon: "▣" },
  { to: "/queue/libraries", key: "nav.libraryDashboard", icon: "▧" },
  { to: "/admin/users", key: "nav.admin.users", icon: "◉" },
  // Epic 57: family settings (restricted accounts, their rules, requests and time)
  FAMILY,
  { to: "/admin/library-acl", key: "nav.admin.libraryAcl", icon: "▦" },
  // Epic 57 story 57.17: the age ratings the home detected, for an admin to confirm
  { to: "/parental/review", key: "nav.admin.tierReview", icon: "◎" },
  { to: "/admin/channels", key: "nav.admin.channels", icon: "▥" },
  { to: "/admin/filler", key: "nav.admin.filler", icon: "◫" },
  { to: "/admin/live-tv", key: "nav.admin.liveTv", icon: "▶" },
  { to: "/admin/live-tv/changes", key: "nav.admin.tvChanges", icon: "⇄" },
  // Epic 50 story 50.26: who may watch the home's broadcast channels
  { to: "/admin/broadcast-access", key: "nav.admin.broadcastAccess", icon: "◈" },
  { to: "/admin/analytics", key: "nav.admin.analytics", icon: "▰" },
  { to: "/admin/audit", key: "nav.admin.audit", icon: "❑" },
  { to: "/admin/health", key: "nav.admin.health", icon: "♥" },
  { to: "/admin/machines", key: "nav.admin.machines", icon: "⌘" },
  { to: "/admin/updates", key: "nav.admin.updates", icon: "⟳" },
  { to: "/admin/logs", key: "nav.admin.logs", icon: "≣" },
  { to: "/admin/errors", key: "nav.admin.errors", icon: "⚠" },
  { to: "/admin/reports", key: "nav.admin.reports", icon: "✉" },
  { to: "/admin/dashboards", key: "nav.admin.dashboards", icon: "◔" },
  { to: "/admin/devices", key: "nav.admin.devices", icon: "▤" },
  { to: "/admin/extensions", key: "nav.admin.extensions", icon: "⧉" },
] as const;

/**
 * The admin entries this home shows: Broadcast access only while the licence carries the
 * broadcast flag (broadcasting is off by default, 2026-11-24; the cloud's broadcast.enabled).
 */
export function adminNav(
  broadcast: boolean
): ReadonlyArray<{ to: string; key: string; icon: string }> {
  return broadcast ? ADMIN : ADMIN.filter((item) => item.to !== "/admin/broadcast-access");
}

/** A Manage entry: an app string key, or a plugin screen's own words (`text`). */
export interface NavItem {
  to: string;
  key: string;
  icon: string;
  text?: string;
}

// Epic 62 story 62.04: the icons a plugin screen's entry may name (README §5.1)
const SCREEN_ICONS: Record<string, string> = {
  check: "✓",
  edit: "✎",
  list: "≣",
  rule: "⚖",
  chart: "▰",
  book: "▤",
  settings: "⚙",
  run: "▶",
};

/**
 * The Manage entries with the plugin screens' (Epic 62 story 62.04): a screen at a core
 * entry's path takes its place (the core page it replaces), the others follow in their
 * order. A path with a parameter has no entry.
 */
export function withPluginScreens(
  items: ReadonlyArray<NavItem>,
  screens: readonly ScreenEntry[]
): NavItem[] {
  const plugin: NavItem[] = screens
    .filter((s) => s.nav && !s.path.includes(":"))
    .map((s) => ({
      to: s.path,
      key: s.nav!.label,
      icon: SCREEN_ICONS[s.nav!.icon ?? ""] ?? "◆",
      text: s.nav!.text || s.nav!.label,
    }));
  const byPath = new Map(plugin.map((p) => [p.to, p]));
  const taken = new Set(items.map((i) => i.to));
  return [...items.map((i) => byPath.get(i.to) ?? i), ...plugin.filter((p) => !taken.has(p.to))];
}

/** The Manage group of this account: an admin's pages, and the plugin screens of its role. */
function useManageNav(manage: boolean, broadcast: boolean): NavItem[] {
  const screens = navEntries(usePluginScreens(), "manage");
  return withPluginScreens(manage ? adminNav(broadcast) : [], screens);
}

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

// A new page opens at its top; Back / Forward (POP) leave the browser's own
// restoration alone, so returning to a long list keeps its place.
function useScrollTopOnNavigate(): void {
  const { pathname } = useLocation();
  const type = useNavigationType();
  useEffect(() => {
    if (type === "POP") return;
    window.scrollTo(0, 0);
    document.getElementById("mkt-main")?.scrollTo?.(0, 0);
  }, [pathname, type]);
}

export function AppShell() {
  useScrollTopOnNavigate();
  const { pathname } = useLocation();
  const { user, logout } = useAuth();
  const { t, n } = useI18n();
  const { focusSearchRef } = useShortcuts();
  // story 13.10: the desktop app's frame, drawn in this header (null elsewhere)
  const frame = useFrameHost();
  const toast = useToast();
  const nav = useNavigate();
  const [q, setQ] = useState("");
  const searchRef = useRef<HTMLInputElement | null>(null);
  // the badges point at server pages, which a player does not have
  const updateStatus = useUpdateStatus();
  const hasUpdate = SERVER_PAGES && updateAvailable(updateStatus);
  const badged = (to: string) => hasUpdate && BADGED.has(to);
  const manage = SERVER_PAGES && !!user?.is_admin;
  const parental = useMyParental();
  const secondary = secondaryNav(parental, manage);
  // Epic 57: how many requests wait for this person's answer (the Family entry's count)
  const familyCount = (to: string) =>
    to === FAMILY.to && parental.pendingRequests > 0 ? (
      <span
        className="mkt-nav-count"
        data-testid="family-count"
        aria-label={t("family.requests.waiting", { count: n(parental.pendingRequests) })}
      >
        {parental.pendingRequests > 99 ? `${n(99)}+` : n(parental.pendingRequests)}
      </span>
    ) : null;
  const healthDown = useSystemStatus(manage) === "down";
  const broadcastOn = useFlag("broadcast");
  const manageNav = useManageNav(manage, broadcastOn);
  // Epic 53 story 53.11: how many error groups are new (the Errors entry's count)
  const newErrors = useNewErrors(manage);
  const pins = usePins(user?.id);
  // story 51.11: a viewer has no Guide while Live TV is off; an admin keeps it
  // and the page says it is off
  const guideGate = useFeatureGate("live_tv");
  const shown = <T extends { to: string }>(item: T) => item.to !== "/guide" || guideGate !== "hide";

  useEffect(() => {
    focusSearchRef(searchRef.current);
    return () => focusSearchRef(null);
  }, [focusSearchRef]);

  useEffect(() => {
    const onUpdate = (e: Event) => {
      const reg = (e as CustomEvent<SwUpdateDetail>).detail?.registration;
      toast.show({
        id: "sw-update",
        tone: "info",
        durationMs: 0,
        message: (
          <span className="mkt-sw-update">
            <span>{t("pwa.updateAvailable")}</span>
            <button
              type="button"
              className="mkt-btn mkt-btn--ghost"
              onClick={() => {
                if (reg) applyServiceWorkerUpdate(reg);
                else window.location.reload();
              }}
            >
              {t("pwa.reload")}
            </button>
          </span>
        ),
      });
    };
    window.addEventListener("mkt:sw-update", onUpdate);
    return () => window.removeEventListener("mkt:sw-update", onUpdate);
  }, [toast, t]);

  function onSearch(e: FormEvent) {
    e.preventDefault();
    const term = q.trim();
    nav(term ? `/search?q=${encodeURIComponent(term)}` : "/search");
  }

  return (
    <div className="mkt-shell">
      <a href="#mkt-main" className="mkt-skip-link">
        {t("nav.skipToContent")}
      </a>
      <header
        className={frame ? "mkt-shell__header mkt-shell__header--frame" : "mkt-shell__header"}
        role="banner"
        // story 13.10: in the desktop app the header is the window's title bar. Only the bar
        // itself and the name drag the window ("" is Tauri's "this element only"): a popover
        // in the header (the bell's, the menu) never does.
        data-tauri-drag-region={frame ? "" : undefined}
      >
        {frame && <FrameStart />}
        <div className="mkt-shell__brand" data-tauri-drag-region={frame ? "" : undefined}>
          {t("app.title")}
        </div>
        <form className="mkt-shell__search" role="search" onSubmit={onSearch}>
          <input
            ref={searchRef}
            type="search"
            value={q}
            onChange={(e) => setQ(e.target.value)}
            placeholder={t("search.placeholder")}
            aria-label={t("nav.search")}
          />
        </form>
        <div className="mkt-shell__actions">
          {user && (
            <QuietBoundary>
              <NotificationsBell />
            </QuietBoundary>
          )}
          {user && <BigScreenButton />}
          <ThemeToggle />
          <LangToggle />
          {user && (
            // the name opens the account; signing out is its own, labelled button (the
            // name alone used to sign out at a click)
            <NavLink to="/account" className="mkt-btn mkt-btn--ghost" title={t("nav.account")}>
              {user.username}
            </NavLink>
          )}
          {user && (
            <button
              type="button"
              className="mkt-btn mkt-btn--ghost"
              onClick={async () => {
                try {
                  await logout();
                } catch {
                  // refused: this machine cannot reach its home (lib/auth)
                  toast.show({ id: "sign-out", tone: "warn", message: t("homeOffline.signOut") });
                  return;
                }
                nav("/login", { replace: true });
              }}
            >
              {t("nav.signOut")}
            </button>
          )}
        </div>
        {frame && <WindowControls />}
      </header>
      <div className="mkt-shell__body">
        <nav className="mkt-shell__nav" aria-label={t("nav.primary")}>
          {NAV.filter(shown).map((item) => (
            <NavLink
              key={item.to}
              to={item.to}
              end={item.to === "/"}
              className="mkt-nav-link"
              title={t(item.key)}
              aria-label={t(item.key)}
              aria-describedby={badged(item.to) ? UPDATE_DESC : undefined}
            >
              <span className="mkt-nav-link__icon" aria-hidden="true">
                {item.icon}
                {badged(item.to) && <UpdateDot />}
              </span>
              <span className="mkt-nav-link__label">{t(item.key)}</span>
            </NavLink>
          ))}
          {pins && pins.length > 0 && (
            <>
              <span className="mkt-nav-group" id="mkt-nav-pinned">
                {t("nav.pinned")}
              </span>
              <ul className="mkt-nav-pinned" aria-labelledby="mkt-nav-pinned">
                {pins.map((p) => (
                  <li key={p.id}>
                    <NavLink
                      to={`/library/${encodeURIComponent(p.id)}`}
                      className="mkt-nav-link mkt-nav-link--pinned"
                      title={p.name}
                    >
                      <span className="mkt-nav-link__icon" aria-hidden="true">
                        ▪
                      </span>
                      <bdi className="mkt-nav-link__label">{p.name}</bdi>
                    </NavLink>
                  </li>
                ))}
              </ul>
            </>
          )}
          {secondary.map((item) => (
            <NavLink
              key={item.to}
              to={item.to}
              className="mkt-nav-link"
              title={t(item.key)}
              aria-label={t(item.key)}
            >
              <span className="mkt-nav-link__icon" aria-hidden="true">
                {item.icon}
              </span>
              <span className="mkt-nav-link__label">{t(item.key)}</span>
              {familyCount(item.to)}
            </NavLink>
          ))}
          {manageNav.length > 0 && (
            <>
              <span className="mkt-nav-group" aria-hidden="true">
                {t("nav.admin")}
              </span>
              {manageNav.map((item) => (
                <NavLink
                  key={item.to}
                  to={item.to}
                  end={
                    item.to === LIVE_TV_PATH ||
                    // the library dashboard has its own entry, so Processing is not lit there too
                    (item.to === "/queue" && pathname.startsWith("/queue/libraries"))
                  }
                  className="mkt-nav-link"
                  title={item.text ?? t(item.key)}
                  aria-label={item.text ?? t(item.key)}
                  aria-describedby={
                    badged(item.to)
                      ? UPDATE_DESC
                      : healthDown && item.to === HEALTH_PATH
                        ? HEALTH_DESC
                        : undefined
                  }
                >
                  <span className="mkt-nav-link__icon" aria-hidden="true">
                    {item.icon}
                    {badged(item.to) && <UpdateDot />}
                    {healthDown && item.to === HEALTH_PATH && <HealthDot />}
                  </span>
                  <span className="mkt-nav-link__label">{item.text ?? t(item.key)}</span>
                  {familyCount(item.to)}
                  {item.to === ERRORS_PATH && newErrors > 0 && (
                    <span
                      className="mkt-nav-count"
                      data-testid="errors-count"
                      aria-label={t("nav.admin.errorsNew", { count: newErrors })}
                    >
                      {newErrors > 99 ? "99+" : newErrors}
                    </span>
                  )}
                </NavLink>
              ))}
            </>
          )}
        </nav>
        <main className="mkt-shell__main" role="main" id="mkt-main" tabIndex={-1}>
          {/* the mobile app's own update (story 28.5): nothing outside the Capacitor app */}
          <UpdateBanner />
          {/* the Mac server app: what macOS still keeps from the server */}
          <MacPermissionsReminder />
          {/* story 16.5: the opt-in question, and the collection once opted in */}
          <TelemetryPrompt />
          {/* this device has no network: say so (pages that failed retry once it is back) */}
          <OfflineBanner />
          {/* story 53.14: crash reports to the home, asked once */}
          <CrashReportsQuestion />
          <RouteErrorBoundary resetKey={pathname}>
            {/* the server pages load on first visit (serverRoutes.tsx) */}
            <Suspense fallback={null}>
              <Outlet />
            </Suspense>
          </RouteErrorBoundary>
        </main>
      </div>
      {hasUpdate && (
        <span id={UPDATE_DESC} hidden>
          {t("update.badge")}
        </span>
      )}
      {healthDown && (
        <span id={HEALTH_DESC} hidden>
          {t("health.navDown")}
        </span>
      )}
      <nav className="mkt-shell__tabbar" aria-label={t("nav.primary")}>
        {TABS.filter(shown).map((item) => (
          <NavLink
            key={item.to}
            to={item.to}
            end={item.to === "/"}
            className="mkt-tab"
            aria-describedby={
              badged(item.to)
                ? UPDATE_DESC
                : healthDown && item.to === "/more"
                  ? HEALTH_DESC
                  : undefined
            }
          >
            <span className="mkt-tab__icon" aria-hidden="true">
              {item.icon}
              {badged(item.to) && <UpdateDot />}
              {healthDown && item.to === "/more" && !badged(item.to) && <HealthDot />}
            </span>
            <span className="mkt-tab__label">{t(item.key)}</span>
          </NavLink>
        ))}
      </nav>
    </div>
  );
}

// The phone's way to everything the tab bar has no room for: Settings, the
// account pages, the admin pages (admins only) and signing out. On a wide
// screen the sidebar already lists them.
export function MoreMenu() {
  const { user, logout } = useAuth();
  const { t, n } = useI18n();
  const nav = useNavigate();
  const [signOutRefused, setSignOutRefused] = useState(false);
  const updateStatus = useUpdateStatus();
  const hasUpdate = SERVER_PAGES && updateAvailable(updateStatus);
  const manage = SERVER_PAGES && !!user?.is_admin;
  const parental = useMyParental();
  const secondary = secondaryNav(parental, manage);
  const healthDown = useSystemStatus(manage) === "down";
  const broadcastOn = useFlag("broadcast");
  const manageNav = useManageNav(manage, broadcastOn);
  const groups: Array<{
    title?: string;
    items: ReadonlyArray<NavItem>;
  }> = [{ items: [SERIES, PLAYLISTS, ...secondary] }];
  if (manageNav.length > 0) groups.push({ title: t("nav.admin"), items: manageNav });
  return (
    <section className="mkt-page mkt-more">
      {/* the menu lists Help itself, so no "?" beside the title */}
      <h1>{t("nav.more")}</h1>
      {hasUpdate && (
        <span id="mkt-more-update-badge" hidden>
          {t("update.badge")}
        </span>
      )}
      {healthDown && (
        <span id="mkt-more-health-badge" hidden>
          {t("health.navDown")}
        </span>
      )}
      {groups.map((g, i) => (
        <div key={i} className="mkt-more__group">
          {g.title && <h2>{g.title}</h2>}
          <ul className="mkt-more__list">
            {g.items.map((item) => (
              <li key={item.to}>
                <NavLink
                  to={item.to}
                  className="mkt-more__link"
                  aria-describedby={
                    hasUpdate && item.to === "/settings"
                      ? "mkt-more-update-badge"
                      : healthDown && item.to === HEALTH_PATH
                        ? "mkt-more-health-badge"
                        : undefined
                  }
                >
                  <span className="mkt-nav-link__icon" aria-hidden="true">
                    {item.icon}
                    {hasUpdate && item.to === "/settings" && <UpdateDot />}
                    {healthDown && item.to === HEALTH_PATH && <HealthDot />}
                  </span>
                  {item.text ?? t(item.key)}
                  {item.to === FAMILY.to && parental.pendingRequests > 0 && (
                    <span
                      className="mkt-nav-count"
                      aria-label={t("family.requests.waiting", {
                        count: n(parental.pendingRequests),
                      })}
                    >
                      {parental.pendingRequests > 99 ? `${n(99)}+` : n(parental.pendingRequests)}
                    </span>
                  )}
                </NavLink>
              </li>
            ))}
          </ul>
        </div>
      ))}
      <button
        type="button"
        className="mkt-btn mkt-btn--ghost mkt-more__signout"
        onClick={async () => {
          try {
            await logout();
          } catch {
            // refused: this machine cannot reach its home (lib/auth)
            setSignOutRefused(true);
            return;
          }
          nav("/login", { replace: true });
        }}
      >
        {t("nav.signOut")}
      </button>
      {signOutRefused && (
        <p className="mkt-alert" role="alert">
          {t("homeOffline.signOut")}
        </p>
      )}
    </section>
  );
}
