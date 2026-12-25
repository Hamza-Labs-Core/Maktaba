// Sign in, sign up, verify the email, and confirm it's you (re-auth).
import { type FormEvent, useEffect, useState } from "react";
import { ApiError, api, getPasskey } from "../api";
import { useShell } from "../App";
import { safeNext } from "../next";

/** After signing in: back to the page that sent the buyer here (?next=, checked), else the console page they asked for, else the account. */
function afterSignIn(go: (p: string) => void, path: string) {
  const next = safeNext(new URLSearchParams(location.search).get("next"), location.origin);
  // a buy page or the admin pages are the server's own pages: a full load
  if (next) location.assign(next);
  else if (/^\/(developers|account|link)(\/|$)/.test(path)) go(path + location.search);
  else go("/account");
}

const KEY = (
  <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.75" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" focusable="false">
    <circle cx="8" cy="15" r="4" />
    <path d="M11 12l9-9M17 6l3 3M15 8l2 2" />
  </svg>
);

/** The other form's link under a sign-in or sign-up card. */
function Switch({ text, link, to }: { text: string; link: string; to: string }) {
  const s = useShell();
  return (
    <p className="auth-switch">
      {text}{" "}
      <a
        href={to}
        onClick={(e) => {
          e.preventDefault();
          s.go(to);
        }}
      >
        {link}
      </a>
    </p>
  );
}

export function SignIn() {
  const s = useShell();
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [code, setCode] = useState("");
  const [needCode, setNeedCode] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setError("");
    setBusy(true);
    try {
      await api("POST", "/v1/sessions", { email, password, ...(code ? { code } : {}) });
      await s.reload();
      afterSignIn(s.go, s.path);
    } catch (err) {
      if (err instanceof ApiError && err.code === "code_required") setNeedCode(true);
      setError(s.errorText(err));
    } finally {
      setBusy(false);
    }
  };
  const passkey = async () => {
    setError("");
    setBusy(true);
    try {
      const o = await api<{ challenge_id: string; publicKey: { challenge: string } }>("POST", "/v1/sessions/passkey/options");
      await api("POST", "/v1/sessions/passkey", { challenge_id: o.challenge_id, credential: await getPasskey(o.publicKey) });
      await s.reload();
      afterSignIn(s.go, s.path);
    } catch (err) {
      setError(s.errorText(err));
    } finally {
      setBusy(false);
    }
  };
  return (
    <section className="auth" aria-labelledby="auth-title">
      <p className="admin-kicker">{s.t("app.name")}</p>
      <h1 id="auth-title">{s.t("signin.title")}</h1>
      <p className="note">{s.t("signin.note")}</p>
      <button type="button" className="primary wide passkey" onClick={() => void passkey()} disabled={busy}>
        {KEY}
        {s.t("signin.passkey")}
      </button>
      <p className="or" role="separator">
        <span>{s.t("auth.or_email")}</span>
      </p>
      <form onSubmit={submit}>
        <label>
          {s.t("signin.email")}
          <input type="email" autoComplete="username webauthn" value={email} onChange={(e) => setEmail(e.target.value)} required dir="ltr" />
        </label>
        <label>
          {s.t("signin.password")}
          <input
            type="password"
            autoComplete="current-password"
            value={password}
            onChange={(e) => setPassword(e.target.value)}
            required
            dir="ltr"
          />
        </label>
        {needCode && (
          <label>
            {s.t("signin.code")}
            <input
              inputMode="numeric"
              autoComplete="one-time-code"
              value={code}
              onChange={(e) => setCode(e.target.value)}
              dir="ltr"
              autoFocus
            />
          </label>
        )}
        {error && (
          <p role="alert" className="outcome bad">
            {error}
          </p>
        )}
        <button type="submit" disabled={busy}>
          {busy ? s.t("portal.working") : s.t("signin.submit")}
        </button>
      </form>
      <Switch text={s.t("auth.no_account")} link={s.t("signup.title")} to="/signup" />
    </section>
  );
}

export function SignUp() {
  const s = useShell();
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [name, setName] = useState("");
  const [done, setDone] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const short = password.length > 0 && password.length < 10;
  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (password.length < 10) return;
    setError("");
    setBusy(true);
    try {
      await api("POST", "/v1/accounts", { email, password, display_name: name, locale: s.lang });
      setDone(true);
      await s.reload();
    } catch (err) {
      setError(s.errorText(err));
    } finally {
      setBusy(false);
    }
  };
  if (done)
    return (
      <section className="auth" aria-labelledby="auth-title">
        <p className="admin-kicker">{s.t("app.name")}</p>
        <h1 id="auth-title">{s.t("auth.check_title")}</h1>
        <p role="status">{s.t("signup.check")}</p>
        <p className="note">{s.t("auth.check_note", { email })}</p>
      </section>
    );
  return (
    <section className="auth" aria-labelledby="auth-title">
      <p className="admin-kicker">{s.t("app.name")}</p>
      <h1 id="auth-title">{s.t("signup.title")}</h1>
      <p className="note">{s.t("signin.note")}</p>
      <form onSubmit={submit}>
        <label>
          {s.t("signup.name")}
          <input value={name} onChange={(e) => setName(e.target.value)} maxLength={80} autoComplete="nickname" />
        </label>
        <label>
          {s.t("signin.email")}
          <input type="email" autoComplete="username" value={email} onChange={(e) => setEmail(e.target.value)} required dir="ltr" />
        </label>
        <label>
          {s.t("signin.password")}
          <input
            type="password"
            autoComplete="new-password"
            minLength={10}
            value={password}
            onChange={(e) => setPassword(e.target.value)}
            required
            dir="ltr"
            aria-describedby="pw-help"
            aria-invalid={short || undefined}
          />
        </label>
        <p id="pw-help" className={short ? "field-error" : "muted small"}>
          {s.t("auth.password_help")}
        </p>
        {error && (
          <p role="alert" className="outcome bad">
            {error}
          </p>
        )}
        <button type="submit" disabled={busy}>
          {busy ? s.t("portal.working") : s.t("signup.submit")}
        </button>
      </form>
      <p className="muted small">{s.t("auth.after_signup")}</p>
      <Switch text={s.t("auth.have_account")} link={s.t("signin.submit")} to="/signin" />
    </section>
  );
}

export function Verify() {
  const s = useShell();
  const [state, setState] = useState<"working" | "done" | "failed">("working");
  useEffect(() => {
    // the token is in the fragment, never sent to a server in a URL
    const token = location.hash.slice(1);
    api("POST", "/v1/accounts/verify", { token })
      .then(() => setState("done"))
      .catch(() => setState("failed"));
  }, []);
  return (
    <section className="auth" aria-labelledby="auth-title">
      <p className="admin-kicker">{s.t("app.name")}</p>
      <h1 id="auth-title">{s.t("auth.verify_title")}</h1>
      <p role={state === "failed" ? "alert" : "status"} className={state === "failed" ? "outcome bad" : undefined}>
        {state === "working" && <span className="spinner" aria-hidden="true" />}{" "}
        {state === "working" ? s.t("verify.title") : state === "done" ? s.t("verify.done") : s.t("error.code_expired")}
      </p>
      {state === "done" && (
        <a
          className="button-link primary-link"
          href={s.me ? "/developers" : "/signin"}
          onClick={(e) => {
            e.preventDefault();
            void s.reload().then(() => s.go(s.me ? "/developers" : "/signin"));
          }}
        >
          {s.t(s.me ? "auth.continue" : "signin.submit")}
        </a>
      )}
    </section>
  );
}

/**
 * Runs action; on 401 reauth_required asks for a factor, then runs it again. The promise ends
 * with the action's own end, after the dialog if there was one (a cancelled dialog resolves).
 */
export function useReauth() {
  const [pending, setPending] = useState<null | { action: () => Promise<void>; resolve: () => void; reject: (e: unknown) => void }>(null);
  const run = (action: () => Promise<void>) =>
    new Promise<void>((resolve, reject) => {
      action().then(resolve, (e) => {
        if (e instanceof ApiError && e.code === "reauth_required") setPending({ action, resolve, reject });
        else reject(e);
      });
    });
  const dialog = pending ? (
    <Reauth
      onDone={async () => {
        setPending(null);
        try {
          await pending.action();
          pending.resolve();
        } catch (e) {
          pending.reject(e);
        }
      }}
      onCancel={() => {
        setPending(null);
        pending.resolve();
      }}
    />
  ) : null;
  return { run, dialog };
}

function Reauth({ onDone, onCancel }: { onDone: () => Promise<void>; onCancel: () => void }) {
  const s = useShell();
  const [code, setCode] = useState("");
  const [password, setPassword] = useState("");
  const [error, setError] = useState("");
  const hasMFA = (s.me?.factors.length ?? 0) > 0;
  const hasPasskey = !!s.me?.factors.some((f) => f.kind === "passkey");
  const confirm = async (e: FormEvent) => {
    e.preventDefault();
    try {
      await api("POST", "/v1/reauth", hasMFA ? { code } : { password });
      await onDone();
    } catch (err) {
      setError(s.errorText(err));
    }
  };
  const passkey = async () => {
    try {
      const o = await api<{ challenge_id: string; publicKey: { challenge: string } }>("POST", "/v1/reauth/passkey/options");
      await api("POST", "/v1/reauth", { challenge_id: o.challenge_id, credential: await getPasskey(o.publicKey) });
      await onDone();
    } catch (err) {
      setError(s.errorText(err));
    }
  };
  return (
    <div className="dialog-backdrop">
      <div
        role="dialog"
        aria-modal="true"
        aria-labelledby="reauth-title"
        aria-describedby="reauth-why"
        className="dialog"
        onKeyDown={(e) => {
          if (e.key === "Escape") onCancel();
        }}
      >
        <h2 id="reauth-title">{s.t("reauth.title")}</h2>
        <p id="reauth-why" className="muted small">
          {s.t("reauth.why")}
        </p>
        {hasPasskey && (
          <button type="button" className="primary wide passkey" onClick={() => void passkey()} autoFocus>
            {s.t("reauth.passkey")}
          </button>
        )}
        <form onSubmit={confirm}>
          {hasMFA ? (
            <label>
              {s.t("reauth.code")}
              <input value={code} onChange={(e) => setCode(e.target.value)} autoComplete="one-time-code" dir="ltr" autoFocus={!hasPasskey} />
            </label>
          ) : (
            <label>
              {s.t("reauth.password")}
              <input
                type="password"
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                autoComplete="current-password"
                dir="ltr"
                autoFocus
              />
            </label>
          )}
          {error && (
            <p role="alert" className="outcome bad">
              {error}
            </p>
          )}
          <div className="row-actions start">
            <button type="submit">{s.t("reauth.confirm")}</button>
            <button type="button" onClick={onCancel}>
              {s.t("portal.cancel")}
            </button>
          </div>
        </form>
      </div>
    </div>
  );
}
