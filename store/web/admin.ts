// Store admin (story 54.15 §4, §7) on the store's own host: roles, the one-time bootstrap of
// the first store admin, suspensions, the 7-day hold on an MFA reset, revocations and the
// batch re-sign of a key rotation. Every route checks the role and a passkey on the server
// and needs a passkey confirmed in the last 5 minutes; every action writes an audit row.
import { type Ctx, audit, endSessions, reauthed, reauthedPasskey, staff, verified } from "./auth";
import { newId, sha256hex } from "./crypto";
import { type Env, iso, now } from "./env";
import { body, json, optStr, refuse, str } from "./http";
import { sendMail } from "./mail";

const HOLD_MS = 7 * 24 * 3600_000;
const ROLES = ["developer", "store_reviewer", "store_admin"] as const;
const ACTIONS = ["disable", "warn", "delist"] as const;

/** POST /v1/admin/bootstrap {token}: the first store admin, once (the owner's Worker secret). */
export async function bootstrap(ctx: Ctx): Promise<Response> {
  const a = verified(ctx);
  reauthed(ctx);
  if (ctx.factors.passkey === 0 || ctx.session!.mfa_kind !== "passkey") refuse(403, "passkey_required");
  const b = await body(ctx.req);
  const t = str(b.token, "token", 200);
  const want = ctx.env.BOOTSTRAP_ADMIN_TOKEN;
  if (!want || want.length < 32) refuse(404, "not_found");
  const h = await sha256hex(t);
  if (h !== (await sha256hex(want!))) {
    await audit(ctx, a.id, "admin.bootstrap", a.id, "bad_token");
    refuse(403, "forbidden");
  }
  const used = await ctx.env.DB_ACCOUNTS.prepare("INSERT OR IGNORE INTO bootstrap_used (token_hash, account, at) VALUES (?, ?, ?)")
    .bind(h, a.id, iso(now()))
    .run();
  if (used.meta.changes !== 1) refuse(410, "bootstrap_used");
  await ctx.env.DB_ACCOUNTS.prepare("INSERT OR IGNORE INTO roles (account, role, granted_by, at) VALUES (?, 'store_admin', 'bootstrap', ?)")
    .bind(a.id, iso(now()))
    .run();
  await audit(ctx, a.id, "admin.bootstrap", a.id);
  return json({ status: "store_admin" });
}

function admin(ctx: Ctx) {
  const a = staff(ctx, "store_admin");
  reauthedPasskey(ctx);
  return a;
}

/** POST /v1/admin/roles {account, role} and DELETE /v1/admin/roles/{account}/{role}. */
export async function grantRole(ctx: Ctx): Promise<Response> {
  const a = admin(ctx);
  const b = await body(ctx.req);
  const target = str(b.account, "account", 64);
  const role = str(b.role, "role", 32) as (typeof ROLES)[number];
  if (!ROLES.includes(role)) refuse(400, "role_invalid");
  const exists = await ctx.env.DB_ACCOUNTS.prepare("SELECT 1 FROM accounts WHERE id = ? AND status = 'active'").bind(target).first();
  if (!exists) refuse(404, "not_found");
  await ctx.env.DB_ACCOUNTS.prepare("INSERT OR IGNORE INTO roles (account, role, granted_by, at) VALUES (?, ?, ?, ?)")
    .bind(target, role, a.id, iso(now()))
    .run();
  await audit(ctx, a.id, "role.grant", `${target}:${role}`);
  return json({ status: "granted" });
}

interface OutboxRow {
  id: string;
  actor: string;
  action: string;
  target: string;
  at: string;
  ip_prefix: string;
  result: string;
}

/**
 * Delivers pending catalog_audit_outbox rows into DB_ACCOUNTS.audit idempotently (keyed by
 * event_id) and removes each row from DB_CATALOG once recorded. Throws if DB_ACCOUNTS is
 * unavailable so the outbox row remains durable for retry.
 */
export async function flushCatalogAuditOutbox(env: Env): Promise<number> {
  const pending = await env.DB_CATALOG.prepare(
    "SELECT id, actor, action, target, at, ip_prefix, result FROM catalog_audit_outbox ORDER BY at, id LIMIT 100",
  ).all<OutboxRow>();
  let delivered = 0;
  for (const row of pending.results) {
    try {
      await env.DB_ACCOUNTS.prepare(
        "INSERT OR IGNORE INTO audit (actor, action, target, at, ip_prefix, result, event_id) VALUES (?, ?, ?, ?, ?, ?, ?)",
      )
        .bind(row.actor, row.action, row.target, row.at, row.ip_prefix, row.result, row.id)
        .run();
    } catch (e) {
      console.error(
        JSON.stringify({ event: "audit_failed", id: row.id, actor: row.actor, action: row.action, target: row.target, error: String(e) }),
      );
      throw e;
    }
    await env.DB_CATALOG.prepare("DELETE FROM catalog_audit_outbox WHERE id = ?").bind(row.id).run();
    delivered += 1;
  }
  return delivered;
}

/**
 * POST /v1/admin/maktaba-publisher {account} (story 54.45 §2): the store's one publisher
 * account for Maktaba, marked verified. Its prefix (tv.maktaba, kind 'maktaba') is the only one
 * that covers Maktaba's own plugin ids (developers.prefixCovers); it is never claimed, only set
 * here, and only one account holds it. The account must be an active developer.
 */
export async function setMaktabaPublisher(ctx: Ctx): Promise<Response> {
  const a = admin(ctx);
  const b = await body(ctx.req);
  const target = str(b.account, "account", 64);
  const dev = await ctx.env.DB_CATALOG.prepare("SELECT 1 FROM developers WHERE account = ? AND status = 'active'").bind(target).first();
  if (!dev) refuse(404, "not_found");
  const at = iso(now());
  const [ins] = await ctx.env.DB_CATALOG.batch([
    ctx.env.DB_CATALOG.prepare(
      `INSERT OR IGNORE INTO developer_prefixes (prefix, account, kind, verified_at)
       SELECT 'tv.maktaba', ?, 'maktaba', ?
       WHERE EXISTS (SELECT 1 FROM developers WHERE account = ? AND status = 'active')`,
    ).bind(target, at, target),
    ctx.env.DB_CATALOG.prepare(
      `INSERT INTO catalog_audit_outbox (id, actor, action, target, at, ip_prefix, result)
       SELECT ?, ?, 'maktaba_publisher.set', ?, ?, ?, 'ok'
       WHERE changes() = 1`,
    ).bind(newId("aud"), a.id, target, at, ctx.ipPrefix),
  ]);
  if (ins!.meta.changes === 1) {
    await flushCatalogAuditOutbox(ctx.env);
    return json({ status: "set", account: target, prefix: "tv.maktaba" });
  }
  const active = await ctx.env.DB_CATALOG.prepare("SELECT 1 FROM developers WHERE account = ? AND status = 'active'").bind(target).first();
  if (!active) refuse(404, "not_found");
  const held = await ctx.env.DB_CATALOG.prepare("SELECT account FROM developer_prefixes WHERE prefix = 'tv.maktaba'").first<{
    account: string;
  }>();
  if (!held || held.account !== target) refuse(409, "maktaba_publisher_taken");
  await flushCatalogAuditOutbox(ctx.env);
  return json({ status: "set", account: target, prefix: "tv.maktaba" });
}

/**
 * POST /v1/admin/maktaba-publisher/move {account, reason?}: atomically re-points tv.maktaba,
 * updates non-community tv.maktaba.* plugin rows, and enqueues an idempotent audit outbox row
 * in a single D1 transaction before flushing the audit to DB_ACCOUNTS. Passkey-confirmed and
 * audited, for recovery if the current publisher account is lost or compromised.
 */
export async function moveMaktabaPublisher(ctx: Ctx): Promise<Response> {
  const a = admin(ctx);
  const b = await body(ctx.req);
  const target = str(b.account, "account", 64);
  const reason = optStr(b.reason, "reason", 200);
  const dev = await ctx.env.DB_CATALOG.prepare("SELECT 1 FROM developers WHERE account = ? AND status = 'active'").bind(target).first();
  if (!dev) refuse(404, "not_found");
  const held = await ctx.env.DB_CATALOG.prepare(
    "SELECT account FROM developer_prefixes WHERE prefix = 'tv.maktaba' AND kind = 'maktaba'",
  ).first<{ account: string }>();
  if (!held) refuse(404, "not_found");
  const prev = held!.account;
  const auditTarget = `${prev}->${target}${reason ? `:${reason}` : ""}`;
  const at = iso(now());
  if (prev === target) {
    await ctx.env.DB_CATALOG.batch([
      ctx.env.DB_CATALOG.prepare(
        `UPDATE plugins SET developer = ?
         WHERE id LIKE 'tv.maktaba.%' AND id NOT LIKE 'tv.maktaba.community.%'
           AND developer <> ?
           AND EXISTS (SELECT 1 FROM developer_prefixes WHERE prefix = 'tv.maktaba' AND kind = 'maktaba' AND account = ?)
           AND EXISTS (SELECT 1 FROM developers WHERE account = ? AND status = 'active')`,
      ).bind(target, target, target, target),
      ctx.env.DB_CATALOG.prepare(
        `INSERT INTO catalog_audit_outbox (id, actor, action, target, at, ip_prefix, result)
         SELECT ?, ?, 'maktaba_publisher.move', ?, ?, ?, 'ok'
         WHERE changes() > 0`,
      ).bind(newId("aud"), a.id, auditTarget, at, ctx.ipPrefix),
    ]);
    await flushCatalogAuditOutbox(ctx.env);
    return json({ status: "moved", previous: prev, account: target, prefix: "tv.maktaba" });
  }
  const [upd] = await ctx.env.DB_CATALOG.batch([
    ctx.env.DB_CATALOG.prepare(
      `UPDATE developer_prefixes SET account = ?, verified_at = ?
       WHERE prefix = 'tv.maktaba' AND kind = 'maktaba' AND account = ?
         AND EXISTS (SELECT 1 FROM developers WHERE account = ? AND status = 'active')`,
    ).bind(target, at, prev, target),
    ctx.env.DB_CATALOG.prepare(
      `INSERT INTO catalog_audit_outbox (id, actor, action, target, at, ip_prefix, result)
       SELECT ?, ?, 'maktaba_publisher.move', ?, ?, ?, 'ok'
       WHERE changes() = 1`,
    ).bind(newId("aud"), a.id, auditTarget, at, ctx.ipPrefix),
    ctx.env.DB_CATALOG.prepare(
      `UPDATE plugins SET developer = ?
       WHERE id LIKE 'tv.maktaba.%' AND id NOT LIKE 'tv.maktaba.community.%'
         AND developer <> ?
         AND EXISTS (SELECT 1 FROM developer_prefixes WHERE prefix = 'tv.maktaba' AND kind = 'maktaba' AND account = ?)
         AND EXISTS (SELECT 1 FROM developers WHERE account = ? AND status = 'active')`,
    ).bind(target, target, target, target),
  ]);
  if (upd!.meta.changes !== 1) {
    const stillActive = await ctx.env.DB_CATALOG.prepare("SELECT 1 FROM developers WHERE account = ? AND status = 'active'")
      .bind(target)
      .first();
    if (!stillActive) refuse(404, "not_found");
    refuse(409, "maktaba_publisher_taken");
  }
  await flushCatalogAuditOutbox(ctx.env);
  return json({ status: "moved", previous: prev, account: target, prefix: "tv.maktaba" });
}

export async function revokeRole(ctx: Ctx, target: string, role: string): Promise<Response> {
  const a = admin(ctx);
  if (target === a.id && role === "store_admin") refuse(409, "last_admin_guard");
  await ctx.env.DB_ACCOUNTS.prepare("DELETE FROM roles WHERE account = ? AND role = ?").bind(target, role).run();
  await endSessions(ctx.env, target);
  await audit(ctx, a.id, "role.revoke", `${target}:${role}`);
  return json({ status: "revoked" });
}

/** POST /v1/admin/accounts/{id}/suspend {reason}: signed out, keys suspended, plugins stay. */
export async function suspend(ctx: Ctx, target: string): Promise<Response> {
  const a = admin(ctx);
  const b = await body(ctx.req);
  const at = iso(now());
  await ctx.env.DB_ACCOUNTS.prepare("UPDATE accounts SET status = 'suspended' WHERE id = ? AND status = 'active'").bind(target).run();
  await endSessions(ctx.env, target);
  await ctx.env.DB_CATALOG.batch([
    ctx.env.DB_CATALOG.prepare("UPDATE developers SET status = 'suspended' WHERE account = ?").bind(target),
    ctx.env.DB_CATALOG.prepare("UPDATE developer_keys SET suspended_at = COALESCE(suspended_at, ?) WHERE account = ?").bind(at, target),
  ]);
  await audit(ctx, a.id, "account.suspend", `${target}:${optStr(b.reason, "reason", 200) ?? ""}`);
  return json({ status: "suspended" });
}

/** POST /v1/admin/accounts/{id}/mfa-reset: starts the 7-day hold, emailing the account. */
export async function startMfaReset(ctx: Ctx, target: string): Promise<Response> {
  const a = admin(ctx);
  const acc = await ctx.env.DB_ACCOUNTS.prepare("SELECT email FROM accounts WHERE id = ? AND status = 'active'")
    .bind(target)
    .first<{ email: string }>();
  if (!acc) refuse(404, "not_found");
  const at = now();
  const done = new Date(at.getTime() + HOLD_MS);
  await ctx.env.DB_ACCOUNTS.prepare(
    "INSERT INTO mfa_resets (account, requested_by, requested_at, completes_at) VALUES (?, ?, ?, ?) ON CONFLICT (account) DO UPDATE SET requested_by = excluded.requested_by, requested_at = excluded.requested_at, completes_at = excluded.completes_at, done_at = NULL, cancelled_at = NULL",
  )
    .bind(target, a.id, iso(at), iso(done))
    .run();
  await sendMail(ctx.env, { to: acc!.email, template: "mfa_reset_started", params: { date: iso(done) } });
  await audit(ctx, a.id, "mfa.reset_start", target);
  return json({ status: "held", completes_at: iso(done) }, 202);
}

/** DELETE /v1/admin/accounts/{id}/mfa-reset: cancels a hold. */
export async function cancelMfaReset(ctx: Ctx, target: string): Promise<Response> {
  const a = admin(ctx);
  await ctx.env.DB_ACCOUNTS.prepare("UPDATE mfa_resets SET cancelled_at = ? WHERE account = ? AND done_at IS NULL")
    .bind(iso(now()), target)
    .run();
  await audit(ctx, a.id, "mfa.reset_cancel", target);
  return json({ status: "cancelled" });
}

/** The 6-hourly cron: resets whose hold is over; the account's keys stay suspended until a new factor. */
export async function finishMfaResets(env: Env): Promise<number> {
  const due = await env.DB_ACCOUNTS.prepare(
    "SELECT account FROM mfa_resets WHERE done_at IS NULL AND cancelled_at IS NULL AND completes_at <= ?",
  )
    .bind(iso(now()))
    .all<{ account: string }>();
  for (const r of due.results) {
    const at = iso(now());
    await env.DB_ACCOUNTS.batch([
      env.DB_ACCOUNTS.prepare("DELETE FROM account_mfa WHERE account = ?").bind(r.account),
      env.DB_ACCOUNTS.prepare("DELETE FROM recovery_codes WHERE account = ?").bind(r.account),
      env.DB_ACCOUNTS.prepare("DELETE FROM sessions WHERE account = ?").bind(r.account),
      env.DB_ACCOUNTS.prepare("UPDATE mfa_resets SET done_at = ? WHERE account = ?").bind(at, r.account),
    ]);
    // a stolen inbox alone cannot publish: the keys wait for a new factor
    await env.DB_CATALOG.prepare(
      "UPDATE developer_keys SET suspended_at = COALESCE(suspended_at, ?) WHERE account = ? AND revoked_at IS NULL",
    )
      .bind(at, r.account)
      .run();
    const acc = await env.DB_ACCOUNTS.prepare("SELECT email FROM accounts WHERE id = ?").bind(r.account).first<{ email: string }>();
    if (acc) await sendMail(env, { to: acc.email, template: "mfa_reset_done", params: {} });
    await env.DB_ACCOUNTS.prepare("INSERT INTO audit (actor, action, target, at, result) VALUES ('system', 'mfa.reset_done', ?, ?, 'ok')")
      .bind(r.account, at)
      .run();
  }
  return due.results.length;
}

/** POST /v1/admin/revocations {plugin_id, versions, developer_key_id?, action, reason_code}. */
export async function addRevocation(ctx: Ctx): Promise<Response> {
  const a = admin(ctx);
  const b = await body(ctx.req);
  const action = str(b.action, "action", 10) as (typeof ACTIONS)[number];
  if (!ACTIONS.includes(action)) refuse(400, "action_invalid");
  const plugin = str(b.plugin_id, "plugin_id", 128);
  const versions = str(b.versions, "versions", 100);
  const reason = str(b.reason_code, "reason_code", 40);
  if (!/^[a-z_]+$/.test(reason)) refuse(400, "field_invalid", { field: "reason_code" });
  const key = optStr(b.developer_key_id, "developer_key_id", 64) ?? "";
  const r = await ctx.env.DB_CATALOG.prepare(
    "INSERT INTO revocations (plugin_id, versions, developer_key_id, action, reason_code, issued, issued_by) VALUES (?, ?, ?, ?, ?, ?, ?) RETURNING id",
  )
    .bind(plugin, versions, key, action, reason, iso(now()), a.id)
    .first<{ id: number }>();
  if (action === "delist")
    await ctx.env.DB_CATALOG.prepare("UPDATE plugins SET status = 'delisted' WHERE id = ? AND status = 'listed'").bind(plugin).run();
  if (key)
    await ctx.env.DB_CATALOG.prepare("UPDATE developer_keys SET revoked_at = COALESCE(revoked_at, ?) WHERE id = ?")
      .bind(iso(now()), key)
      .run();
  const v = await ctx.env.CATALOG_WRITER.get(ctx.env.CATALOG_WRITER.idFromName("main")).regenerate();
  await audit(ctx, a.id, "revocation.add", `${r!.id}:${plugin}:${action}`);
  return json({ id: r!.id, revoked_version: v.revoked }, 201);
}

/** DELETE /v1/admin/revocations/{id}: lifted (a home keeps the plugin held; its admin may start it). */
export async function liftRevocation(ctx: Ctx, id: string): Promise<Response> {
  const a = admin(ctx);
  const r = await ctx.env.DB_CATALOG.prepare("UPDATE revocations SET lifted_at = ? WHERE id = ? AND lifted_at IS NULL")
    .bind(iso(now()), Number(id))
    .run();
  if (r.meta.changes !== 1) refuse(404, "not_found");
  const v = await ctx.env.CATALOG_WRITER.get(ctx.env.CATALOG_WRITER.idFromName("main")).regenerate();
  await audit(ctx, a.id, "revocation.lift", id);
  return json({ status: "lifted", revoked_version: v.revoked });
}

/** POST /v1/admin/resign: the batch job of a key rotation (54.14 §5), queued in pages. */
export async function resignAll(ctx: Ctx): Promise<Response> {
  const a = admin(ctx);
  await ctx.env.Q_CATALOG.send({ kind: "resign", after: "" });
  await audit(ctx, a.id, "store.resign", "");
  return json({ status: "queued" }, 202);
}

/** GET /v1/admin/audit?before=<id>: the newest audit rows. */
export async function auditLog(ctx: Ctx): Promise<Response> {
  staff(ctx, "store_admin");
  const before = Number(ctx.url.searchParams.get("before") ?? Number.MAX_SAFE_INTEGER);
  const r = await ctx.env.DB_ACCOUNTS.prepare("SELECT * FROM audit WHERE id < ? ORDER BY id DESC LIMIT 200").bind(before).all();
  return json({ rows: r.results });
}

/**
 * GET /v1/admin/accounts?q=<email, name or id>: up to 50 accounts for the admin pages' forms,
 * with their roles and any MFA reset on hold. A store admin only; each search is audited
 * (it reads people's email addresses).
 */
export async function listAccounts(ctx: Ctx): Promise<Response> {
  const a = staff(ctx, "store_admin");
  const q = (ctx.url.searchParams.get("q") ?? "").trim().toLowerCase().slice(0, 120);
  if (q.length < 2) refuse(400, "field_invalid", { field: "q" });
  const like = `%${q.replace(/[\\%_]/g, (c) => `\\${c}`)}%`;
  const rows = await ctx.env.DB_ACCOUNTS.prepare(
    `SELECT a.id, a.email, a.display_name, a.status, a.created,
            (SELECT group_concat(r.role) FROM roles r WHERE r.account = a.id) AS roles,
            (SELECT m.completes_at FROM mfa_resets m WHERE m.account = a.id AND m.done_at IS NULL AND m.cancelled_at IS NULL) AS mfa_reset_until
       FROM accounts a
      WHERE a.status <> 'deleted' AND (a.id = ? OR lower(a.email) LIKE ? ESCAPE '\\' OR lower(a.display_name) LIKE ? ESCAPE '\\')
      ORDER BY a.created DESC LIMIT 50`,
  )
    .bind(q, like, like)
    .all<{ id: string; email: string; display_name: string; status: string; created: string; roles: string | null; mfa_reset_until: string | null }>();
  await audit(ctx, a.id, "account.search", q);
  return json({
    accounts: rows.results.map((r) => ({ ...r, roles: r.roles ? r.roles.split(",").sort() : [] })),
  });
}

/** GET /v1/admin/revocations: the revocations in force, then the 50 lifted most recently. */
export async function listRevocations(ctx: Ctx): Promise<Response> {
  staff(ctx, "store_admin");
  const cols = "id, plugin_id, versions, developer_key_id, action, reason_code, issued, issued_by, lifted_at";
  const active = await ctx.env.DB_CATALOG.prepare(`SELECT ${cols} FROM revocations WHERE lifted_at IS NULL ORDER BY id DESC LIMIT 500`).all();
  const lifted = await ctx.env.DB_CATALOG.prepare(
    `SELECT ${cols} FROM revocations WHERE lifted_at IS NOT NULL ORDER BY lifted_at DESC LIMIT 50`,
  ).all();
  return json({ active: active.results, lifted: lifted.results });
}

/** GET /v1/admin/maktaba-publisher: the account that holds tv.maktaba (null when none does). */
export async function maktabaPublisher(ctx: Ctx): Promise<Response> {
  staff(ctx, "store_admin");
  const held = await ctx.env.DB_CATALOG.prepare(
    "SELECT account, verified_at, lapsed_at FROM developer_prefixes WHERE prefix = 'tv.maktaba' AND kind = 'maktaba'",
  ).first<{ account: string; verified_at: string | null; lapsed_at: string | null }>();
  if (!held) return json({ publisher: null });
  const acc = await ctx.env.DB_ACCOUNTS.prepare("SELECT email, display_name, status FROM accounts WHERE id = ?")
    .bind(held.account)
    .first<{ email: string; display_name: string; status: string }>();
  const n = await ctx.env.DB_CATALOG.prepare(
    "SELECT count(*) AS n FROM plugins WHERE id LIKE 'tv.maktaba.%' AND id NOT LIKE 'tv.maktaba.community.%' AND developer = ?",
  )
    .bind(held.account)
    .first<{ n: number }>();
  return json({ publisher: { ...held, ...(acc ?? {}), plugins: n?.n ?? 0 } });
}
