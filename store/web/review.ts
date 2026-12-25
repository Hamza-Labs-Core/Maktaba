// Human review (story 54.16 §3, §5) on the store's own admin pages: the queue (first
// submissions before updates, oldest first, flagged ones marked), a submission's evidence,
// and the decisions: approve (countersign `reviewed`), reject (reasons from a fixed list and
// notes), ask the developer (the clock pauses). Every route needs a store reviewer signed in
// with a passkey; every decision a passkey confirmed in the last 5 minutes, and an audit row.
import { type Ctx, audit, developer, reauthed, reauthedPasskey, staff } from "./auth";
import { type Env, iso, now } from "./env";
import { Refusal, body, json, optStr, refuse, str } from "./http";
import { flushCatalogAuditOutbox } from "./admin";
import { sendMail } from "./mail";
import CAPS from "../checks/capabilities.json";
import { type Check, type FlowSummary, type Report, linkedStrings, recordFlow } from "./checks";
import { firstPartyId } from "./developers";
import { flowSVG } from "./flowchart";
import { PublishError, countersign } from "./publish";
import { supersede } from "./supersede";
import { inspect } from "./wasm";

export const REJECT_REASONS = ["misleading", "does_not_work", "asks_too_much", "harmful_outputs", "malware", "policy", "strings"] as const;

/** First response targets (54.16 §5, N12): 5 business days for a new plugin, 2 for an update. */
export const SLA_DAYS = { first: 5, update: 2 };

interface QueueRow {
  id: string;
  plugin: string;
  version: string;
  status: string;
  first_version: number;
  route_reasons: string;
  flags: string;
  checked_at: string | null;
  created: string;
  paused_ms: number;
  uploaded_by: string;
  report_key: string;
}

/** A report's checks counted by result, for the queue's at-a-glance summary. */
export interface ChecksSummary {
  pass: number;
  warn: number;
  block: number;
  pending: number;
  skip: number;
}

async function checksSummary(env: Env, key: string): Promise<ChecksSummary | null> {
  if (!key) return null;
  const obj = await env.PRIVATE.get(key);
  if (!obj) return null;
  const r = JSON.parse(await obj.text()) as { checks?: { result: string }[] } | null;
  const out: ChecksSummary = { pass: 0, warn: 0, block: 0, pending: 0, skip: 0 };
  for (const c of r?.checks ?? []) if (c.result in out) out[c.result as keyof ChecksSummary]++;
  return out;
}

/** Business days between two times (Saturday and Sunday not counted). */
export function businessDays(from: Date, to: Date): number {
  let days = 0;
  const d = new Date(from);
  while (d < to) {
    d.setUTCDate(d.getUTCDate() + 1);
    if (d > to) break;
    const wd = d.getUTCDay();
    if (wd !== 0 && wd !== 6) days++;
  }
  return days;
}

function waited(r: QueueRow, at: Date): number {
  // the SLA clock starts when the report is ready, not at upload, and pauses while the
  // developer is asked (54.16 edge cases)
  const start = new Date(Date.parse(r.checked_at ?? r.created) + r.paused_ms);
  return businessDays(start, at);
}

/** GET /v1/admin/queue: each row with its checks counted by result (`checks`, null when the
 * report is missing), `own` when the caller uploaded it (a reviewer may not approve it), its
 * `developer` ({account, name}) and `first_party` when it is one of Maktaba's own. */
export async function queue(ctx: Ctx): Promise<Response> {
  const a = staff(ctx, "store_reviewer");
  const rows = await ctx.env.DB_CATALOG.prepare(
    "SELECT id, plugin, version, status, first_version, route_reasons, flags, checked_at, created, paused_ms, uploaded_by, report_key FROM submissions WHERE status IN ('in_review', 'asked')",
  ).all<QueueRow>();
  const at = now();
  const summaries = await Promise.all(rows.results.map((r) => checksSummary(ctx.env, r.report_key)));
  // who uploaded each row, as the submission's page names them; and whether the row is one of
  // Maktaba's own: a tv.maktaba id from the account holding the verified Maktaba prefix
  const names = new Map<string, string>();
  const ids = [...new Set(rows.results.map((r) => r.uploaded_by))];
  for (let i = 0; i < ids.length; i += 90) {
    const part = ids.slice(i, i + 90);
    const got = await ctx.env.DB_ACCOUNTS.prepare(`SELECT id, display_name FROM accounts WHERE id IN (${part.map(() => "?").join(", ")})`)
      .bind(...part)
      .all<{ id: string; display_name: string }>();
    for (const g of got.results) names.set(g.id, g.display_name);
  }
  const maktaba = await ctx.env.DB_CATALOG.prepare(
    "SELECT account FROM developer_prefixes WHERE prefix = 'tv.maktaba' AND kind = 'maktaba' AND verified_at IS NOT NULL AND lapsed_at IS NULL",
  ).first<{ account: string }>();
  // what each waiting version replaced (web/supersede.ts)
  const replaced = new Map<string, string[]>();
  const sup = await ctx.env.DB_CATALOG.prepare(
    `SELECT superseded_by, version FROM submissions WHERE status = 'superseded'
       AND superseded_by IN (SELECT id FROM submissions WHERE status IN ('in_review', 'asked'))`,
  ).all<{ superseded_by: string; version: string }>();
  for (const x of sup.results) replaced.set(x.superseded_by, [...(replaced.get(x.superseded_by) ?? []), x.version]);
  const items = rows.results
    .map((r, n) => {
      const days = waited(r, at);
      const sla = r.first_version ? SLA_DAYS.first : SLA_DAYS.update;
      return {
        id: r.id,
        plugin: r.plugin,
        version: r.version,
        status: r.status,
        first_version: !!r.first_version,
        reasons: JSON.parse(r.route_reasons) as string[],
        flags: JSON.parse(r.flags) as string[],
        waiting_since: r.checked_at ?? r.created,
        business_days: days,
        over_sla: days > sla,
        checks: summaries[n] ?? null,
        own: r.uploaded_by === a.id,
        developer: { account: r.uploaded_by, name: names.get(r.uploaded_by) ?? "" },
        first_party: firstPartyId(r.plugin) && maktaba?.account === r.uploaded_by,
        replaced: replaced.get(r.id) ?? [],
      };
    })
    // the asked ones wait for their developer; first submissions before updates; oldest first
    .sort(
      (a, b) =>
        Number(a.status === "asked") - Number(b.status === "asked") ||
        Number(b.first_version) - Number(a.first_version) ||
        a.waiting_since.localeCompare(b.waiting_since),
    );
  return json({ items, sla_days: SLA_DAYS });
}

/** What each capability lets a plugin do, in both languages, for the reviewer (the store's own words). */
function capabilityWords(names: string[]): Record<string, { en: string; ar: string; risk: string }> {
  const list = (CAPS as { capabilities: { name: string; risk: string; words?: { en: string; ar: string } }[] }).capabilities;
  const out: Record<string, { en: string; ar: string; risk: string }> = {};
  for (const n of new Set(names)) {
    const c = list.find((x) => x.name === n.split(":", 1)[0]);
    if (c) out[n] = { en: c.words?.en ?? "", ar: c.words?.ar ?? "", risk: c.risk };
  }
  return out;
}

/** A report from before C6 kept its flagged texts: they are read again from the package, for the reviewer. */
async function withLinkedStrings(env: Env, report: Report | null, packageKey: unknown): Promise<void> {
  const c6 = report?.checks.find((c: Check) => c.id === "C6" && c.code === "strings_link");
  if (!c6 || c6.strings || typeof packageKey !== "string" || !packageKey) return;
  try {
    const obj = await env.PRIVATE.get(packageKey);
    if (obj) c6.strings = linkedStrings((await inspect(new Uint8Array(await obj.arrayBuffer()))).strings);
  } catch {
    // the evidence is the keys alone (the check's detail)
  }
}

/** GET /v1/admin/submissions/{id}: the evidence (manifest, reasons, report, diff, files). */
export async function submission(ctx: Ctx, id: string): Promise<Response> {
  const a = staff(ctx, "store_reviewer");
  const s = await ctx.env.DB_CATALOG.prepare("SELECT * FROM submissions WHERE id = ?")
    .bind(id)
    .first<Record<string, unknown> & { plugin: string; version: string; report_key: string; uploaded_by: string; source_key: string }>();
  if (!s) refuse(404, "not_found");
  const v = await ctx.env.DB_CATALOG.prepare("SELECT notes_en, notes_ar, manifest FROM versions WHERE plugin = ? AND version = ?")
    .bind(s!.plugin, s!.version)
    .first();
  const report = (s!.report_key ? JSON.parse((await (await ctx.env.PRIVATE.get(s!.report_key))?.text()) ?? "null") : null) as Report | null;
  await withLinkedStrings(ctx.env, report, s!.package_key);
  const src = await ctx.env.PRIVATE.head(s!.source_key);
  const dev = await ctx.env.DB_ACCOUNTS.prepare("SELECT display_name FROM accounts WHERE id = ?")
    .bind(s!.uploaded_by)
    .first<{ display_name: string }>();
  await audit(ctx, a.id, "review.open", id);
  // what it replaced (a reviewer's question to the developer stays in view), or what replaced it
  const replacedRows = await ctx.env.DB_CATALOG.prepare(
    "SELECT id, version, question, answer, asked_at, decided_at FROM submissions WHERE superseded_by = ? ORDER BY created",
  )
    .bind(id)
    .all();
  const by = s!.superseded_by
    ? await ctx.env.DB_CATALOG.prepare("SELECT id, version, status FROM submissions WHERE id = ?").bind(s!.superseded_by).first()
    : null;
  const flow = (report as { flow?: FlowSummary } | null)?.flow;
  return json({
    submission: s,
    version: v,
    report,
    // the whole flow, drawn (54.41): this plugin's stages outlined, a refusal's cycle in red
    // (a refused cycle's path is in C12's words, in the report's checks)
    flow_chart: flow ? flowSVG(flow.graph, { title: flow.id, highlight: s!.plugin }) : "",
    developer: dev?.display_name ?? "",
    replaced: replacedRows.results,
    superseded_by: by,
    // each capability in the store's words, so the reviewer reads what it allows, not its key
    capability_words: capabilityWords([...(report?.capabilities.required ?? []), ...(report?.capabilities.optional ?? []), ...(report?.diff?.new_capabilities ?? [])]),
    source: src ? { size: src.size, url: `/v1/admin/submissions/${id}/source` } : null,
  });
}

/** GET /v1/admin/submissions/{id}/source: the source archive, for a reviewer only (never public). */
export async function source(ctx: Ctx, id: string): Promise<Response> {
  const a = staff(ctx, "store_reviewer");
  const s = await ctx.env.DB_CATALOG.prepare("SELECT source_key FROM submissions WHERE id = ?").bind(id).first<{ source_key: string }>();
  const obj = s ? await ctx.env.PRIVATE.get(s.source_key) : null;
  if (!obj) refuse(404, "not_found");
  await audit(ctx, a.id, "review.source", id);
  return new Response(obj!.body, {
    headers: {
      "Content-Type": "application/octet-stream",
      "Content-Disposition": `attachment; filename="${id}-source.tar.zst"`,
      "Cache-Control": "no-store",
    },
  });
}

async function decided(env: Env, s: { plugin: string; version: string; uploaded_by: string }, decision: string): Promise<void> {
  const a = await env.DB_ACCOUNTS.prepare("SELECT email FROM accounts WHERE id = ?").bind(s.uploaded_by).first<{ email: string }>();
  if (a) await sendMail(env, { to: a.email, template: "submission_decided", params: { plugin: s.plugin, version: s.version, decision } });
}

async function reviewable(ctx: Ctx, id: string) {
  const s = await ctx.env.DB_CATALOG.prepare(
    "SELECT id, plugin, version, uploaded_by, status, flow_submission, flow_sha256, report_key FROM submissions WHERE id = ?",
  )
    .bind(id)
    .first<Reviewable>();
  if (!s) refuse(404, "not_found");
  if (s!.status !== "in_review" && s!.status !== "asked") refuse(409, "submission_state", { status: s!.status });
  return s!;
}

interface Reviewable {
  id: string;
  plugin: string;
  version: string;
  uploaded_by: string;
  status: string;
  flow_submission: string | null;
  flow_sha256: string;
  report_key: string;
}

/** A flow is decided as a whole (54.16 §1): the submission and every other member of its
 * flow submission still in review. */
async function flowOf(env: Env, s: Reviewable): Promise<Reviewable[]> {
  if (!s.flow_submission) return [s];
  const rows = await env.DB_CATALOG.prepare(
    "SELECT id, plugin, version, uploaded_by, status, flow_submission, flow_sha256, report_key FROM submissions WHERE flow_submission = ? AND status IN ('in_review', 'asked')",
  )
    .bind(s.flow_submission)
    .all<Reviewable>();
  return rows.results.length ? rows.results : [s];
}

async function flowSummary(env: Env, s: Reviewable): Promise<FlowSummary | undefined> {
  const r = s.report_key
    ? (JSON.parse((await (await env.PRIVATE.get(s.report_key))?.text()) ?? "null") as { flow?: FlowSummary } | null)
    : null;
  return r?.flow;
}

/**
 * One approval: the submission and every member of its flow, countersigned `reviewed`, each with
 * its audit row and the developer's mail. The single route and the batch both come here; neither
 * the catalog nor the audit outbox is written here (the caller does, once).
 */
async function approveOne(ctx: Ctx, a: { id: string }, s: Reviewable, flush: boolean): Promise<{ sha256: string; approved: string[] }> {
  const all = await flowOf(ctx.env, s);
  // A reviewer never approves their own submission. A store admin may (decided 2026-12-22, for
  // an operator who is the store's only staff): the same fresh passkey confirmation as any
  // approval, audited apart as `self_approved` so the audit log shows every such decision.
  const self = s.uploaded_by === a.id || all.some((x) => x.uploaded_by === a.id);
  if (self && !ctx.roles.has("store_admin")) refuse(403, "own_submission");
  for (const x of all) {
    if (firstPartyId(x.plugin)) {
      const held = await ctx.env.DB_CATALOG.prepare(
        "SELECT account FROM developer_prefixes WHERE prefix = 'tv.maktaba' AND kind = 'maktaba' AND verified_at IS NOT NULL AND lapsed_at IS NULL",
      ).first<{ account: string }>();
      if (!held || held.account !== x.uploaded_by) {
        await audit(ctx, a.id, "review.approve", `${x.id}:${x.plugin}@${x.version}`, "publisher_changed");
        refuse(409, "maktaba_publisher_changed");
      }
    }
  }
  let sha256 = "";
  for (const x of all) {
    let out: { sha256: string; size: number };
    try {
      out = await countersign(ctx.env, x.id, "reviewed");
    } catch (e) {
      if (e instanceof PublishError && e.code === "publisher_changed") {
        await audit(ctx, a.id, "review.approve", `${x.id}:${x.plugin}@${x.version}`, "publisher_changed");
        refuse(409, "maktaba_publisher_changed");
      }
      throw e;
    }
    if (x.id === s.id) sha256 = out.sha256;
    await ctx.env.DB_CATALOG.prepare(
      "UPDATE submissions SET status = 'approved', reviewer = ?, decision = 'approved', decided_at = ? WHERE id = ?",
    )
      .bind(a.id, iso(now()), x.id)
      .run();
    await audit(ctx, a.id, "review.approve", `${x.id}:${x.plugin}@${x.version}`, self ? "self_approved" : "ok");
    await decided(ctx.env, x, "approved");
  }
  // an older version still waiting is no longer to be decided
  for (const x of all) await supersede(ctx.env, x.plugin, a.id, flush);
  const flow = await flowSummary(ctx.env, s);
  if (flow) await recordFlow(ctx.env, flow, s.flow_sha256);
  if (s.flow_submission)
    await ctx.env.DB_CATALOG.prepare("UPDATE flow_submissions SET status = 'approved', decided_at = ? WHERE id = ?")
      .bind(iso(now()), s.flow_submission)
      .run();
  return { sha256, approved: all.map((x) => x.id) };
}

const regenerate = (env: Env) => env.CATALOG_WRITER.get(env.CATALOG_WRITER.idFromName("main")).regenerate();

/** POST /v1/admin/submissions/{id}/approve: countersigned `reviewed`, the catalog regenerates. */
export async function approve(ctx: Ctx, id: string): Promise<Response> {
  const a = staff(ctx, "store_reviewer");
  reauthedPasskey(ctx);
  const s = await reviewable(ctx, id);
  const out = await approveOne(ctx, a, s, true);
  const v = await regenerate(ctx.env);
  return json({ status: "approved", sha256: out.sha256, catalog_version: v.catalog, approved: out.approved });
}

/** The most submissions one batch approves. */
export const APPROVE_BATCH_MAX = 100;

export type BatchResult = { id: string; result: "approved" | "refused"; code?: string; approved?: string[] };

/**
 * POST /v1/admin/submissions/approve {ids}: approves many in one request, each as the single route
 * does (one passkey confirmation for all), and one that cannot be approved does not stop the
 * others: each id answers approved or refused, with the refusal's code. One the queue would not
 * offer (a check failed) is refused. An id already approved answers approved, so sending the
 * same batch again is safe. The catalog regenerates once, and the audit outbox is flushed once.
 */
export async function approveBatch(ctx: Ctx): Promise<Response> {
  const a = staff(ctx, "store_reviewer");
  reauthedPasskey(ctx);
  const b = await body(ctx.req);
  if (!Array.isArray(b.ids) || b.ids.length === 0 || b.ids.some((x) => typeof x !== "string" || !/^[\w-]{1,64}$/.test(x)))
    refuse(400, "field_invalid", { field: "ids" });
  const ids = [...new Set(b.ids as string[])];
  if (ids.length > APPROVE_BATCH_MAX) refuse(400, "too_many", { max: APPROVE_BATCH_MAX });
  const results: BatchResult[] = [];
  let approvedAny = false;
  for (const id of ids) {
    try {
      const s = await ctx.env.DB_CATALOG.prepare(
        "SELECT id, plugin, version, uploaded_by, status, flow_submission, flow_sha256, report_key FROM submissions WHERE id = ?",
      )
        .bind(id)
        .first<Reviewable>();
      if (!s) refuse(404, "not_found");
      // already approved: by an earlier request, or as a flow member earlier in this one
      if (s!.status === "approved") {
        results.push({ id, result: "approved", approved: [id] });
        continue;
      }
      if (s!.status !== "in_review" && s!.status !== "asked") refuse(409, "submission_state", { status: s!.status });
      if (((await checksSummary(ctx.env, s!.report_key))?.block ?? 0) > 0) refuse(409, "checks_failed");
      const out = await approveOne(ctx, a, s!, false);
      approvedAny = true;
      results.push({ id, result: "approved", approved: out.approved });
    } catch (e) {
      const code = e instanceof Refusal ? e.code : e instanceof PublishError ? e.code : "internal";
      if (code === "internal") console.error(`approve ${id}`, e);
      results.push({ id, result: "refused", code });
    }
  }
  const n = results.filter((r) => r.result === "approved").length;
  await audit(ctx, a.id, "review.approve_batch", `${n}/${ids.length}`);
  const v = approvedAny ? await regenerate(ctx.env) : null;
  await flushCatalogAuditOutbox(ctx.env).catch(() => 0);
  return json({ status: "done", results, catalog_version: v?.catalog ?? null });
}

/** POST /v1/admin/submissions/{id}/reject {reasons, notes}. */
export async function reject(ctx: Ctx, id: string): Promise<Response> {
  const a = staff(ctx, "store_reviewer");
  reauthedPasskey(ctx);
  const b = await body(ctx.req);
  const reasons = Array.isArray(b.reasons) ? (b.reasons as string[]) : [];
  if (reasons.length === 0 || reasons.some((r) => !(REJECT_REASONS as readonly string[]).includes(r)))
    refuse(400, "reasons_invalid", { allowed: REJECT_REASONS });
  const s = await reviewable(ctx, id);
  if (s.uploaded_by === a.id) refuse(403, "own_submission");
  const notes = optStr(b.notes, "notes", 4000) ?? "";
  const all = await flowOf(ctx.env, s);
  for (const x of all) {
    await ctx.env.DB_CATALOG.batch([
      ctx.env.DB_CATALOG.prepare(
        "UPDATE submissions SET status = 'rejected', reviewer = ?, decision = 'rejected', reasons = ?, notes = ?, decided_at = ? WHERE id = ?",
      ).bind(a.id, JSON.stringify(reasons), notes, iso(now()), x.id),
      ctx.env.DB_CATALOG.prepare("UPDATE versions SET status = 'rejected' WHERE plugin = ? AND version = ?").bind(x.plugin, x.version),
    ]);
    await audit(ctx, a.id, "review.reject", `${x.id}:${reasons.join(",")}`);
    await decided(ctx.env, x, `rejected (${reasons.join(", ")})`);
  }
  if (s.flow_submission)
    await ctx.env.DB_CATALOG.prepare("UPDATE flow_submissions SET status = 'rejected', decided_at = ? WHERE id = ?")
      .bind(iso(now()), s.flow_submission)
      .run();
  return json({ status: "rejected", rejected: all.map((x) => x.id) });
}

/** POST /v1/admin/submissions/{id}/ask {question}: the clock pauses until the developer answers. */
export async function ask(ctx: Ctx, id: string): Promise<Response> {
  const a = staff(ctx, "store_reviewer");
  reauthedPasskey(ctx);
  const b = await body(ctx.req);
  const q = str(b.question, "question", 4000);
  const s = await reviewable(ctx, id);
  await ctx.env.DB_CATALOG.prepare("UPDATE submissions SET status = 'asked', question = ?, asked_at = ?, reviewer = ? WHERE id = ?")
    .bind(q, iso(now()), a.id, id)
    .run();
  await audit(ctx, a.id, "review.ask", id);
  await decided(ctx.env, s, "a question from the reviewer");
  return json({ status: "asked" });
}

/** POST /v1/submissions/{id}/answer {answer}: the developer's answer; back to the queue. */
export async function answer(ctx: Ctx, id: string): Promise<Response> {
  const a = developer(ctx);
  reauthed(ctx);
  const b = await body(ctx.req);
  const s = await ctx.env.DB_CATALOG.prepare("SELECT uploaded_by, status, asked_at FROM submissions WHERE id = ?")
    .bind(id)
    .first<{ uploaded_by: string; status: string; asked_at: string }>();
  if (!s || s.uploaded_by !== a.id) {
    await audit(ctx, a.id, "submission.answer", id, "forbidden");
    refuse(s ? 403 : 404, s ? "forbidden" : "not_found");
  }
  if (s!.status !== "asked") refuse(409, "submission_state", { status: s!.status });
  const paused = now().getTime() - Date.parse(s!.asked_at);
  const done = await ctx.env.DB_CATALOG.prepare("UPDATE submissions SET status = 'in_review', answer = ?, paused_ms = paused_ms + ? WHERE id = ? AND status = 'asked'")
    .bind(str(b.answer, "answer", 4000), paused, id)
    .run();
  // superseded meanwhile (web/supersede.ts)
  if (done.meta.changes !== 1) refuse(409, "submission_state", { status: "superseded" });
  await audit(ctx, a.id, "submission.answer", id);
  return json({ status: "in_review" });
}

/** POST /v1/admin/flagged-words {word}: a word a plugin id is flagged for (squatting). */
export async function flagWord(ctx: Ctx): Promise<Response> {
  const a = staff(ctx, "store_reviewer");
  reauthedPasskey(ctx);
  const w = str((await body(ctx.req)).word, "word", 60).toLowerCase();
  await ctx.env.DB_CATALOG.prepare("INSERT OR IGNORE INTO flagged_words (word, added_by, at) VALUES (?, ?, ?)")
    .bind(w, a.id, iso(now()))
    .run();
  await audit(ctx, a.id, "review.flag_word", w);
  return json({ status: "added" }, 201);
}

/** The daily backlog alert (§5): the store's own email to its admins, no cloud monitoring. */
export async function backlogAlert(env: Env): Promise<number> {
  const rows = await env.DB_CATALOG.prepare(
    "SELECT id, plugin, version, status, first_version, route_reasons, flags, checked_at, created, paused_ms FROM submissions WHERE status = 'in_review'",
  ).all<QueueRow>();
  const at = now();
  const over = rows.results.filter((r) => waited(r, at) > (r.first_version ? SLA_DAYS.first : SLA_DAYS.update));
  if (!over.length) return 0;
  const admins = await env.DB_ACCOUNTS.prepare(
    "SELECT a.email FROM accounts a JOIN roles r ON r.account = a.id WHERE r.role = 'store_admin' AND a.status = 'active'",
  ).all<{ email: string }>();
  const oldest = Math.max(...over.map((r) => waited(r, at)));
  for (const a of admins.results)
    await sendMail(env, {
      to: a.email,
      template: "review_backlog",
      params: { count: String(over.length), age: `${oldest} business days` },
    });
  return over.length;
}
