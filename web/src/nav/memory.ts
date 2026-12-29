// What the navigation remembers (Epic 11 story 11.15): the area a person is in and its last
// page (this tab's session), and the Manage groups they opened or closed (this browser).
// Storage may be blocked or hold anything: the menu then works without it.
import type { AreaId, GroupId } from "./entries";

export interface Visit {
  /** whose: another account signing in here starts afresh */
  user: string;
  area: AreaId;
  last: Partial<Record<AreaId, string>>;
}

const VISIT_KEY = "mkt:nav:area";
const GROUPS_KEY = "mkt:nav:groups";

let visit: Visit | null = null;

function read(store: () => Storage, key: string): unknown {
  try {
    return JSON.parse(store().getItem(key) ?? "null") as unknown;
  } catch {
    return null;
  }
}

function write(store: () => Storage, key: string, value: unknown) {
  try {
    store().setItem(key, JSON.stringify(value));
  } catch {
    // blocked or full: kept in memory only
  }
}

const page = (v: unknown) =>
  typeof v === "string" && v.startsWith("/") && !v.startsWith("//") ? v : undefined;

/** Where `user` was, or null when they have been nowhere yet in this session. */
export function readVisit(user: string): Visit | null {
  if (!visit) {
    const raw = read(() => sessionStorage, VISIT_KEY) as Partial<Visit> | null;
    if (raw && typeof raw === "object" && typeof raw.user === "string") {
      visit = {
        user: raw.user,
        area: raw.area === "manage" ? "manage" : "watch",
        last: { watch: page(raw.last?.watch), manage: page(raw.last?.manage) },
      };
    }
  }
  return visit?.user === user ? visit : null;
}

/** `user` opened `path`, a page of `area`. Returns what takes that back. */
export function rememberVisit(user: string, area: AreaId, path: string): () => void {
  const before = readVisit(user);
  const keep = (v: Visit | null) => {
    visit = v;
    write(() => sessionStorage, VISIT_KEY, v);
  };
  keep({ user, area, last: { ...before?.last, [area]: path } });
  return () => keep(before);
}

export type OpenGroups = Partial<Record<GroupId, boolean>>;

/** The groups the person opened (true) or closed (false) in this browser. */
export function readGroups(): OpenGroups {
  const raw = read(() => localStorage, GROUPS_KEY);
  if (!raw || typeof raw !== "object" || Array.isArray(raw)) return {};
  return Object.fromEntries(Object.entries(raw).filter(([, v]) => typeof v === "boolean"));
}

export function rememberGroup(id: GroupId, open: boolean) {
  write(() => localStorage, GROUPS_KEY, { ...readGroups(), [id]: open });
}

/** Test seam: forget this session's visit. */
export function resetVisit() {
  visit = null;
}
