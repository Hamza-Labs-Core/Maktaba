// Superseding (story 54.16 §3): once a newer version of a plugin has passed its checks (it waits
// for a person, or is approved), an older version of the same plugin that is still undecided is
// no longer decided: it becomes `superseded`, names the submission that replaced it, and the
// queue shows only the newer one. Every route comes here: a developer's upload and a release's
// both end their checks in settle (web/checks.ts), and the 10-minute Cron Trigger sweeps what
// waits (a backlog from before this rule).
//
// - A broken upload never replaces a version that waits: only one that passed its checks does.
// - Never an approved or published version, never a newer one (semver, not upload order): an
//   older version that arrives late is the one superseded.
// - A flow is decided as a whole, so its members are superseded only together: when every
//   undecided member of the older flow has a newer version past its checks.
// - Nobody is emailed: the newer submission lists what it replaced (its question too, when a
//   reviewer had asked the developer one), and an audit row `review.superseded` names both.
import { inRange } from "../../tools/plugin-sdk/js/src/flow";
import { flushCatalogAuditOutbox } from "./admin";
import { newId } from "./crypto";
import { type Env, iso, now } from "./env";

/** Not decided: what a newer version replaces. */
export const UNDECIDED = ["checking", "in_review", "asked"] as const;
/** Past its checks: what replaces an older version. */
const PASSED = ["in_review", "asked", "approved"] as const;

const list = (xs: readonly string[]) => xs.map((x) => `'${x}'`).join(", ");

/** Whether version a is older than b (semver; a pre-release before its release). */
export const olderThan = (a: string, b: string): boolean => a !== b && inRange(a, `<${b}`);

interface Row {
  id: string;
  plugin: string;
  version: string;
  status: string;
  flow_submission: string | null;
}

/** The newest version of plugin past its checks, if any. */
async function newestPassed(env: Env, plugin: string): Promise<Row | null> {
  const rows = await env.DB_CATALOG.prepare(
    `SELECT id, plugin, version, status, flow_submission FROM submissions WHERE plugin = ? AND status IN (${list(PASSED)})`,
  )
    .bind(plugin)
    .all<Row>();
  let best: Row | null = null;
  for (const r of rows.results) if (!best || olderThan(best.version, r.version)) best = r;
  return best;
}

/** Marks old superseded by newer: one batch, the audit row only when it changed. */
async function mark(env: Env, old: Row, newer: Row, actor: string): Promise<boolean> {
  const at = iso(now());
  const [changed] = await env.DB_CATALOG.batch([
    env.DB_CATALOG.prepare(
      `UPDATE submissions SET status = 'superseded', decision = 'superseded', superseded_by = ?, decided_at = ?
       WHERE id = ? AND status IN (${list(UNDECIDED)})`,
    ).bind(newer.id, at, old.id),
    env.DB_CATALOG.prepare(
      `INSERT INTO catalog_audit_outbox (id, actor, action, target, at, ip_prefix, result)
       SELECT ?, ?, 'review.superseded', ?, ?, '', 'ok' WHERE changes() = 1`,
    ).bind(newId("aud"), actor, `${old.id}:${newer.id}`, at),
    // the version will not be published: its row says so (and it cannot be sent again)
    env.DB_CATALOG.prepare(
      "UPDATE versions SET status = 'withdrawn' WHERE plugin = ? AND version = ? AND status IN ('submitted', 'checking', 'in_review')",
    ).bind(old.plugin, old.version),
  ]);
  return changed!.meta.changes === 1;
}

/**
 * Supersedes every undecided version of plugin older than its newest version past its checks.
 * Answers the ids superseded.
 */
export async function supersede(env: Env, plugin: string, actor = "system", flush = true): Promise<string[]> {
  const newest = await newestPassed(env, plugin);
  if (!newest) return [];
  const waiting = await env.DB_CATALOG.prepare(
    `SELECT id, plugin, version, status, flow_submission FROM submissions WHERE plugin = ? AND status IN (${list(UNDECIDED)}) ORDER BY created`,
  )
    .bind(plugin)
    .all<Row>();
  const done: string[] = [];
  for (const old of waiting.results) {
    if (old.id === newest.id || !olderThan(old.version, newest.version)) continue;
    if (!old.flow_submission) {
      if (await mark(env, old, newest, actor)) done.push(old.id);
      continue;
    }
    // a flow's members: all together, each by its own plugin's newest version past its checks
    const members = await env.DB_CATALOG.prepare(
      `SELECT id, plugin, version, status, flow_submission FROM submissions WHERE flow_submission = ? AND status IN (${list(UNDECIDED)})`,
    )
      .bind(old.flow_submission)
      .all<Row>();
    const pairs: [Row, Row][] = [];
    for (const m of members.results) {
      const n = m.plugin === plugin ? newest : await newestPassed(env, m.plugin);
      if (!n || n.flow_submission === old.flow_submission || !olderThan(m.version, n.version)) break;
      pairs.push([m, n]);
    }
    if (pairs.length !== members.results.length) continue;
    for (const [m, n] of pairs) if (await mark(env, m, n, actor)) done.push(m.id);
  }
  // a batch of approvals flushes once, at its end
  if (done.length && flush) await flushCatalogAuditOutbox(env).catch(() => 0);
  return done;
}

/** The Cron Trigger's sweep: every plugin with an undecided version and a newer one past its checks. */
export async function supersedeWaiting(env: Env): Promise<number> {
  const plugins = await env.DB_CATALOG.prepare(
    `SELECT DISTINCT w.plugin FROM submissions w
     WHERE w.status IN (${list(UNDECIDED)})
       AND EXISTS (SELECT 1 FROM submissions n WHERE n.plugin = w.plugin AND n.id <> w.id AND n.status IN (${list(PASSED)}))
     LIMIT 200`,
  ).all<{ plugin: string }>();
  let n = 0;
  for (const p of plugins.results) n += (await supersede(env, p.plugin)).length;
  return n;
}
