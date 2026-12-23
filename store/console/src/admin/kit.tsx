// What every admin section shares: the shell's context (language, the signed-in staff member,
// navigation, the flash message), the passkey retry of a staff action, and small pieces (the
// loading, error and empty states, a two-step button, a date).
import { createContext, type ReactNode, useCallback, useContext, useEffect, useState } from "react";
import { ApiError, api, getPasskey } from "../api";
import type { Lang } from "../i18n";
import { at, hasAdminWord } from "./words";
import { hasWord } from "../i18n";

export interface Staff {
  id: string;
  display_name: string;
  email: string;
  roles: string[];
}

export interface AdminShell {
  lang: Lang;
  t: (k: string, p?: Record<string, string | number>) => string;
  me: Staff;
  isAdmin: boolean;
  go: (path: string, flash?: string) => void;
  flash: string;
  setFlash: (s: string) => void;
  errorText: (e: unknown) => string;
  /** the queue's length, for the nav; a section that changes it calls refreshCounts */
  counts: { queue: number | null; reports: number | null };
  refreshCounts: () => void;
}

export const AdminCtx = createContext<AdminShell | null>(null);
export const useAdmin = () => useContext(AdminCtx)!;

export function errorTextFor(lang: Lang, e: unknown): string {
  if (e instanceof ApiError) {
    const k = `error.${e.code}`;
    if (hasAdminWord(k) || hasWord(k)) return at(lang, k);
  }
  if (e instanceof DOMException && (e.name === "NotAllowedError" || e.name === "AbortError")) return at(lang, "error.passkey_cancelled");
  return at(lang, "error.generic");
}

/** A staff action: on 401 reauth_required, confirm the passkey once, then try again. */
export async function withPasskey<T>(f: () => Promise<T>): Promise<T> {
  try {
    return await f();
  } catch (e) {
    if (!(e instanceof ApiError) || e.code !== "reauth_required") throw e;
    const o = await api<{ challenge_id: string; publicKey: { challenge: string } }>("POST", "/v1/reauth/passkey/options");
    await api("POST", "/v1/reauth", { challenge_id: o.challenge_id, credential: await getPasskey(o.publicKey) });
    return f();
  }
}

/** A GET the section shows: its data, its error, and a reload. */
export function useLoad<T>(path: string | null): { data: T | null; error: unknown; loading: boolean; reload: () => void } {
  const [data, setData] = useState<T | null>(null);
  const [error, setError] = useState<unknown>(null);
  const [loading, setLoading] = useState(!!path);
  const [n, setN] = useState(0);
  useEffect(() => {
    if (!path) return;
    let live = true;
    setLoading(true);
    setError(null);
    api<T>("GET", path).then(
      (d) => live && (setData(d), setLoading(false)),
      (e) => live && (setError(e), setLoading(false)),
    );
    return () => {
      live = false;
    };
  }, [path, n]);
  return { data, error, loading, reload: useCallback(() => setN((x) => x + 1), []) };
}

export function Loading() {
  const { t } = useAdmin();
  return (
    <p className="admin-state" role="status" aria-live="polite">
      <span className="spinner" aria-hidden="true" />
      {t("admin.loading")}
    </p>
  );
}

export function LoadError({ error, retry }: { error: unknown; retry: () => void }) {
  const { t, errorText } = useAdmin();
  return (
    <div className="admin-state error" role="alert">
      <p>{errorText(error)}</p>
      <button type="button" onClick={retry}>
        {t("admin.retry")}
      </button>
    </div>
  );
}

export function Empty({ children }: { children: ReactNode }) {
  return <p className="admin-state empty">{children}</p>;
}

/** An id, a version, a key: always left to right, isolated from the text around it. */
export function Ltr({ children, code = true }: { children: ReactNode; code?: boolean }) {
  return <bdi dir="ltr">{code ? <code>{children}</code> : children}</bdi>;
}

export function When({ iso }: { iso: string | null | undefined }) {
  const { lang } = useAdmin();
  if (!iso) return null;
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return <>{iso}</>;
  return (
    <time dateTime={iso}>
      {new Intl.DateTimeFormat(lang === "ar" ? "ar" : "en-GB", { dateStyle: "medium", timeStyle: "short" }).format(d)}
    </time>
  );
}

export const whenText = (lang: Lang, iso: string) => {
  const d = new Date(iso);
  return Number.isNaN(d.getTime()) ? iso : new Intl.DateTimeFormat(lang === "ar" ? "ar" : "en-GB", { dateStyle: "medium" }).format(d);
};

/** A consequential action in two steps: the button, then "Confirm" and "Cancel" in its place. */
export function ConfirmButton({
  label,
  onConfirm,
  disabled,
  danger,
}: {
  label: string;
  onConfirm: () => void | Promise<void>;
  disabled?: boolean;
  danger?: boolean;
}) {
  const { t } = useAdmin();
  const [asking, setAsking] = useState(false);
  if (!asking)
    return (
      <button type="button" className={danger ? "danger" : undefined} disabled={disabled} onClick={() => setAsking(true)}>
        {label}
      </button>
    );
  return (
    <span className="confirm-pair">
      <button
        type="button"
        className={danger ? "danger solid" : "primary"}
        // the confirm button takes the focus the first button had
        autoFocus
        onClick={() => {
          setAsking(false);
          void onConfirm();
        }}
      >
        {t("admin.confirm", { action: label })}
      </button>
      <button type="button" onClick={() => setAsking(false)}>
        {t("admin.cancel")}
      </button>
    </span>
  );
}

/** A section's head: the title (focused when the section opens, for screen readers), its lead and actions. */
export function SectionHead({ title, lead, actions }: { title: string; lead?: string; actions?: ReactNode }) {
  return (
    <header className="admin-head">
      <div>
        <h1 tabIndex={-1} id="admin-h1">
          {title}
        </h1>
        {lead && <p className="muted">{lead}</p>}
      </div>
      {actions && <div className="admin-head-actions">{actions}</div>}
    </header>
  );
}

/** A small result line after an action: success (status) or failure (alert). */
export function Outcome({ ok, text }: { ok: boolean; text: string }) {
  if (!text) return null;
  return ok ? (
    <p role="status" className="outcome ok">
      {text}
    </p>
  ) : (
    <p role="alert" className="outcome bad">
      {text}
    </p>
  );
}

// ---- filters and sorts, kept in the address (a reload or a shared link keeps them) -------

/**
 * A section's filters as strings in the query: each key's default stays out of the address.
 * Returns the values, a setter for some of them, and a reset to the defaults.
 */
/** The values a URL key may take: any other value, `?sort=constructor` among them, falls back to its default. */
export type QueryAllowed<T> = { [K in keyof T]?: readonly string[] };

/** A URL value as a filter takes it: one of the allowed values, else the default. Free text (no list) is kept as text. */
export function queryValue(v: string | null, fallback: string, allowed?: readonly string[]): string {
  if (v === null) return fallback;
  return !allowed || allowed.includes(v) ? v : fallback;
}

export function useQueryState<T extends Record<string, string>>(
  defaults: T,
  allowed: QueryAllowed<T> = {},
): [T, (p: Partial<T>) => void, () => void, boolean] {
  const read = (): T => {
    const sp = new URLSearchParams(location.search);
    const o = { ...defaults };
    for (const k of Object.keys(defaults) as (keyof T & string)[]) {
      o[k] = queryValue(sp.get(k), defaults[k], allowed[k]) as T[typeof k];
    }
    return o;
  };
  const [s, setS] = useState<T>(read);
  const write = (n: T) => {
    const sp = new URLSearchParams(location.search);
    for (const k of Object.keys(defaults)) {
      if (n[k] === defaults[k]) sp.delete(k);
      else sp.set(k, n[k]!);
    }
    const qs = sp.toString();
    history.replaceState(history.state, "", location.pathname + (qs ? `?${qs}` : ""));
    setS(n);
  };
  const changed = (Object.keys(defaults) as (keyof T)[]).some((k) => k !== "sort" && s[k] !== defaults[k]);
  return [s, (p) => write({ ...s, ...p }), () => write({ ...defaults, sort: s.sort ?? defaults.sort } as T), changed];
}

/** One filter: a small label over its select. */
export function Pick({
  label,
  value,
  onChange,
  options,
}: {
  label: string;
  value: string;
  onChange: (v: string) => void;
  options: [string, string][];
}) {
  return (
    <label className="pick-filter">
      <span>{label}</span>
      <select value={value} onChange={(e) => onChange(e.target.value)}>
        {options.map(([v, l]) => (
          <option key={v} value={v}>
            {l}
          </option>
        ))}
      </select>
    </label>
  );
}

/** The filters' toolbar: its controls, how many rows match, and Clear filters. */
export function FilterBar({
  children,
  shown,
  total,
  changed,
  clear,
}: {
  children: ReactNode;
  shown: number;
  total: number;
  changed: boolean;
  clear: () => void;
}) {
  const { t } = useAdmin();
  return (
    <div className="filter-bar" role="group" aria-label={t("filter.title")}>
      <div className="filter-controls">{children}</div>
      <div className="filter-foot">
        <span className="muted small" aria-live="polite">
          {t("filter.count", { n: shown, total })}
        </span>
        {changed && (
          <button type="button" className="quiet" onClick={clear}>
            {t("filter.clear")}
          </button>
        )}
      </div>
    </div>
  );
}

/** A column header that sorts: a button, and aria-sort when it is the table's order. */
export function SortTh({
  label,
  dir,
  onSort,
  className,
}: {
  label: string;
  dir: "ascending" | "descending" | null;
  onSort: () => void;
  className?: string;
}) {
  const { t } = useAdmin();
  return (
    <th scope="col" className={className} aria-sort={dir ?? undefined}>
      <button type="button" className="th-sort" onClick={onSort} aria-label={t("filter.sort_by", { col: label })}>
        {label}
        <span aria-hidden="true" className="th-arrow">
          {dir === "ascending" ? "↑" : dir === "descending" ? "↓" : "↕"}
        </span>
      </button>
    </th>
  );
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
