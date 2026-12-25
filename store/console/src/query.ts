// A page's filters and sorts as strings in its query (?q=&status=&sort=…), so a filtered list
// can be bookmarked, shared and reloaded: the admin pages and the developer portal both keep
// theirs here. A value from the URL is only ever a string compared with the values a key
// allows, never a key looked up on an object: `?sort=constructor` is the default.
import { useCallback, useEffect, useState } from "react";

/** The values a URL key may take: any other value falls back to its default. A key with no list is free text. */
export type QueryAllowed<T> = { [K in keyof T]?: readonly string[] };

/** The longest free text a URL value keeps. */
const TEXT_MAX = 200;

/** A URL value as a filter takes it: one of the allowed values, else the default. Free text (no list) is kept as text. */
export function queryValue(v: string | null, fallback: string, allowed?: readonly string[]): string {
  if (v === null) return fallback;
  if (!allowed) return v.slice(0, TEXT_MAX);
  return allowed.includes(v) ? v : fallback;
}

/** The query a URL's search gives for these keys, each checked against its allowed values. */
export function readQuery<T extends Record<string, string>>(search: string, defaults: T, allowed: QueryAllowed<T> = {}): T {
  const sp = new URLSearchParams(search);
  const o = { ...defaults };
  for (const k of Object.keys(defaults) as (keyof T & string)[]) o[k] = queryValue(sp.get(k), defaults[k], allowed[k]) as T[typeof k];
  return o;
}

const here = () => (typeof location === "undefined" ? "" : location.search);

/**
 * The page's values for these keys, a setter for some of them (written back to the address,
 * replacing history, each default left out), a reset of all but the sort, and whether any
 * filter (not the sort) is off its default. Back and forward read the address again.
 */
export function useQueryState<T extends Record<string, string>>(
  defaults: T,
  allowed: QueryAllowed<T> = {},
): [T, (p: Partial<T>) => void, () => void, boolean] {
  const [s, setS] = useState<T>(() => readQuery(here(), defaults, allowed));
  // the defaults and lists are a section's constants: their text stands for them
  const key = JSON.stringify([defaults, allowed]);
  useEffect(() => {
    const pop = () => setS(readQuery(here(), defaults, allowed));
    addEventListener("popstate", pop);
    return () => removeEventListener("popstate", pop);
  }, [key]);
  const write = useCallback(
    (p: Partial<T>) => {
      // what is written is read back through the same lists, so a bad value never reaches the page
      const merged: Record<string, string> = { ...readQuery(here(), defaults, allowed) };
      for (const [k, v] of Object.entries(p)) if (typeof v === "string") merged[k] = v;
      const n = readQuery(new URLSearchParams(merged).toString(), defaults, allowed);
      const sp = new URLSearchParams(location.search);
      for (const k of Object.keys(defaults)) {
        if (n[k] === defaults[k] || n[k]!.trim() === "") sp.delete(k);
        else sp.set(k, n[k]!);
      }
      const qs = sp.toString();
      history.replaceState(history.state, "", `${location.pathname}${qs ? `?${qs}` : ""}${location.hash}`);
      setS(n);
    },
    [key],
  );
  const changed = (Object.keys(defaults) as (keyof T)[]).some((k) => k !== "sort" && s[k] !== defaults[k]);
  const clear = useCallback(() => {
    const { sort: _kept, ...rest } = defaults;
    write(rest as Partial<T>);
  }, [write, key]);
  return [s, write, clear, changed];
}

/** Text that matches a search: every word of it, case and accents aside. */
export function matches(text: string, q: string): boolean {
  const norm = (s: string) => s.toLocaleLowerCase().normalize("NFKD").replace(/\p{M}/gu, "");
  const hay = norm(text);
  return norm(q)
    .split(/\s+/)
    .filter(Boolean)
    .every((w) => hay.includes(w));
}
