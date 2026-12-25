// The passkey dialog and the side panel's countdown (the gate and the words: passkey-core.ts).
import { useCallback, useEffect, useRef, useState } from "react";
import { useAdmin } from "./kit";
import { type Intent, type PasskeyFailure, PasskeyError, confirmPasskey, nothingKey, setGate } from "./passkey-core";

// ---- the page's side ------------------------------------------------------------------------

type Ask = { intent: Intent; phase: "ask" | "waiting" | "failed"; failure?: PasskeyFailure; resolve: () => void; reject: (e: PasskeyError) => void };

/** The dialog, the window and the gate: Admin renders it once, around every section. */
export function usePasskey(initialUntil: string | null | undefined) {
  const [ask, setAsk] = useState<Ask | null>(null);
  const [win, setWin] = useState<{ until: number; exact: boolean } | null>(null);
  // the session's own window, from GET /v1/me (a sign-in with the passkey starts one)
  useEffect(() => {
    const u = initialUntil ? Date.parse(initialUntil) : NaN;
    if (Number.isFinite(u) && u > Date.now()) setWin({ until: u, exact: true });
  }, [initialUntil]);
  const [justConfirmed, setJustConfirmed] = useState(false);
  useEffect(() => {
    setGate({
      confirm: (intent) =>
        new Promise<void>((resolve, reject) => {
          setAsk({ intent, phase: "ask", resolve, reject });
        }),
    });
    return () => setGate(null);
  }, []);
  const run = useCallback(
    async (other: boolean) => {
      if (!ask) return;
      setAsk({ ...ask, phase: "waiting", failure: undefined });
      try {
        const w = await confirmPasskey(ask.intent, other);
        setWin(w);
        setJustConfirmed(true);
        setAsk(null);
        ask.resolve();
      } catch (e) {
        setAsk({ ...ask, phase: "failed", failure: e instanceof PasskeyError ? e.code : "server" });
      }
    },
    [ask],
  );
  const cancel = useCallback(() => {
    if (!ask) return;
    setAsk(null);
    ask.reject(new PasskeyError(ask.failure ?? "cancelled", ask.intent));
  }, [ask]);
  // the server asked again (a decision answered reauth_required): the window is over
  useEffect(() => {
    if (ask?.phase === "ask") setWin(null);
  }, [ask?.phase]);
  const clearJust = useCallback(() => setJustConfirmed(false), []);
  return { ask, run, cancel, win, justConfirmed, clearJust };
}

/** The confirmation's words: what is being decided and why it needs the passkey. */
function why(t: (k: string, p?: Record<string, string | number>) => string, i: Intent) {
  return t(`passkey.why.${i.action}`, { n: i.n ?? 1, what: i.what ?? "" });
}

const FOCUSABLE = 'button:not([disabled]), [href], input:not([disabled]), [tabindex]:not([tabindex="-1"])';

export function PasskeyDialog({ ask, run, cancel }: { ask: Ask; run: (other: boolean) => void; cancel: () => void }) {
  const { t } = useAdmin();
  const box = useRef<HTMLDivElement>(null);
  const before = useRef<Element | null>(null);
  useEffect(() => {
    before.current = document.activeElement;
    return () => (before.current as HTMLElement | null)?.focus?.();
  }, []);
  useEffect(() => {
    // the first button takes the focus at each step
    box.current?.querySelector<HTMLElement>("[data-first]")?.focus();
  }, [ask.phase]);
  const onKey = (e: React.KeyboardEvent) => {
    if (e.key === "Escape") {
      e.preventDefault();
      if (ask.phase !== "waiting") cancel();
      return;
    }
    if (e.key !== "Tab" || !box.current) return;
    const els = [...box.current.querySelectorAll<HTMLElement>(FOCUSABLE)];
    if (els.length === 0) return;
    const first = els[0]!;
    const last = els.at(-1)!;
    if (e.shiftKey && document.activeElement === first) {
      e.preventDefault();
      last.focus();
    } else if (!e.shiftKey && document.activeElement === last) {
      e.preventDefault();
      first.focus();
    }
  };
  const failed = ask.phase === "failed" && ask.failure;
  return (
    <div className="pk-backdrop" onMouseDown={(e) => e.target === e.currentTarget && ask.phase !== "waiting" && cancel()}>
      <div
        ref={box}
        className="pk-dialog"
        role={failed ? "alertdialog" : "dialog"}
        aria-modal="true"
        aria-labelledby="pk-title"
        aria-describedby="pk-body"
        onKeyDown={onKey}
      >
        <h2 id="pk-title">{t(failed ? "passkey.failed_title" : "passkey.title")}</h2>
        <div id="pk-body">
          {failed ? (
            <p className="pk-fail">{t(`passkey.fail.${ask.failure}`, { nothing: t(nothingKey(ask.intent.action)) })}</p>
          ) : (
            <>
              <p className="pk-why">{why(t, ask.intent)}</p>
              <p className="small muted">{t("passkey.how")}</p>
            </>
          )}
          {ask.phase === "waiting" && (
            <p className="small" role="status">
              <span className="spinner" aria-hidden="true" /> {t("passkey.waiting")}
            </p>
          )}
        </div>
        <div className="pk-actions">
          <button type="button" className="primary" data-first disabled={ask.phase === "waiting"} onClick={() => run(false)}>
            {t(failed ? "passkey.try_again" : "passkey.use")}
          </button>
          {failed && ask.failure !== "server" && (
            <button type="button" onClick={() => run(true)}>
              {t("passkey.other_device")}
            </button>
          )}
          <button type="button" disabled={ask.phase === "waiting"} onClick={cancel}>
            {t("admin.cancel")}
          </button>
        </div>
      </div>
    </div>
  );
}

/** The side panel's line: how long decisions go without asking, counted down. */
export function PasskeyStatus({ win, justConfirmed, clearJust }: { win: { until: number; exact: boolean } | null; justConfirmed: boolean; clearJust: () => void }) {
  const { t } = useAdmin();
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    const i = setInterval(() => setNow(Date.now()), 5_000);
    return () => clearInterval(i);
  }, []);
  useEffect(() => {
    if (!justConfirmed) return;
    setNow(Date.now());
    const x = setTimeout(clearJust, 8_000);
    return () => clearTimeout(x);
  }, [justConfirmed, clearJust]);
  const left = win ? win.until - now : 0;
  const on = left > 0;
  const mins = Math.ceil(left / 60_000);
  const text = !on
    ? t("passkey.status_off")
    : left < 60_000
      ? t(win!.exact ? "passkey.status_under_minute" : "passkey.status_under_minute_about")
      : t(win!.exact ? "passkey.status_on" : "passkey.status_on_about", { n: mins });
  return (
    <div className={on ? "pk-status on" : "pk-status"}>
      <p className="small">
        <span className="dot" aria-hidden="true" /> {text}
      </p>
      {/* said once, when it happens, not at every tick */}
      <p className="small pk-confirmed" role="status" aria-live="polite">
        {justConfirmed && on ? t("passkey.confirmed", { n: Math.round((win!.until - now) / 60_000) || 1 }) : ""}
      </p>
    </div>
  );
}
