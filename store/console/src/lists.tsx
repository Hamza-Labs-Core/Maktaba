// A list's search, status filter and sort, kept in the page's query (?q=&status=&sort=) so a
// filtered list can be bookmarked, shared and reloaded. The pieces take their words as props:
// the developer portal and the admin pages both use them.
import { type ReactNode, useCallback, useEffect, useId, useMemo, useState } from "react";

export interface ListQuery {
  q: string;
  status: string;
  sort: string;
}

export interface SortDef<T> {
  key: string;
  label: string;
  /** the direction a column header announces while this sort is on */
  dir: "ascending" | "descending";
  cmp: (a: T, b: T) => number;
}

export interface ListSpec<T> {
  /** the text a search looks in (ids, names, versions) */
  text: (item: T) => string;
  /** the item's status, for the status filter */
  status?: (item: T) => string;
  sorts: SortDef<T>[];
}

const KEYS = ["q", "status", "sort"] as const;

/** The values a list accepts from its URL: anything else is the default (a sort) or none (a status). */
export interface Allowed {
  sorts: readonly string[];
  statuses?: readonly string[];
}

/**
 * The query a URL gives, each value checked against the list's own: a sort or status from the URL
 * is only ever a string compared with these, never a key looked up on an object.
 */
export function parseQuery(search: string, defaultSort: string, allowed: Allowed): ListQuery {
  const u = new URLSearchParams(search);
  const sort = u.get("sort") ?? "";
  const status = u.get("status") ?? "";
  return {
    q: (u.get("q") ?? "").slice(0, 200),
    status: allowed.statuses?.includes(status) ? status : "",
    sort: allowed.sorts.includes(sort) ? sort : defaultSort,
  };
}

const readQuery = (defaultSort: string, allowed: Allowed) => parseQuery(typeof location === "undefined" ? "" : location.search, defaultSort, allowed);

/** The list's query and a setter that writes it back to the URL (replacing, not pushing, history). */
export function useListQuery(
  defaultSort: string,
  allowedSorts: readonly string[],
  allowedStatuses?: readonly string[],
): { query: ListQuery; set: (p: Partial<ListQuery>) => void; clear: () => void; active: boolean } {
  const key = `${allowedSorts.join(",")}|${allowedStatuses?.join(",") ?? ""}`;
  // the lists are constants of the section: the memo keeps one object for them
  const allowed = useMemo<Allowed>(() => ({ sorts: allowedSorts, statuses: allowedStatuses }), [key]);
  const [query, setQuery] = useState<ListQuery>(() => readQuery(defaultSort, allowed));
  useEffect(() => {
    const pop = () => setQuery(readQuery(defaultSort, allowed));
    addEventListener("popstate", pop);
    return () => removeEventListener("popstate", pop);
  }, [defaultSort, allowed]);
  const write = useCallback(
    (given: ListQuery) => {
      const n: ListQuery = {
        q: given.q.slice(0, 200),
        status: allowed.statuses?.includes(given.status) ? given.status : "",
        sort: allowed.sorts.includes(given.sort) ? given.sort : defaultSort,
      };
      const u = new URLSearchParams(location.search);
      for (const k of KEYS) {
        const v = n[k].trim() === "" || (k === "sort" && n[k] === defaultSort) ? "" : n[k];
        if (v) u.set(k, v);
        else u.delete(k);
      }
      const qs = u.toString();
      history.replaceState(history.state, "", `${location.pathname}${qs ? `?${qs}` : ""}${location.hash}`);
      setQuery(n);
    },
    [defaultSort, allowed],
  );
  const set = useCallback((p: Partial<ListQuery>) => write({ ...readQuery(defaultSort, allowed), ...p }), [write, defaultSort, allowed]);
  const clear = useCallback(() => write({ q: "", status: "", sort: defaultSort }), [write, defaultSort]);
  const active = query.q.trim() !== "" || query.status !== "" || query.sort !== defaultSort;
  return { query, set, clear, active };
}

/** The items the query shows, in its order. An unknown sort keeps the first one's order. */
export function applyList<T>(items: readonly T[], query: ListQuery, spec: ListSpec<T>): T[] {
  const words = query.q.trim().toLowerCase().split(/\s+/).filter(Boolean);
  const out = items.filter(
    (i) =>
      (!query.status || !spec.status || spec.status(i) === query.status) &&
      words.every((w) => spec.text(i).toLowerCase().includes(w)),
  );
  const sort = spec.sorts.find((s) => s.key === query.sort) ?? spec.sorts[0];
  return sort ? out.sort(sort.cmp) : out;
}

/** Text order for ids and names, the same in every language: a, b, c; 2 before 10. */
export const byText = (a: string, b: string) => a.localeCompare(b, "en", { numeric: true, sensitivity: "base" });
/** Newest first, for ISO dates (a missing date last). */
export const byNewest = (a: string | null | undefined, b: string | null | undefined) => (b ?? "").localeCompare(a ?? "");

export interface ListWords {
  search: string;
  status: string;
  allStatuses: string;
  sort: string;
  clear: string;
  /** "{shown} of {total}" with the numbers in place */
  count: string;
}

/** The list's tools: search, status, sort (the sort select is for narrow columns; wide ones sort by their headers), clear. */
export function ListTools({
  query,
  set,
  clear,
  active,
  words,
  statuses,
  sorts,
  placeholder,
  extra,
}: {
  query: ListQuery;
  set: (p: Partial<ListQuery>) => void;
  clear: () => void;
  active: boolean;
  words: ListWords;
  statuses?: { value: string; label: string }[];
  sorts: { key: string; label: string }[];
  placeholder?: string;
  extra?: ReactNode;
}) {
  const id = useId();
  return (
    <div className="list-tools" role="search">
      <label className="lt-search">
        <span>{words.search}</span>
        <input
          type="search"
          dir="auto"
          value={query.q}
          placeholder={placeholder}
          onChange={(e) => set({ q: e.target.value })}
          aria-describedby={`${id}-count`}
        />
      </label>
      {statuses && statuses.length > 0 && (
        <label className="lt-status">
          <span>{words.status}</span>
          <select value={query.status} onChange={(e) => set({ status: e.target.value })}>
            <option value="">{words.allStatuses}</option>
            {statuses.map((s) => (
              <option key={s.value} value={s.value}>
                {s.label}
              </option>
            ))}
          </select>
        </label>
      )}
      <label className="lt-sort">
        <span>{words.sort}</span>
        <select value={query.sort} onChange={(e) => set({ sort: e.target.value })}>
          {sorts.map((s) => (
            <option key={s.key} value={s.key}>
              {s.label}
            </option>
          ))}
        </select>
      </label>
      {extra}
      <div className="lt-end">
        <p id={`${id}-count`} className="lt-count muted small" aria-live="polite">
          {words.count}
        </p>
        {active && (
          <button type="button" className="quiet lt-clear" onClick={clear}>
            {words.clear}
          </button>
        )}
      </div>
    </div>
  );
}

/**
 * A column header that sorts: a button, and aria-sort while one of its sorts is on. keys are the
 * column's sorts, the first taken on the first press; a second press takes the next.
 */
export function SortHeader({
  label,
  keys,
  sort,
  onSort,
  dirOf,
  className,
  hint,
}: {
  label: string;
  keys: string[];
  sort: string;
  onSort: (key: string) => void;
  dirOf: (key: string) => "ascending" | "descending";
  className?: string;
  /** the words for "sort by {label}" */
  hint: string;
}) {
  const on = keys.includes(sort);
  const next = on ? keys[(keys.indexOf(sort) + 1) % keys.length]! : keys[0]!;
  const dir = on ? dirOf(sort) : undefined;
  return (
    <th scope="col" className={className} aria-sort={dir}>
      <button type="button" className="sort-head" onClick={() => onSort(next)} title={hint}>
        <span>{label}</span>
        <span className={on ? "sort-mark on" : "sort-mark"} aria-hidden="true">
          {dir === "ascending" ? "▲" : dir === "descending" ? "▼" : "↕"}
        </span>
      </button>
    </th>
  );
}
