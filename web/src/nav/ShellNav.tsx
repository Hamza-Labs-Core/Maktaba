// What the navigation shows this person now (Epic 11 story 11.15): their entries, the area
// they are in, and the counts and dots. Computed once, here, for the shell's parts and the
// pages that list the navigation (More, Overview): one read of each badge, one answer.
import {
  createContext,
  useContext,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
  type ReactNode,
} from "react";
import { useLocation, useNavigationType } from "react-router-dom";
import { navEntries, usePluginScreens } from "../components/PluginScreen/screens";
import { useOptionalAuth } from "../lib/auth";
import { useFeatureGate } from "../lib/capabilities";
import { SERVER_PAGES } from "../lib/edition";
import { useFlag } from "../lib/flags";
import { useI18n } from "../lib/i18n";
import { useNewErrors } from "../lib/newErrors";
import { useMyParental } from "../lib/parental";
import { useSystemStatus } from "../lib/systemStatus";
import { updateAvailable, useUpdateStatus } from "../lib/updates";
import {
  ERRORS_PATH,
  FAMILY_PATH,
  HEALTH_PATH,
  MANAGE_PATH,
  SETTINGS_PATH,
  UPDATES_PATH,
  areaOf,
  currentEntry,
  manageGroups,
  type AreaId,
  type NavEntry,
  type NavGroup,
  type Who,
} from "./entries";
import { readVisit, rememberVisit } from "./memory";

export type Dot = "update" | "health";

export interface ShellNav {
  who: Who;
  groups: NavGroup[];
  /** the person has at least one Manage page */
  hasManage: boolean;
  area: AreaId;
  /** where the switch to an area goes */
  areaLink: (area: AreaId) => string;
  /** the Manage entry of the page on screen, and its group */
  current: { entry: NavEntry; group: NavGroup } | null;
  /** how many things wait on an entry's page */
  count: (to: string) => number;
  dot: (to: string) => Dot | null;
  hasUpdate: boolean;
  healthDown: boolean;
}

const Ctx = createContext<ShellNav | null>(null);

export function useShellNav(): ShellNav {
  const ctx = useContext(Ctx);
  if (!ctx) throw new Error("useShellNav must be used inside <ShellNavProvider>");
  return ctx;
}

export function ShellNavProvider({ children }: { children: ReactNode }) {
  const user = useOptionalAuth()?.user ?? null;
  const { pathname, search } = useLocation();
  // the server's pages and badges are an admin's, in the editions that have them (42.5)
  const manage = SERVER_PAGES && !!user?.is_admin;
  const updates = useUpdateStatus();
  const hasUpdate = SERVER_PAGES && updateAvailable(updates);
  const healthDown = useSystemStatus(manage) === "down";
  const newErrors = useNewErrors(manage);
  const parental = useMyParental();
  const broadcast = useFlag("broadcast");
  // story 51.11: a viewer has no Guide while Live TV is off; an admin keeps it and the page
  // says it is off
  const guide = useFeatureGate("live_tv") !== "hide";
  const screens = usePluginScreens();
  const restricted = parental.restricted;
  const guardian = parental.children.length > 0;
  const pending = parental.pendingRequests;

  const who = useMemo<Who>(
    () => ({ manage, restricted, guardian, broadcast, guide }),
    [manage, restricted, guardian, broadcast, guide]
  );
  const groups = useMemo(() => manageGroups(who, navEntries(screens, "manage")), [who, screens]);
  const entries = useMemo(() => groups.flatMap((g) => g.items), [groups]);
  const hasManage = entries.length > 0;

  const uid = user?.id ?? "";
  const here = areaOf(pathname, entries);
  const area: AreaId = hasManage ? (here ?? readVisit(uid)?.area ?? "watch") : "watch";
  // A page that another one replaced was a redirect (/settings/appearance opens the account's
  // Preferences): it is taken back, so the switch never leads to it.
  const replaced = useNavigationType() === "REPLACE";
  const page = useRef<{ path: string; undo: (() => void) | null }>({ path: "", undo: null });
  const [takenBack, setTakenBack] = useState(0);
  useLayoutEffect(() => {
    let undo = page.current.undo;
    if (page.current.path !== pathname) {
      if (replaced && undo) {
        undo();
        setTakenBack((n) => n + 1); // the area this render showed may be the redirect's
      }
      undo = null;
    }
    if (uid && here) {
      const back = rememberVisit(uid, here, pathname + search);
      undo ??= back;
    }
    page.current = { path: pathname, undo };
  }, [uid, here, pathname, search, replaced]);

  const value = useMemo<ShellNav>(() => {
    const entry = currentEntry(entries, pathname);
    const group = entry && groups.find((g) => g.items.includes(entry));
    const counts: Record<string, number> = { [FAMILY_PATH]: pending, [ERRORS_PATH]: newErrors };
    return {
      who,
      groups,
      hasManage,
      area,
      areaLink: (to) => {
        const home = to === "manage" ? MANAGE_PATH : "/";
        // the area on screen: its first page. The other one, or this one seen from a page
        // of neither (Account): where the person left it, while it is still theirs.
        if (here === to) return home;
        const last = readVisit(uid)?.last[to];
        const path = last?.split("?")[0];
        return last && path && areaOf(path, entries) === to ? last : home;
      },
      current: entry && group ? { entry, group } : null,
      count: (to) => counts[to] ?? 0,
      dot: (to) => {
        // About, under Settings, says which release (story 28.6); Updates installs it
        if (hasUpdate && (to === UPDATES_PATH || to === SETTINGS_PATH)) return "update";
        return healthDown && to === HEALTH_PATH ? "health" : null;
      },
      hasUpdate,
      healthDown,
    };
  }, [
    who,
    groups,
    entries,
    hasManage,
    area,
    here,
    uid,
    pathname,
    pending,
    newErrors,
    hasUpdate,
    healthDown,
    takenBack,
  ]);
  return <Ctx.Provider value={value}>{children}</Ctx.Provider>;
}

/** An entry's or a group's words: a plugin's own, or the app's in the current language. */
export function useNavLabel() {
  const { t } = useI18n();
  return (e: { key: string; text?: string }) => e.text ?? t(e.key);
}

/** What waits behind several entries: their counts added up, and the worse of their dots. */
export function sumOf(nav: Pick<ShellNav, "count" | "dot">, items: readonly NavEntry[]) {
  const dots = items.map((i) => nav.dot(i.to));
  return {
    count: items.reduce((sum, i) => sum + nav.count(i.to), 0),
    dot: dots.includes("health") ? "health" : dots.includes("update") ? "update" : null,
  } as { count: number; dot: Dot | null };
}
