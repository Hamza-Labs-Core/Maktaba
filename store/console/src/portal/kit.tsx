// What every portal section shares, in the admin console's look (its classes in brand/store.css):
// the loading, error and empty states, a section's head, a two-step button, a copy button, a
// date, the status pills and the developer's data (GET /v1/developers/me) loaded once.
import { createContext, type ReactNode, useCallback, useContext, useEffect, useState } from "react";
import { api } from "../api";
import { useShell } from "../App";

// ---- the developer's data ---------------------------------------------------------------

export interface DevKey {
  id: string;
  public_key?: string;
  added: string;
  revoked_at: string | null;
  suspended_at: string | null;
}

export interface DevPrefix {
  prefix: string;
  kind: "dns" | "community" | "maktaba" | string;
  token: string | null;
  verified_at: string | null;
  checked_at?: string | null;
  lapsed_at: string | null;
}

export interface DevPlugin {
  id: string;
  names: string;
  status: string;
  created?: string;
  live_version?: string | null;
  live_released?: string | null;
}

export interface DevSubmission {
  id: string;
  plugin: string;
  version: string;
  status: string;
  decision?: string;
  reasons?: string;
  created: string;
  checking_at?: string | null;
  checked_at?: string | null;
  asked_at?: string | null;
  decided_at?: string | null;
  /** for a replaced version: the version that replaced it */
  superseded_by_version?: string | null;
}

export interface DevData {
  developer: { agreement_version: number; status: string } | null;
  agreement_current: number;
  keys: DevKey[];
  prefixes: DevPrefix[];
  plugins: DevPlugin[];
  submissions: DevSubmission[];
}

export interface Loaded<T> {
  data: T | null;
  error: unknown;
  loading: boolean;
  reload: () => Promise<void>;
}

/** A GET a section shows: its data, its error, and a reload (which a caller may await). */
export function useLoad<T>(path: string | null): Loaded<T> {
  const [data, setData] = useState<T | null>(null);
  const [error, setError] = useState<unknown>(null);
  const [loading, setLoading] = useState(!!path);
  const reload = useCallback(async () => {
    if (!path) return;
    setLoading(true);
    try {
      setData(await api<T>("GET", path));
      setError(null);
    } catch (e) {
      setError(e);
    } finally {
      setLoading(false);
    }
  }, [path]);
  useEffect(() => {
    void reload();
  }, [reload]);
  return { data, error, loading, reload };
}

export const DevCtx = createContext<Loaded<DevData> | null>(null);
export const useDev = () => useContext(DevCtx)!;

/** Where the developer's setup is: each step done or not, and the first one still to do. */
export function setupOf(d: DevData | null, factors: number, roles: string[]) {
  const steps = {
    agreement: !!d && roles.includes("developer") && d.developer?.agreement_version === d.agreement_current && d.developer.status === "active",
    factor: factors > 0,
    key: !!d && d.keys.some((k) => !k.revoked_at && !k.suspended_at),
    prefix: !!d && d.prefixes.some((p) => p.verified_at && !p.lapsed_at),
  };
  const order = ["agreement", "factor", "key", "prefix"] as const;
  const next = order.find((k) => !steps[k]) ?? null;
  return { steps, order, next, ready: next === null };
}

// ---- statuses ---------------------------------------------------------------------------

export type Tone = "ok" | "wait" | "act" | "bad" | "quiet";

/**
 * Where a submission is, in the portal's words: the server's status, with an approved version
 * that homes install now told apart as published.
 */
export function phaseOf(s: Pick<DevSubmission, "plugin" | "version" | "status">, plugins: DevPlugin[] | undefined): string {
  if (s.status !== "approved") return s.status;
  const p = plugins?.find((x) => x.id === s.plugin);
  return p && p.status === "listed" && p.live_version === s.version ? "published" : "approved";
}

export const PHASES = ["uploading", "checking", "in_review", "asked", "approved", "published", "rejected", "withdrawn", "superseded"] as const;

const TONES: Record<string, Tone> = {
  uploading: "wait",
  checking: "wait",
  in_review: "wait",
  asked: "act",
  approved: "ok",
  published: "ok",
  rejected: "bad",
  withdrawn: "quiet",
  superseded: "quiet",
  listed: "ok",
  draft: "wait",
  delisted: "quiet",
  removed: "bad",
  active: "ok",
  revoked: "quiet",
  suspended: "bad",
  verified: "ok",
  pending: "act",
  lapsed: "bad",
};

/** A status as a pill: a dot in its tone, then its words. */
export function Pill({ status, label, tone }: { status: string; label?: string; tone?: Tone }) {
  const { t } = useShell();
  return (
    <span className={`pill tone-${tone ?? TONES[status] ?? "quiet"}`} data-status={status}>
      <span className="dot" aria-hidden="true" />
      {label ?? t(`pill.${status}`)}
    </span>
  );
}

/** A submission's status pill: a replaced one names the version that replaced it. */
export function SubPill({ phase, by }: { phase: string; by?: string | null }) {
  const { t } = useShell();
  return <Pill status={phase} label={phase === "superseded" && by ? t("pill.superseded_by", { version: by }) : undefined} />;
}

// ---- states -----------------------------------------------------------------------------

export function Loading() {
  const { t } = useShell();
  return (
    <p className="admin-state" role="status" aria-live="polite">
      <span className="spinner" aria-hidden="true" />
      {t("portal.loading")}
    </p>
  );
}

export function LoadError({ error, retry }: { error: unknown; retry: () => void }) {
  const { t, errorText } = useShell();
  return (
    <div className="admin-state error" role="alert">
      <p>{errorText(error)}</p>
      <button type="button" onClick={retry}>
        {t("portal.retry")}
      </button>
    </div>
  );
}

export function Empty({ children, action }: { children: ReactNode; action?: ReactNode }) {
  return (
    <div className="admin-state empty">
      <p>{children}</p>
      {action}
    </div>
  );
}

/** An id, a version, a key: always left to right, isolated from the text around it. */
export function Ltr({ children, code = true }: { children: ReactNode; code?: boolean }) {
  return <bdi dir="ltr">{code ? <code>{children}</code> : children}</bdi>;
}

/** A plugin id, prefix or domain that wraps only after a dot, never inside a name. */
export function Pid({ id }: { id: string }) {
  const parts = id.split(".");
  return (
    <code className="pid-text">
      <span className="visually-hidden">{id}</span>
      <span aria-hidden="true">
        {parts.map((x, n) => (
          // each name a box of its own: a line may break between boxes, never inside one
          <span key={n}>{n < parts.length - 1 ? `${x}.` : x}</span>
        ))}
      </span>
    </code>
  );
}

export const dateText = (lang: string, iso: string, time = false) => {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  return new Intl.DateTimeFormat(lang === "ar" ? "ar" : "en-GB", time ? { dateStyle: "medium", timeStyle: "short" } : { dateStyle: "medium" }).format(d);
};

export function When({ iso, time = false }: { iso: string | null | undefined; time?: boolean }) {
  const { lang } = useShell();
  if (!iso) return <span className="muted">—</span>;
  return <time dateTime={iso}>{dateText(lang, iso, time)}</time>;
}

/** A section's head: the title (focused when the section opens, for screen readers), its lead and actions. */
export function SectionHead({ title, lead, actions, kicker }: { title: ReactNode; lead?: ReactNode; actions?: ReactNode; kicker?: ReactNode }) {
  return (
    <header className="admin-head">
      <div>
        {kicker && <p className="admin-kicker">{kicker}</p>}
        <h1 tabIndex={-1} id="portal-h1">
          {title}
        </h1>
        {lead && <p className="muted">{lead}</p>}
      </div>
      {actions && <div className="admin-head-actions">{actions}</div>}
    </header>
  );
}

/** A consequential action in two steps: the button, then "Confirm" and "Cancel" in its place. */
export function ConfirmButton({
  label,
  confirmLabel,
  onConfirm,
  disabled,
  danger,
}: {
  label: string;
  confirmLabel?: string;
  onConfirm: () => void | Promise<void>;
  disabled?: boolean;
  danger?: boolean;
}) {
  const { t } = useShell();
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
        autoFocus
        onClick={() => {
          setAsking(false);
          void onConfirm();
        }}
      >
        {confirmLabel ?? t("portal.confirm", { action: label })}
      </button>
      <button type="button" onClick={() => setAsking(false)}>
        {t("portal.cancel")}
      </button>
    </span>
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

/** Copies a value (an id, a DNS record) and says so where a screen reader hears it. */
export function Copy({ value, label }: { value: string; label: string }) {
  const { t } = useShell();
  const [done, setDone] = useState(false);
  useEffect(() => {
    if (!done) return;
    const x = setTimeout(() => setDone(false), 2000);
    return () => clearTimeout(x);
  }, [done]);
  return (
    <button
      type="button"
      className="quiet copy"
      aria-label={done ? t("portal.copied") : `${t("portal.copy")}: ${label}`}
      onClick={() => {
        void navigator.clipboard?.writeText(value).then(
          () => setDone(true),
          () => undefined,
        );
      }}
    >
      <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.75" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" focusable="false">
        {done ? <path d="M5 12l5 5 9-10" /> : <path d="M9 9h10v12H9zM5 15H4V3h12v1" />}
      </svg>
      <span className="copy-word" aria-hidden="true">
        {done ? t("portal.copied") : t("portal.copy")}
      </span>
      <span className="visually-hidden" aria-live="polite">
        {done ? t("portal.copied") : ""}
      </span>
    </button>
  );
}

/** A link inside the console: no full load. */
export function Go({ to, children, className, label }: { to: string; children: ReactNode; className?: string; label?: string }) {
  const { go } = useShell();
  return (
    <a
      href={to}
      className={className}
      aria-label={label}
      onClick={(e) => {
        if (e.metaKey || e.ctrlKey || e.shiftKey || e.button !== 0) return;
        e.preventDefault();
        go(to);
      }}
    >
      {children}
    </a>
  );
}

/** A plugin's name in the page's language, from the catalog's {"en","ar"}; the id when it has none. */
export function nameOf(p: Pick<DevPlugin, "id" | "names">, lang: string): string {
  try {
    const n = JSON.parse(p.names || "{}") as Record<string, string>;
    return n[lang] || n.en || "";
  } catch {
    return "";
  }
}

/** The flash line a page shows once, after the action that sent the developer here. */
export function Flash() {
  const { flash, setFlash, t } = useShell();
  if (!flash) return null;
  return (
    <div className="flash" role="status">
      <span>{flash}</span>
      <button type="button" className="quiet" onClick={() => setFlash("")}>
        {t("portal.dismiss")}
      </button>
    </div>
  );
}

/** The list tools' words for a list that shows shown of total. */
export function listWords(t: (k: string, p?: Record<string, string | number>) => string, shown: number, total: number) {
  return {
    search: t("list.search"),
    status: t("list.status"),
    allStatuses: t("list.all"),
    sort: t("list.sort"),
    clear: t("list.clear"),
    count: shown === total ? t("list.count_all", { total }) : t("list.count", { shown, total }),
  };
}
