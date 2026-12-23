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
