// The plugin screens this person may open (Epic 62 story 62.04, README §5.5): read once per
// sign-in, language and rights from GET /api/plugin-screens while the home says
// `plugin_screens: "on"`, shared by the navigation and the routes. Read again when a plugin
// changes (story 11.15): after a call of this app that switches, installs or removes one, and
// when the home's capabilities have a new ETag, which every such change gives them. A home
// without the route (404) has none; a failed read keeps the last answer.
import { useEffect, useSyncExternalStore } from "react";
import { matchPath } from "react-router-dom";
import { ApiError } from "../../lib/api";
import { useAuth } from "../../lib/auth";
import { useCapabilities } from "../../lib/capabilities";
import { SERVER_PAGES } from "../../lib/edition";
import { useI18n } from "../../lib/i18n";
import { onPluginsChanged } from "../../lib/pluginsChanged";
import { screensApi } from "./api";
import type { ScreenEntry } from "./types";

export interface ScreensState {
  /** what the answer is for: user, language, rights */
  key: string;
  /** null until the home has answered for `key` */
  entries: ScreenEntry[] | null;
}

let state: ScreensState = { key: "", entries: null };
let pending: string | null = null;
/** the newest read; an older one's answer is dropped */
let read = 0;
/** what the last read was for, and the capabilities' ETag then */
let asked: { key: string; lang: string; etag: string | null } | null = null;
const listeners = new Set<() => void>();

function set(next: ScreensState) {
  state = next;
  listeners.forEach((l) => l());
}

function subscribe(l: () => void) {
  listeners.add(l);
  return () => listeners.delete(l);
}

/** Reads the list for `key`: once, and again for a new `etag` of the capabilities. */
export function loadScreens(key: string, lang: string, etag: string | null = null): void {
  const have = state.key === key || pending === key;
  if (have && asked?.key === key && asked.etag === etag) return;
  fetchScreens(key, lang, etag);
}

function fetchScreens(key: string, lang: string, etag: string | null) {
  asked = { key, lang, etag };
  pending = key;
  const mine = ++read;
  void screensApi
    .list(lang)
    .then(
      (entries) => entries,
      (e: unknown) => (e instanceof ApiError && e.status === 404 ? [] : null)
    )
    .then((entries) => {
      if (mine !== read) return;
      pending = null;
      // a failed read keeps what was there for this key
      if (entries === null) {
        if (state.key !== key) set({ key, entries: [] });
        return;
      }
      set({ key, entries });
    });
}

// this app switched, installed or removed a plugin: the list it has is old
onPluginsChanged(() => {
  if (asked) fetchScreens(asked.key, asked.lang, asked.etag);
});

/** Forgets the list (tests; a sign-out). */
export function resetScreens(): void {
  read++;
  asked = null;
  pending = null;
  set({ key: "", entries: null });
}

/**
 * The screens this person may open: [] where there are none (a player edition, signed out,
 * a home without plugin screens), null while the first answer is awaited.
 */
export function usePluginScreens(): ScreenEntry[] | null {
  const { user } = useAuth();
  const caps = useCapabilities();
  const { locale } = useI18n();
  const on = SERVER_PAGES && !!user && caps.screens;
  const key = on
    ? `${user!.id}\n${locale}\n${user!.is_admin}\n${(user!.rights ?? []).join(",")}`
    : "";
  useEffect(() => {
    if (on) loadScreens(key, locale, caps.etag);
  }, [on, key, locale, caps.etag]);
  const snap = useSyncExternalStore(subscribe, () => state);
  if (!SERVER_PAGES || !user) return [];
  // capabilities not answered yet: wait; answered without screens: none
  if (!caps.screens) return caps.answered ? [] : null;
  return snap.key === key ? snap.entries : null;
}

/** The screen at a path pattern (`/review/studio/:videoId`), for the web, or null. */
export function screenForPattern(
  entries: readonly ScreenEntry[] | null,
  pattern: string
): ScreenEntry | null {
  return entries?.find((s) => s.path === pattern && s.apps.includes("web")) ?? null;
}

/** The screen whose path matches a location, with its parameters, or null. */
export function screenAt(
  entries: readonly ScreenEntry[] | null,
  pathname: string
): { entry: ScreenEntry; params: Record<string, string | undefined> } | null {
  for (const entry of entries ?? []) {
    if (!entry.apps.includes("web")) continue;
    const m = matchPath({ path: entry.path, end: true }, pathname);
    if (m) return { entry, params: m.params };
  }
  return null;
}

/** A screen's path with parameters filled from `params` (a missing one ends the path). */
export function pathOf(entry: ScreenEntry, params: Readonly<Record<string, unknown>>): string {
  const out: string[] = [];
  for (const part of entry.path.split("/").slice(1)) {
    if (part.startsWith(":")) {
      const v = params[part.slice(1)];
      if (typeof v !== "string" || v === "") break;
      out.push(encodeURIComponent(v));
    } else out.push(part);
  }
  return "/" + out.join("/");
}

/**
 * A screen's path with a query of the values that are not its path parameters (the next
 * screen's filters, story 62.09): text and numbers only, empty ones left out.
 */
export function withQuery(
  entry: ScreenEntry,
  path: string,
  query: Readonly<Record<string, unknown>>
): string {
  const named = new Set(
    entry.path
      .split("/")
      .filter((p) => p.startsWith(":"))
      .map((p) => p.slice(1))
  );
  const q = new URLSearchParams();
  for (const [k, v] of Object.entries(query)) {
    if (named.has(k)) continue;
    if (typeof v === "string" && v !== "") q.set(k, v);
    else if (typeof v === "number" && Number.isFinite(v)) q.set(k, String(v));
  }
  const s = q.toString();
  return s ? `${path}?${s}` : path;
}

/** The navigation entries of a section, in their order. */
export function navEntries(
  entries: readonly ScreenEntry[] | null,
  section: "manage" | "settings"
): ScreenEntry[] {
  return (entries ?? [])
    .filter((s) => s.nav?.section === section && s.apps.includes("web") && s.state === "on")
    .sort((a, b) => (a.nav!.order ?? 0) - (b.nav!.order ?? 0) || a.path.localeCompare(b.path));
}
