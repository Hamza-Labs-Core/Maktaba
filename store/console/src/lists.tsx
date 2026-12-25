// A list's search, status filter and sort, kept in the page's query (?q=&status=&sort=) so a
// filtered list can be bookmarked, shared and reloaded. The pieces take their words as props:
// the developer portal and the admin pages both use them.
import { type ReactNode, useId } from "react";
import { matches, readQuery, useQueryState } from "./query";

export type ListQuery = {
  q: string;
  status: string;
  sort: string;
};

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

/** The values a list accepts from its URL: anything else is the default (a sort) or none (a status). */
export interface Allowed {
  sorts: readonly string[];
  statuses?: readonly string[];
}

const DEFAULTS = (sort: string): ListQuery => ({ q: "", status: "", sort });
const lists = (allowed: Allowed) => ({ sort: allowed.sorts, status: allowed.statuses ?? [] });

/** The query a URL gives, each value checked against the list's own (query.ts). */
export function parseQuery(search: string, defaultSort: string, allowed: Allowed): ListQuery {
  return readQuery(search, DEFAULTS(defaultSort), lists(allowed));
}

/** The list's query and a setter that writes it back to the URL (replacing, not pushing, history). */
export function useListQuery(
  defaultSort: string,
  allowedSorts: readonly string[],
  allowedStatuses?: readonly string[],
): { query: ListQuery; set: (p: Partial<ListQuery>) => void; clear: () => void; active: boolean } {
  const [query, set] = useQueryState(DEFAULTS(defaultSort), lists({ sorts: allowedSorts, statuses: allowedStatuses }));
  // Clear filters puts the sort back too: a list's sort is one of its filters here
  const clear = () => set(DEFAULTS(defaultSort));
  const active = query.q.trim() !== "" || query.status !== "" || query.sort !== defaultSort;
  return { query, set, clear, active };
}

/** The items the query shows, in its order. An unknown sort keeps the first one's order. */
export function applyList<T>(items: readonly T[], query: ListQuery, spec: ListSpec<T>): T[] {
  const out = items.filter((i) => (!query.status || !spec.status || spec.status(i) === query.status) && matches(spec.text(i), query.q));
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
