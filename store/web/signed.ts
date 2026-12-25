// Requests signed with an Ed25519 key instead of carrying a session or a bearer secret (story
// 54.15 §5): a home's (homes.ts, `MKS-Home`) and a Maktaba release's (releases.ts,
// `MKS-Developer`). The header is `<scheme> name=value, …` with ts (Unix seconds), nonce and
// sig (base64) among its fields; a request is good for ±5 minutes and each nonce once.
import { type Env, now } from "./env";
import { fromB64 } from "../signing/sig";

export const SKEW = 5 * 60_000;

export interface SignedFields {
  [name: string]: string | undefined;
  ts: string;
  nonce: string;
  sig: string;
}

/** The fields of `Authorization: <scheme> …`: null when it is another scheme, "invalid" when badly formed. */
export function signedFields(req: Request, scheme: string): SignedFields | "invalid" | null {
  const h = req.headers.get("Authorization");
  if (!h || !h.startsWith(`${scheme} `)) return null;
  const f: Record<string, string> = {};
  for (const p of h.slice(scheme.length + 1).split(",")) {
    // split at the first "=" only: base64 values end in "="
    const t = p.trim();
    const i = t.indexOf("=");
    if (i > 0) f[t.slice(0, i)] = t.slice(i + 1);
  }
  const { ts, nonce, sig } = f;
  if (!ts || !nonce || !sig || !/^\d+$/.test(ts) || !/^[A-Za-z0-9_-]{16,64}$/.test(nonce)) return "invalid";
  return { ...f, ts, nonce, sig };
}

/** Whether the request's time is within 5 minutes of the store's. */
export const timely = (f: SignedFields): boolean => Math.abs(now().getTime() - Number(f.ts) * 1000) <= SKEW;

/** Whether sig is publicKey's (base64, raw) over message. */
export async function signedBy(publicKey: string, sig: string, message: string): Promise<boolean> {
  try {
    const key = await crypto.subtle.importKey("raw", fromB64(publicKey) as BufferSource, { name: "Ed25519" }, false, ["verify"]);
    return await crypto.subtle.verify({ name: "Ed25519" }, key, fromB64(sig) as BufferSource, new TextEncoder().encode(message) as BufferSource);
  } catch {
    return false;
  }
}

/** Takes the nonce of a verified request: false when it was used before. */
export function freshNonce(env: Env, who: string, f: SignedFields): Promise<boolean> {
  return env.IP_BUCKET.get(env.IP_BUCKET.idFromName(who)).nonce(f.nonce, 2 * SKEW, now().getTime());
}
