// Confirming a staff decision with the passkey (54.15 §7): every staff decision needs a passkey
// confirmed in the last 5 minutes (web/auth.ts, reauthedPasskey). When the server asks
// (401 reauth_required), and only then, the page says first what is being confirmed and why, in
// its own dialog; "Use passkey" opens the browser's passkey sheet. A failure says, in plain words,
// what happened and that nothing changed, and offers to try again. Once confirmed, the side panel
// counts down the window the server answered with. This file has no React: kit.tsx and the
// dialog (passkey.tsx) both use it.
import { ApiError, api, getPasskey } from "../api";

/** What a staff decision is, for the dialog's words. */
export type PasskeyAction =
  | "approve"
  | "approve_batch"
  | "reject"
  | "ask"
  | "report_resolve"
  | "rating_hide"
  | "revocation_add"
  | "revocation_lift"
  | "role_grant"
  | "role_revoke"
  | "suspend"
  | "mfa_reset_start"
  | "mfa_reset_cancel"
  | "publisher";

export interface Intent {
  action: PasskeyAction;
  /** how many, for a batch */
  n?: number;
  /** what it acts on: a plugin and version, an account, a role */
  what?: string;
}

export type PasskeyFailure = "cancelled" | "timed_out" | "no_passkey" | "wrong_account" | "server";

/** The passkey was not confirmed: nothing was sent. */
export class PasskeyError extends Error {
  constructor(
    readonly code: PasskeyFailure,
    readonly intent: Intent,
  ) {
    super(code);
  }
}

/** How long the browser's sheet waits before it gives up. */
export const PASSKEY_TIMEOUT_MS = 120_000;
/** The server's window (web/auth.ts REAUTH_MS), when it does not answer with one. */
export const WINDOW_MS = 5 * 60_000;

/**
 * Asks the browser for the passkey and confirms it with the store. Answers when the confirmation
 * stops counting, and whether the server said so (exact) or it is counted from now (about).
 */
export async function confirmPasskey(intent: Intent, other = false): Promise<{ until: number; exact: boolean }> {
  let o: { challenge_id: string; publicKey: { challenge: string } };
  try {
    o = await api("POST", "/v1/reauth/passkey/options");
  } catch {
    throw new PasskeyError("server", intent);
  }
  // a browser with no passkeys at all
  if (typeof navigator === "undefined" || !navigator.credentials?.get) throw new PasskeyError("no_passkey", intent);
  const started = Date.now();
  let credential: unknown;
  try {
    // "another device": the browser offers a phone or a security key (a QR code to scan)
    credential = await getPasskey({ ...o.publicKey, timeout: PASSKEY_TIMEOUT_MS, ...(other ? { hints: ["hybrid", "security-key"] } : {}) } as never);
  } catch (e) {
    const name = e instanceof DOMException ? e.name : "";
    if (name === "NotAllowedError" || name === "AbortError") {
      // the browser says the same for a cancel and a timeout: the time tells them apart
      if (Date.now() - started >= PASSKEY_TIMEOUT_MS - 2_000) throw new PasskeyError("timed_out", intent);
      throw new PasskeyError("cancelled", intent);
    }
    if (name === "NotFoundError" || name === "InvalidStateError" || name === "NotSupportedError") throw new PasskeyError("no_passkey", intent);
    throw new PasskeyError("server", intent);
  }
  try {
    const r = await api<{ until?: string }>("POST", "/v1/reauth", { challenge_id: o.challenge_id, credential });
    const until = r?.until ? Date.parse(r.until) : NaN;
    return Number.isFinite(until) ? { until, exact: true } : { until: Date.now() + WINDOW_MS, exact: false };
  } catch (e) {
    // a passkey, but not one of this account's
    if (e instanceof ApiError && e.code === "passkey_unknown") throw new PasskeyError("wrong_account", intent);
    throw new PasskeyError("server", intent);
  }
}

// ---- the gate between withPasskey and the page's dialog ------------------------------------

interface Gate {
  /** shows the dialog; resolves once confirmed, rejects with PasskeyError when given up */
  confirm: (intent: Intent) => Promise<void>;
}
let gate: Gate | null = null;
export const setGate = (g: Gate | null) => {
  gate = g;
};

/** A staff action: on 401 reauth_required, the page's dialog confirms the passkey, then it runs again. */
export async function withPasskey<T>(f: () => Promise<T>, intent: Intent = { action: "approve" }, onAsk?: () => void): Promise<T> {
  try {
    return await f();
  } catch (e) {
    if (!(e instanceof ApiError) || e.code !== "reauth_required") throw e;
    // nothing was done: the page undoes what it showed for the request (an "Approving…") while it asks
    onAsk?.();
    if (gate) await gate.confirm(intent);
    else await confirmPasskey(intent);
    return f();
  }
}

/** The words for what a failure left unchanged. */
export const nothingKey = (a: PasskeyAction) =>
  a === "approve" || a === "approve_batch" ? "passkey.nothing_approved" : a === "reject" ? "passkey.nothing_rejected" : a === "ask" ? "passkey.nothing_asked" : "passkey.nothing_changed";

