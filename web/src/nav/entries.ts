// The app's navigation, once (Epic 11 story 11.15): every entry's path, label, icon, group
// and who sees it. The sidebar, the account menu, the phone's tab bar and More page, the
// Overview page (/manage) and the breadcrumb all read this module; none keeps its own list.
//
// Showing or hiding an entry spares people a dead link. The API decides who may do what.
import { IS_REMOTE, SERVER_PAGES } from "../lib/edition";
import type { ScreenEntry } from "../components/PluginScreen/types";
import type { IconName } from "./icons";

/** Who is looking, as far as the navigation cares. */
export interface Who {
  /** an admin, in an edition with the server pages */
  manage: boolean;
  /** a restricted account (Epic 57) */
  restricted: boolean;
  /** looks after a restricted account */
  guardian: boolean;
  /** the licence carries the broadcast flag */
  broadcast: boolean;
  /** Live TV is on, or this person is told why it is off (story 51.11) */
  guide: boolean;
}

export interface NavEntry {
  to: string;
  /** the label: a key of the app's strings */
  key: string;
  icon: IconName;
  /** a plugin screen's own words, in place of the key */
  text?: string;
  /** other paths this entry stands for (pages under it that are not under its path) */
  also?: readonly string[];
  when?: (w: Who) => boolean;
}

export type GroupId =
  "library" | "processing" | "liveTv" | "people" | "plugins" | "system" | "logs";

export interface NavGroup {
  id: GroupId;
  key: string;
  icon: IconName;
  items: NavEntry[];
}

export const MANAGE_PATH = "/manage";
export const HEALTH_PATH = "/admin/health";
export const ERRORS_PATH = "/admin/errors";
export const UPDATES_PATH = "/admin/updates";
export const SETTINGS_PATH = "/settings";
export const FAMILY_PATH = "/family";
export const MORE_PATH = "/more";

// Where "/" opens (Epic 42.5): the remote edition opens on the home's status
// (pages/RemoteHome), every other edition on Home.
const HOME: NavEntry = IS_REMOTE
  ? { to: "/", key: "nav.status", icon: "heart" }
  : { to: "/", key: "nav.home", icon: "home" };
const LIBRARIES: NavEntry = {
  to: "/library",
  key: "nav.libraries",
  icon: "folder",
  // a video's page and a collection's: both are a library's
  also: ["/videos", "/collections"],
};
const SERIES: NavEntry = { to: "/series", key: "nav.series", icon: "series" };
const PLAYLISTS: NavEntry = { to: "/playlists", key: "nav.playlists", icon: "playlist" };
const GUIDE: NavEntry = {
  to: "/guide",
  key: "nav.guide",
  icon: "tv",
  also: ["/live"], // a channel, playing
  when: (w) => w.guide,
};
const SEARCH: NavEntry = { to: "/search", key: "nav.search", icon: "search" };

const WATCH: readonly NavEntry[] = [HOME, LIBRARIES, SERIES, PLAYLISTS, GUIDE, SEARCH];

// The phone's tab bar; Series, Playlists, the account pages and Manage are behind More.
const TABS: readonly NavEntry[] = [
  HOME,
  LIBRARIES,
  GUIDE,
  SEARCH,
  { to: MORE_PATH, key: "nav.more", icon: "more" },
];

// The account's own pages. A restricted account gets no link to what the home refuses it
// (403 `restricted`: it mints no personal access token). Family is here for a guardian who
// is not an admin; Subscription and Cloud status for anyone without the Manage pages, which
// have them under System.
const ACCOUNT: readonly NavEntry[] = [
  { to: "/account", key: "nav.account", icon: "user" },
  { to: "/account/devices", key: "nav.devices", icon: "monitor" },
  { to: "/account/connect", key: "nav.connectApp", icon: "link" },
  { to: "/account/sessions", key: "nav.sessions", icon: "sessions" },
  { to: "/account/tokens", key: "nav.tokens", icon: "key", when: (w) => !w.restricted },
  { to: "/account/history", key: "nav.history", icon: "clock" },
  { to: "/account/preferences", key: "nav.preferences", icon: "sliders" },
  {
    to: FAMILY_PATH,
    key: "nav.family",
    icon: "family",
    when: (w) => w.guardian && !w.manage && !w.restricted,
  },
  {
    to: "/settings/subscription",
    key: "nav.billing",
    icon: "card",
    when: (w) => SERVER_PAGES && !w.manage,
  },
  {
    to: "/cloud/status",
    key: "nav.cloudStatus",
    icon: "cloud",
    when: (w) => SERVER_PAGES && !w.manage,
  },
  { to: "/help", key: "nav.help", icon: "help" },
];

/** The top of the Manage menu: every Manage page on one page. */
export const OVERVIEW: NavEntry = { to: MANAGE_PATH, key: "nav.overview", icon: "grid" };

interface GroupDef extends Omit<NavGroup, "items"> {
  items: readonly NavEntry[];
  /** plugin screens under these paths belong here (the others: Plugins) */
  screens?: readonly string[];
  /** the entry the plugin screens follow (default: the last) */
  screensAfter?: string;
}

const MANAGE: readonly GroupDef[] = [
  {
    id: "library",
    key: "nav.group.library",
    icon: "folder",
    items: [
      {
        to: "/admin/libraries",
        key: "nav.admin.libraries",
        icon: "folderCog",
        // the metadata to confirm: reached from a link, with no entry of its own
        also: ["/admin/enrichment"],
      },
      { to: "/admin/library-acl", key: "nav.admin.libraryAcl", icon: "lock" },
      { to: "/queue/libraries", key: "nav.libraryDashboard", icon: "gauge" },
      // Epic 57 story 57.17: the age ratings the home detected, for an admin to confirm
      { to: "/parental/review", key: "nav.admin.tierReview", icon: "star" },
    ],
  },
  {
    id: "processing",
    key: "nav.group.processing",
    icon: "cpu",
    screens: ["/review"],
    screensAfter: "/transcription",
    items: [
      { to: "/queue", key: "nav.queue", icon: "cpu" },
      { to: "/transcription", key: "nav.transcription", icon: "captions" },
      { to: "/settings/models", key: "settings.section.models", icon: "box" },
      { to: "/settings/rules", key: "settings.section.rules", icon: "scale" },
    ],
  },
  {
    id: "liveTv",
    key: "nav.group.liveTv",
    icon: "tv",
    items: [
      { to: "/admin/channels", key: "nav.admin.channels", icon: "tv" },
      { to: "/admin/filler", key: "nav.admin.filler", icon: "film" },
      { to: "/admin/live-tv", key: "nav.admin.liveTv", icon: "lock" },
      { to: "/admin/live-tv/changes", key: "nav.admin.tvChanges", icon: "swap" },
      // Epic 50 story 50.26: who may watch the home's broadcast channels. Broadcasting is off
      // by default (the licence's broadcast flag, the cloud's broadcast.enabled).
      {
        to: "/admin/broadcast-access",
        key: "nav.admin.broadcastAccess",
        icon: "antenna",
        when: (w) => w.broadcast,
      },
    ],
  },
  {
    id: "people",
    key: "nav.group.people",
    icon: "people",
    items: [
      { to: "/admin/users", key: "nav.admin.users", icon: "user" },
      // Epic 57: family settings (restricted accounts, their rules, requests and time)
      { to: FAMILY_PATH, key: "nav.family", icon: "family" },
      { to: "/admin/devices", key: "nav.admin.devices", icon: "monitor" },
    ],
  },
  {
    id: "plugins",
    key: "nav.group.plugins",
    icon: "plug",
    items: [
      { to: "/settings/plugins", key: "nav.installedPlugins", icon: "plug" },
      { to: "/admin/extensions", key: "nav.admin.extensions", icon: "puzzle" },
      { to: "/settings/components", key: "settings.section.components", icon: "blocks" },
    ],
  },
  {
    id: "system",
    key: "nav.group.system",
    icon: "server",
    items: [
      { to: HEALTH_PATH, key: "nav.admin.health", icon: "heart" },
      { to: "/admin/machines", key: "nav.admin.machines", icon: "server" },
      { to: "/settings/machine", key: "settings.section.machine", icon: "monitor" },
      { to: "/settings/storage", key: "nav.storage", icon: "database" },
      { to: UPDATES_PATH, key: "nav.admin.updates", icon: "refresh" },
      { to: "/settings/subscription", key: "nav.billing", icon: "card" },
      { to: "/cloud/status", key: "nav.cloudStatus", icon: "cloud" },
      { to: SETTINGS_PATH, key: "nav.settings", icon: "sliders" },
    ],
  },
  {
    id: "logs",
    key: "nav.group.logs",
    icon: "file",
    items: [
      { to: ERRORS_PATH, key: "nav.admin.errors", icon: "alert" },
      { to: "/admin/logs", key: "nav.admin.logs", icon: "file" },
      { to: "/admin/audit", key: "nav.admin.audit", icon: "clipboard" },
      { to: "/admin/reports", key: "nav.admin.reports", icon: "mail" },
      { to: "/admin/analytics", key: "nav.admin.analytics", icon: "bars" },
      { to: "/admin/dashboards", key: "nav.admin.dashboards", icon: "gauge" },
    ],
  },
];

const shown = (items: readonly NavEntry[], w: Who) => items.filter((i) => !i.when || i.when(w));

export const watchEntries = (w: Who): NavEntry[] => shown(WATCH, w);
export const tabEntries = (w: Who): NavEntry[] => shown(TABS, w);
export const accountEntries = (w: Who): NavEntry[] => shown(ACCOUNT, w);
/** The phone's More page: what the tab bar has no room for. */
export const moreEntries = (w: Who): NavEntry[] => [SERIES, PLAYLISTS, ...accountEntries(w)];

// Epic 62 story 62.04: the icons a plugin screen's entry may name (README §5.1)
const SCREEN_ICONS: Record<string, IconName> = {
  check: "check",
  edit: "edit",
  list: "list",
  rule: "scale",
  chart: "bars",
  book: "book",
  settings: "sliders",
  run: "play",
};

/** A page's path without the slash the router also takes at its end. */
export const samePath = (pathname: string) => pathname.replace(/(.)\/+$/, "$1");

const under = (path: string, base: string) =>
  path === base || (base !== "/" && path.startsWith(`${base}/`));

/**
 * The Manage groups of this person: an admin's pages, and the plugin screens of their role
 * (`screens`: navEntries(…, "manage")). A screen at a core entry's path takes its place (the
 * core page it replaces); the others join the group their path belongs to, else Plugins, in
 * their own order. A path with a parameter has no entry. A group with nothing in it is not
 * there, so a reviewer who is no admin sees only the group of their screens.
 */
export function manageGroups(w: Who, screens: readonly ScreenEntry[]): NavGroup[] {
  const plugin: NavEntry[] = screens
    .filter((s) => s.nav && !s.path.includes(":"))
    .map((s) => ({
      to: s.path,
      key: s.nav!.label,
      icon: SCREEN_ICONS[s.nav!.icon ?? ""] ?? "plug",
      text: s.nav!.text || s.nav!.label,
    }));
  const byPath = new Map(plugin.map((p) => [p.to, p]));
  const core = new Set(MANAGE.flatMap((g) => g.items.map((i) => i.to)));
  const homeOf = (path: string): GroupId =>
    MANAGE.find((g) => g.screens?.some((base) => under(path, base)))?.id ?? "plugins";
  return MANAGE.map((g) => {
    const items = (w.manage ? shown(g.items, w) : g.items.filter((i) => byPath.has(i.to))).map(
      (i) => byPath.get(i.to) ?? i
    );
    const extra = plugin.filter((p) => !core.has(p.to) && homeOf(p.to) === g.id);
    const after = g.screensAfter ? items.findIndex((i) => i.to === g.screensAfter) : -1;
    items.splice(after < 0 ? items.length : after + 1, 0, ...extra);
    return { id: g.id, key: g.key, icon: g.icon, items };
  }).filter((g) => g.items.length > 0);
}

/**
 * The entry a page belongs to: the one with the longest path that holds it, so exactly one
 * is current (/admin/live-tv/changes is TV changes, not Live TV access; /queue/failures is
 * Processing and /queue/libraries is the Library dashboard). Null for a page with no entry.
 */
export function currentEntry<T extends Pick<NavEntry, "to" | "also">>(
  entries: readonly T[],
  pathname: string
): T | null {
  const path = samePath(pathname);
  let best: T | null = null;
  let length = 0;
  for (const e of entries) {
    for (const base of [e.to, ...(e.also ?? [])]) {
      if (under(path, base) && base.length > length) {
        best = e;
        length = base.length;
      }
    }
  }
  return best;
}

export type AreaId = "watch" | "manage";

const WATCH_PATHS = [
  "/library",
  "/collections",
  "/videos",
  "/series",
  "/playlists",
  "/search",
  "/guide",
  "/live",
];

/**
 * The area a page belongs to, or null for one that belongs to neither (the account's pages,
 * help, More, a page that is not there): the person stays in the area they were in.
 */
export function areaOf(pathname: string, manage: readonly NavEntry[]): AreaId | null {
  const path = samePath(pathname);
  if (manage.length > 0 && (under(path, MANAGE_PATH) || currentEntry(manage, path)))
    return "manage";
  if (path === "/" || WATCH_PATHS.some((base) => under(path, base))) return "watch";
  return null;
}

/**
 * A label or a search as the menu's filter compares them: no case, no accents or Arabic
 * vowel marks, and one form for the letters people type either way (أ إ آ ا, ة ه, ى ي).
 */
export function fold(s: string): string {
  return s
    .normalize("NFKD")
    .replace(/[\u0300-\u036f\u0640\u064b-\u065f\u0670]/g, "")
    .replace(/[\u0622\u0623\u0625\u0671]/g, "\u0627")
    .replace(/\u0629/g, "\u0647")
    .replace(/\u0649/g, "\u064a")
    .toLowerCase()
    .replace(/\s+/g, " ")
    .trim();
}

/** The groups and entries whose label, or whose group's label, holds `query`. */
export function filterGroups(
  groups: readonly NavGroup[],
  query: string,
  label: (e: { key: string; text?: string }) => string
): NavGroup[] {
  const q = fold(query);
  if (!q) return [...groups];
  return groups
    .map((g) =>
      fold(label(g)).includes(q)
        ? g
        : { ...g, items: g.items.filter((i) => fold(label(i)).includes(q)) }
    )
    .filter((g) => g.items.length > 0);
}
