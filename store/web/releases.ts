// Maktaba's own plugins from its release workflow (story 54.45 §2). Every release submits its
// packages, and a workflow holds no passkey, so these routes take a request signed with the
// developer key the Maktaba publisher registered: the key that signs the packages themselves.
// There is no bearer secret, and a signature is good for one request.
//
//   Authorization: MKS-Developer key=<key id>, ts=<Unix seconds>, nonce=<16-64 of A-Za-z0-9_->, sig=<base64>
//   sig = Ed25519("MKS-Developer\n<host>\n<METHOD>\n<path>\n<ts>\n<nonce>\n<hex sha256 of the body>")
//
// Only what a release needs is here: starting a submission of a tv.maktaba.* id, saying its
// uploads are done, and reading where it is. Nothing else of the account can be read or
// changed with the key: not its keys, prefixes, listing, other plugins or factors. Every rule
// of a submission (openSubmission) and every check (checks.ts) applies as to any developer's.
import { audit } from "./auth";
import { type Opened, type Prefix, type Submitter, acceptUploads, firstPartyId, openSubmission, prefixCovers, uploadsOf } from "./developers";
import type { Env } from "./env";
import { sha256hex } from "./crypto";
import { clientIP, json, refuse, str } from "./http";
import { freshNonce, signedBy, signedFields, timely } from "./signed";

const BODY_MAX = 64 << 10;

interface Publisher extends Submitter {
  account: { id: string; display_name: string };
  key: string;
  body: Record<string, unknown>;
}

/**
 * What a release signs (api/tools/fp-submit writes the same; both are held to
 * shared/plugins/testdata/developer-request.json). The store's host is in it: a request to
 * another store (a staging one) is no use here.
 */
export const signedMessage = async (origin: string, method: string, path: string, ts: string, nonce: string, body: Uint8Array): Promise<string> =>
  `MKS-Developer\n${new URL(origin).host}\n${method}\n${path}\n${ts}\n${nonce}\n${await sha256hex(body)}`;

/**
 * The Maktaba publisher a request is signed by. Refused (401) when the signature is missing,
 * bad, old or replayed, or its key is unknown, revoked or suspended; refused (403) when the
 * key is an active one of another developer's.
 */
async function publisher(env: Env, req: Request): Promise<Publisher> {
  const raw = new Uint8Array(await req.arrayBuffer());
  if (raw.length > BODY_MAX) refuse(413, "body_too_large");
  const f = signedFields(req, "MKS-Developer");
  if (!f || f === "invalid" || !f.key) return refuse(401, "developer_signature_invalid");
  if (!timely(f)) refuse(401, "developer_signature_stale");
  const key = await env.DB_CATALOG.prepare(
    "SELECT id, account, public_key FROM developer_keys WHERE id = ? AND revoked_at IS NULL AND suspended_at IS NULL",
  )
    .bind(f.key)
    .first<{ id: string; account: string; public_key: string }>();
  if (!key) return refuse(401, "developer_key_inactive");
  const msg = await signedMessage(env.STORE_ORIGIN, req.method, new URL(req.url).pathname, f.ts, f.nonce, raw);
  if (!(await signedBy(key.public_key, f.sig, msg))) refuse(401, "developer_signature_invalid");
  if (!(await freshNonce(env, `developer:${key.id}`, f))) refuse(401, "developer_signature_replayed");
  const who: Submitter = { env, ipPrefix: clientIP(req).prefix };
  const a = await env.DB_ACCOUNTS.prepare("SELECT id, display_name FROM accounts WHERE id = ? AND status = 'active'")
    .bind(key.account)
    .first<{ id: string; display_name: string }>();
  const prefixes = await env.DB_CATALOG.prepare(
    "SELECT prefix, kind FROM developer_prefixes WHERE account = ? AND kind = 'maktaba' AND verified_at IS NOT NULL AND lapsed_at IS NULL",
  )
    .bind(key.account)
    .all<Prefix>();
  if (!a || prefixes.results.length === 0) {
    await audit(who, key.account, "release.sign_in", key.id, "forbidden");
    return refuse(403, "not_maktaba_publisher");
  }
  let body: Record<string, unknown> = {};
  if (raw.length) {
    try {
      const v: unknown = JSON.parse(new TextDecoder().decode(raw));
      if (v === null || typeof v !== "object" || Array.isArray(v)) refuse(400, "body_not_object");
      body = v as Record<string, unknown>;
    } catch {
      return refuse(400, "body_not_json");
    }
  }
  return { ...who, account: a, key: key.id, body };
}

interface Row {
  id: string;
  plugin: string;
  version: string;
  uploaded_by: string;
  status: string;
  package_key: string;
  source_key: string;
  package_sha256: string;
  package_size: number;
  source_size: number;
  route_reasons: string;
  reasons: string;
}

const COLUMNS =
  "id, plugin, version, uploaded_by, status, package_key, source_key, package_sha256, package_size, source_size, route_reasons, reasons";

/** What a release is told of a submission: where it is, why a person has it, why it was refused. */
const state = (s: Row) => ({
  id: s.id,
  plugin_id: s.plugin,
  version: s.version,
  status: s.status,
  review_reasons: JSON.parse(s.route_reasons || "[]") as string[],
  reasons: JSON.parse(s.reasons || "[]") as string[],
});

/**
 * POST /v1/releases/submissions, the body of POST /v1/submissions. A release that runs again
 * is answered with the submission it made: still uploading, with fresh upload URLs (the source
 * archive's size may be the new one's), else its state and no upload. The same version with
 * another package is 409 version_exists: a version is never replaced. A version the store freed,
 * because its checks failed for the store's own fault, starts again.
 */
export async function startRelease(env: Env, req: Request): Promise<Response> {
  const p = await publisher(env, req);
  const id = str(p.body.plugin_id, "plugin_id", 128);
  if (!firstPartyId(id) || !prefixCovers(id, [{ prefix: "tv.maktaba", kind: "maktaba" }])) {
    await audit(p, p.account.id, "release.submit", id, "forbidden");
    refuse(403, "not_maktaba_plugin");
  }
  if (p.body.flow_submission !== undefined) refuse(400, "field_invalid", { field: "flow_submission" });
  const version = str(p.body.version, "version", 64);
  const made = await env.DB_CATALOG.prepare(`SELECT ${COLUMNS} FROM submissions WHERE plugin = ? AND version = ? ORDER BY created DESC LIMIT 1`)
    .bind(id, version)
    .first<Row>();
  // refused for the store's own fault, its version is free again (the checks' sweep): a new start
  const free =
    (made?.status === "rejected" || made?.status === "withdrawn") &&
    !(await env.DB_CATALOG.prepare("SELECT 1 FROM versions WHERE plugin = ? AND version = ?").bind(id, version).first());
  if (made && !free) {
    if (made.uploaded_by !== p.account.id || made.package_sha256 !== p.body.package_sha256) refuse(409, "version_exists");
    if (made.status !== "uploading") return json(state(made));
    return json({ ...state(made), upload: await uploadsOf(env, made) });
  }
  const r: Opened = await openSubmission(p, p.account, p.body, "release");
  await audit(p, p.account.id, "release.submit", `${id}@${version}:${p.key}`);
  return json({ ...r, plugin_id: id, version, status: "uploading", review_reasons: [], reasons: [] }, 201);
}

/** The publisher's own submission of one of Maktaba's plugins; anything else is not found. */
async function own(p: Publisher, sid: string): Promise<Row> {
  const s = await p.env.DB_CATALOG.prepare(`SELECT ${COLUMNS} FROM submissions WHERE id = ? AND uploaded_by = ?`)
    .bind(sid, p.account.id)
    .first<Row>();
  if (!s || !firstPartyId(s.plugin)) return refuse(404, "not_found");
  return s;
}

/** POST /v1/releases/submissions/{id}/uploaded: the uploads are checked and the checks queued. */
export async function releaseUploaded(env: Env, req: Request, sid: string): Promise<Response> {
  const p = await publisher(env, req);
  const s = await own(p, sid);
  if (s.status !== "uploading") return json(state(s));
  const r = await acceptUploads(p, p.account, sid);
  return json({ ...state(s), ...r });
}

/** GET /v1/releases/submissions/{id}: where it is. */
export async function releaseState(env: Env, req: Request, sid: string): Promise<Response> {
  return json(state(await own(await publisher(env, req), sid)));
}
