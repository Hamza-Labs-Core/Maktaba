// The review pages (story 54.16 §3) at plugins.maktaba.tv/admin: the queue, with the decision
// on each row and several approved at once, and a submission's evidence beside a decision panel
// that stays in view. Every decision asks for a passkey confirmed in the last 5 minutes (the
// server checks; the page asks when told, once for a whole selection).
import { useEffect, useMemo, useState } from "react";
import { ApiError, api } from "../api";
import { PasskeyError } from "./passkey-core";
import {
  Empty,
  FilterBar,
  Loading,
  LoadError,
  Ltr,
  Outcome,
  Pick,
  SectionHead,
  SortTh,
  When,
  matches,
  useAdmin,
  useLoad,
  useQueryState,
  type QueryAllowed,
  withPasskey,
} from "./kit";

import { REASONS as GUIDE_REASONS, codeGuide, whyItems } from "./guide";
import { WhatToCheck, WhyPill, checkName } from "./GuideUI";

export { REVIEW_WORDS } from "./words";

export const REASONS = ["misleading", "does_not_work", "asks_too_much", "harmful_outputs", "malware", "policy", "strings"];

export interface ChecksSummary {
  pass: number;
  warn: number;
  block: number;
  pending: number;
  skip: number;
}

export interface QueueItem {
  id: string;
  plugin: string;
  version: string;
  status: string;
  first_version: boolean;
  reasons: string[];
  flags: string[];
  business_days: number;
  over_sla: boolean;
  checks?: ChecksSummary | null;
  own?: boolean;
  waiting_since?: string;
  developer?: { account: string; name: string };
  first_party?: boolean;
  /** the versions this one replaced (web/supersede.ts) */
  replaced?: string[];
  /** older versions of the same plugin still waiting, newest first (groupQueue) */
  older?: QueueItem[];
}

/** Semver order: below 0 when a is older than b (a pre-release before its release). */
export function compareVersions(a: string, b: string): number {
  const split = (v: string) => {
    const [core = "", pre = ""] = v.split("+")[0]!.split(/-(.*)/s);
    return { core: core.split(".").map((x) => Number(x) || 0), pre };
  };
  const x = split(a);
  const y = split(b);
  for (let i = 0; i < Math.max(x.core.length, y.core.length); i++) {
    const d = (x.core[i] ?? 0) - (y.core[i] ?? 0);
    if (d) return d;
  }
  if (x.pre === y.pre) return 0;
  if (!x.pre) return 1;
  if (!y.pre) return -1;
  return x.pre.localeCompare(y.pre, undefined, { numeric: true });
}

/**
 * One row per plugin: its newest waiting version, with the older ones that still wait (a flow's,
 * which are replaced only with the rest of their flow) under it. The store replaces the others.
 */
export function groupQueue(items: QueueItem[]): QueueItem[] {
  const by = new Map<string, QueueItem[]>();
  for (const i of items) by.set(i.plugin, [...(by.get(i.plugin) ?? []), i]);
  const out: QueueItem[] = [];
  for (const i of items) {
    const all = by.get(i.plugin)!;
    const sorted = [...all].sort((a, b) => compareVersions(b.version, a.version));
    if (sorted[0] !== i) continue;
    out.push(sorted.length > 1 ? { ...i, older: sorted.slice(1) } : i);
  }
  return out;
}

export const QUEUE_DEFAULTS = {
  q: "",
  author: "all",
  kind: "all",
  checks: "all",
  status: "all",
  late: "",
  sort: "oldest",
};
export type QueueQuery = typeof QUEUE_DEFAULTS;

export const QUEUE_SORTS = ["oldest", "newest", "id", "developer", "waiting", "checks"] as const;
export type QueueSort = (typeof QUEUE_SORTS)[number];

/** The values each queue filter takes from the URL; anything else is its default. */
export const QUEUE_ALLOWED: QueryAllowed<QueueQuery> = {
  author: ["all", "maktaba", "other"],
  kind: ["all", "first", "update"],
  checks: ["all", "ready", "failed", "flagged", "pending"],
  status: ["all", "review", "asked"],
  late: ["", "1"],
  sort: QUEUE_SORTS,
};

/** The developer's name as the queue shows it: Maktaba for Maktaba's own. */
export const devName = (i: QueueItem, maktaba: string) => (i.first_party ? maktaba : (i.developer?.name ?? ""));

/** The rows a queue's filters keep, in its sort's order. */
export function filterQueue(items: QueueItem[], f: QueueQuery, maktaba = "Maktaba"): QueueItem[] {
  const keep = items.filter((i) => {
    const c = i.checks;
    if (f.q && !matches(`${i.plugin} ${i.version} ${devName(i, maktaba)}`, f.q)) return false;
    if (f.author === "maktaba" && !i.first_party) return false;
    if (f.author === "other" && i.first_party) return false;
    if (f.kind === "first" && !i.first_version) return false;
    if (f.kind === "update" && i.first_version) return false;
    if (f.checks === "ready" && (!c || c.block > 0)) return false;
    if (f.checks === "failed" && !(c && c.block > 0)) return false;
    if (f.checks === "flagged" && !(c && c.warn > 0)) return false;
    if (f.checks === "pending" && !(c && c.pending > 0)) return false;
    if (f.status === "review" && i.status !== "in_review") return false;
    if (f.status === "asked" && i.status !== "asked") return false;
    if (f.late && !i.over_sla) return false;
    return true;
  });
  const since = (i: QueueItem) => i.waiting_since ?? "";
  const cmp: Record<QueueSort, (a: QueueItem, b: QueueItem) => number> = {
    oldest: (a, b) => since(a).localeCompare(since(b)),
    newest: (a, b) => since(b).localeCompare(since(a)),
    id: (a, b) => a.plugin.localeCompare(b.plugin) || a.version.localeCompare(b.version, undefined, { numeric: true }),
    developer: (a, b) => devName(a, maktaba).localeCompare(devName(b, maktaba)) || a.plugin.localeCompare(b.plugin),
    waiting: (a, b) => b.business_days - a.business_days || since(a).localeCompare(since(b)),
    checks: (a, b) =>
      (b.checks?.block ?? 0) - (a.checks?.block ?? 0) ||
      (b.checks?.warn ?? 0) - (a.checks?.warn ?? 0) ||
      (b.checks?.pending ?? 0) - (a.checks?.pending ?? 0) ||
      since(a).localeCompare(since(b)),
  };
  // the server's order (first versions first, then the oldest) breaks every tie
  const at = new Map(items.map((i, n) => [i.id, n]));
  // only a sort of the list, never a property every object has (a URL may say ?sort=constructor)
  const sort: QueueSort = (QUEUE_SORTS as readonly string[]).includes(f.sort) ? (f.sort as QueueSort) : "oldest";
  const by = cmp[sort];
  return keep.sort((a, b) => by(a, b) || at.get(a.id)! - at.get(b.id)!);
}

/** One id's result in POST /v1/admin/submissions/approve (web/review.ts approveBatch). */
export type BatchResult = { id: string; result: "approved" | "refused"; code?: string; approved?: string[] };

type RowState = { state: "working" } | { state: "approved"; flow?: boolean } | { state: "error"; text: string };

/** Why a row cannot be approved from the queue, or "" when it can. */
export function rowGuard(i: QueueItem, isAdmin: boolean): "" | "blocked" | "own" {
  if ((i.checks?.block ?? 0) > 0) return "blocked";
  if (i.own && !isAdmin) return "own";
  return "";
}

/** What a flagged or a not-run result means: the badge's tooltip and its description. */
const RESULT_HINTS: Record<string, string> = { warn: "review.flagged_hint", skip: "review.skipped_hint" };

function ChecksBadges({ c, id }: { c: ChecksSummary | null | undefined; id: string }) {
  const { t } = useAdmin();
  if (!c) return <span className="muted small">{t("review.checks_none")}</span>;
  const parts: [string, string, number][] = [
    ["block", "review.checks_failed", c.block],
    ["warn", "review.checks_flagged", c.warn],
    ["pending", "review.checks_waiting", c.pending],
    ["pass", "review.checks_passed", c.pass],
    ["skip", "review.checks_skipped", c.skip],
  ];
  const shown = parts.filter(([k, , n]) => n > 0 || k === "pass");
  const hinted = shown.filter(([k]) => RESULT_HINTS[k]).map(([k]) => k);
  return (
    <>
      <ul
        className="check-sum"
        aria-label={t("review.checks_summary", { text: shown.map(([, k, n]) => t(k, { n })).join(", ") })}
        aria-describedby={hinted.length ? hinted.map((k) => `${id}-${k}`).join(" ") : undefined}
      >
        {shown.map(([k, w, n]) => (
          <li key={k} className={`badge r-${k}`} aria-hidden="true" title={RESULT_HINTS[k] ? t(RESULT_HINTS[k]) : undefined}>
            <span className="dot" />
            {t(w, { n })}
          </li>
        ))}
      </ul>
      {hinted.map((k) => (
        <span key={k} id={`${id}-${k}`} className="visually-hidden">
          {t(RESULT_HINTS[k])}
        </span>
      ))}
    </>
  );
}

export function Queue() {
  const { t, lang, go, isAdmin, flash, setFlash, errorText, refreshCounts } = useAdmin();
  const { data, error, loading, reload } = useLoad<{ items: QueueItem[] }>("/v1/admin/queue");
  const [selected, setSelected] = useState<Set<string>>(new Set());
  const [rows, setRows] = useState<Record<string, RowState>>({});
  const [confirming, setConfirming] = useState(false);
  const [progress, setProgress] = useState<{ done: number; n: number } | null>(null);
  const [summary, setSummary] = useState<{ ok: number; failed: number; error?: string } | null>(null);
  const [f, setF, clearF, changed] = useQueryState(QUEUE_DEFAULTS, QUEUE_ALLOWED);

  const items = data?.items ?? [];
  const maktaba = t("review.maktaba");
  const grouped = useMemo(() => groupQueue(items), [items]);
  const shown = useMemo(() => filterQueue(grouped, f, maktaba), [grouped, f, maktaba]);
  /** A sortable header: which sort it sets, and its direction when that sort is on. */
  const head = (label: string, sort: string, dir: "ascending" | "descending", also: string[] = [], className?: string) => (
    <SortTh
      label={label}
      className={className}
      dir={f.sort === sort || also.includes(f.sort) ? dir : null}
      onSort={() => setF({ sort })}
    />
  );
  const approvable = shown.filter((i) => !rowGuard(i, isAdmin) && rows[i.id]?.state !== "approved");
  const chosen = approvable.filter((i) => selected.has(i.id));
  const busy = progress !== null;

  const toggle = (id: string, on: boolean) =>
    setSelected((s) => {
      const n = new Set(s);
      if (on) n.add(id);
      else n.delete(id);
      return n;
    });

  /**
   * Approves the rows in one request (POST /v1/admin/submissions/approve): one passkey
   * confirmation for all, and each row's own result. If the request itself fails (the passkey
   * not confirmed, the network), nothing was approved and the selection stays, to try again.
   */
  async function approveAll(list: QueueItem[]) {
    setSummary(null);
    setFlash("");
    const one = list.length === 1 ? list[0]! : null;
    // "Approving…" only while a request is on its way: shown as it is sent, taken back while the
    // passkey is asked for (nothing is being approved then), shown again when it is sent again
    const sending = () => {
      setProgress({ done: 0, n: list.length });
      setRows((r) => ({ ...r, ...Object.fromEntries(list.map((i) => [i.id, { state: "working" } as RowState])) }));
    };
    const idle = () => {
      setProgress(null);
      setRows((r) => Object.fromEntries(Object.entries(r).filter(([id]) => !list.some((i) => i.id === id))));
    };
    try {
      const res = await withPasskey(
        () => {
          sending();
          return api<{ results: BatchResult[] }>("POST", "/v1/admin/submissions/approve", { ids: list.map((i) => i.id) });
        },
        one ? { action: "approve", what: `${one.plugin} ${one.version}` } : { action: "approve_batch", n: list.length },
        idle,
      );
      let ok = 0;
      let failed = 0;
      const next: Record<string, RowState> = {};
      for (const x of res.results) {
        if (x.result === "approved") {
          ok++;
          next[x.id] = { state: "approved" };
          // a flow is approved as a whole: its other members leave the queue with it
          for (const m of x.approved ?? []) if (m !== x.id && !next[m]) next[m] = { state: "approved", flow: true };
        } else {
          failed++;
          next[x.id] = { state: "error", text: errorText(new ApiError(409, x.code ?? "internal", {})) };
        }
      }
      setRows((r) => ({ ...r, ...next }));
      setSelected(new Set());
      setSummary({ ok, failed });
    } catch (e) {
      // nothing was approved: each row as it was, still selected
      idle();
      // the passkey not confirmed: nothing was sent. Otherwise the request did not finish, and
      // some rows may be approved on the server; sending them again is safe (approved answers approved)
      setSummary({ ok: 0, failed: 0, error: e instanceof PasskeyError ? errorText(e) : t("review.bulk_unfinished", { why: errorText(e) }) });
    } finally {
      setProgress(null);
      refreshCounts();
    }
  }

  const statusText = progress
    ? t(progress.n === 1 ? "review.row_working" : "review.bulk_working", progress)
    : summary?.error
      ? summary.error
      : summary
        ? [summary.ok ? t("review.bulk_done", { ok: summary.ok }) : "", summary.failed ? t("review.bulk_failed", { n: summary.failed }) : ""]
            .filter(Boolean)
            .join(" ")
        : "";

  return (
    <section aria-labelledby="admin-h1">
      <SectionHead
        title={t("review.title")}
        lead={t("review.lead")}
        actions={
          <button
            type="button"
            onClick={() => {
              setRows({});
              setSummary(null);
              reload();
              refreshCounts();
            }}
            disabled={busy}
          >
            {t("admin.refresh")}
          </button>
        }
      />
      {flash && (
        <div className="flash" role="status">
          <span>{flash}</span>
          <button type="button" className="quiet" onClick={() => setFlash("")}>
            {t("admin.dismiss")}
          </button>
        </div>
      )}
      {loading && !data ? (
        <Loading />
      ) : error ? (
        <LoadError error={error} retry={reload} />
      ) : items.length === 0 ? (
        <Empty>{t("review.empty")}</Empty>
      ) : (
        <>
          <FilterBar shown={shown.length} total={grouped.length} changed={changed} clear={clearF}>
            <label className="filter">
              <span>{t("filter.search_queue")}</span>
              <input type="search" dir="auto" value={f.q} onChange={(e) => setF({ q: e.target.value })} placeholder={t("filter.search_placeholder")} />
            </label>
            <Pick
              label={t("filter.author")}
              value={f.author}
              onChange={(v) => setF({ author: v })}
              options={[
                ["all", t("filter.all")],
                ["maktaba", t("filter.author_maktaba")],
                ["other", t("filter.author_other")],
              ]}
            />
            <Pick
              label={t("filter.kind")}
              value={f.kind}
              onChange={(v) => setF({ kind: v })}
              options={[
                ["all", t("filter.all")],
                ["first", t("review.first")],
                ["update", t("review.update")],
              ]}
            />
            <Pick
              label={t("filter.checks")}
              value={f.checks}
              onChange={(v) => setF({ checks: v })}
              options={[
                ["all", t("filter.all")],
                ["ready", t("filter.checks_ready")],
                ["failed", t("filter.checks_failed")],
                ["flagged", t("filter.checks_flagged")],
                ["pending", t("filter.checks_pending")],
              ]}
            />
            <Pick
              label={t("filter.status")}
              value={f.status}
              onChange={(v) => setF({ status: v })}
              options={[
                ["all", t("filter.all")],
                ["review", t("filter.status_review")],
                ["asked", t("review.asked")],
              ]}
            />
            <Pick
              label={t("filter.sort")}
              value={f.sort}
              onChange={(v) => setF({ sort: v })}
              options={QUEUE_SORTS.map((x) => [x, t(`sort.${x}`)] as [string, string])}
            />
            <label className="late-only">
              <input type="checkbox" checked={!!f.late} onChange={(e) => setF({ late: e.target.checked ? "1" : "" })} />
              {t("filter.late")}
            </label>
          </FilterBar>
          <div className="queue-tools">
            <div className="bulk" aria-live="polite">
              <span className="muted">{t("review.selected", { n: chosen.length })}</span>
              {!confirming ? (
                <button type="button" className="primary" disabled={chosen.length === 0 || busy} onClick={() => setConfirming(true)}>
                  {t("review.approve_selected", { n: chosen.length })}
                </button>
              ) : null}
            </div>
          </div>
          {confirming && (
            <div className="confirm-bar" role="group" aria-label={t("review.approve_selected", { n: chosen.length })}>
              <p>{t("review.bulk_confirm", { n: chosen.length })}</p>
              <div>
                <button
                  type="button"
                  className="primary"
                  autoFocus
                  onClick={() => {
                    setConfirming(false);
                    void approveAll(chosen);
                  }}
                >
                  {t("review.bulk_go", { n: chosen.length })}
                </button>
                <button type="button" onClick={() => setConfirming(false)}>
                  {t("admin.cancel")}
                </button>
              </div>
            </div>
          )}
          <p className="bulk-status" role="status" aria-live="polite">
            {statusText}
          </p>
          {shown.length === 0 ? (
            <Empty>{t("review.empty_filter")}</Empty>
          ) : (
            <table className="queue">
              <colgroup>
                <col className="c-pick" />
                <col />
                <col className="c-dev" />
                <col className="c-wait" />
                <col className="c-chk" />
                <col className="c-act" />
              </colgroup>
              <thead>
                <tr>
                  <th scope="col" className="pick">
                    <input
                      type="checkbox"
                      aria-label={t("review.select_all")}
                      disabled={approvable.length === 0 || busy}
                      checked={approvable.length > 0 && chosen.length === approvable.length}
                      onChange={(e) => setSelected(e.target.checked ? new Set(approvable.map((i) => i.id)) : new Set())}
                    />
                  </th>
                  {head(t("review.col_plugin"), "id", "ascending")}
                  {head(t("review.col_developer"), "developer", "ascending")}
                  {head(t("review.col_waiting"), "waiting", "descending", ["oldest"])}
                  {head(t("review.col_checks"), "checks", "descending")}
                  <th scope="col" className="act">
                    {t("review.col_actions")}
                  </th>
                </tr>
              </thead>
              <tbody>
                {shown.map((i) => {
                  const guard = rowGuard(i, isAdmin);
                  const st = rows[i.id];
                  const approved = st?.state === "approved";
                  return (
                    <tr key={i.id} className={approved ? "done" : st?.state === "error" ? "failed" : undefined}>
                      <td className="pick">
                        <input
                          type="checkbox"
                          aria-label={t("review.select", { plugin: i.plugin, version: i.version })}
                          disabled={!!guard || approved || busy}
                          checked={selected.has(i.id) && !guard && !approved}
                          onChange={(e) => toggle(i.id, e.target.checked)}
                        />
                      </td>
                      <td className="what">
                        <a
                          className="pid"
                          title={`${i.plugin} ${i.version}`}
                          href={`/admin/submissions/${i.id}`}
                          onClick={(e) => {
                            e.preventDefault();
                            go(`/admin/submissions/${i.id}`);
                          }}
                        >
                          <bdi dir="ltr">
                            <code>{i.plugin}</code> <span className="ver">{i.version}</span>
                          </bdi>
                        </a>
                        <span className="tags">
                          <span
                            className={i.first_version ? "badge mark" : "badge"}
                            title={i.first_version ? GUIDE_REASONS.first_version!.meaning[lang] : undefined}
                          >
                            {t(i.first_version ? "review.first" : "review.update")}
                          </span>
                          {i.status === "asked" && <span className="badge">{t("review.asked")}</span>}
                          {whyItems(i.reasons, i.flags)
                            .filter((r) => r.key !== "first_version")
                            .map((r) => (
                              <WhyPill key={`${r.kind}:${r.key}`} item={r} idBase={`why-${i.id}`} />
                            ))}
                        </span>
                        {(i.older?.length || i.replaced?.length) ? (
                          <span className="q-versions small muted">
                            {i.older?.length ? (
                              <span>
                                {t(i.older.length === 1 ? "review.older_one" : "review.older_many", { n: i.older.length })}{" "}
                                {i.older.map((o, n) => (
                                  <span key={o.id}>
                                    {n > 0 && ", "}
                                    <a
                                      href={`/admin/submissions/${o.id}`}
                                      onClick={(e) => {
                                        e.preventDefault();
                                        go(`/admin/submissions/${o.id}`);
                                      }}
                                    >
                                      <bdi dir="ltr">{o.version}</bdi>
                                    </a>
                                  </span>
                                ))}
                              </span>
                            ) : null}
                            {i.replaced?.length ? (
                              <span>
                                {t("review.replaced")}{" "}
                                <bdi dir="ltr">{i.replaced.join(", ")}</bdi>
                              </span>
                            ) : null}
                          </span>
                        ) : null}
                      </td>
                      <td className="dev">
                        {i.first_party ? (
                          <span className="dev-maktaba" title={t("review.maktaba_own_title")}>
                            <span>{maktaba}</span>
                            <span className="badge mark verified">
                              <svg width="12" height="12" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="3" aria-hidden="true" focusable="false">
                                <path d="M5 12l5 5 9-10" />
                              </svg>
                              {t("review.maktaba_own")}
                            </span>
                          </span>
                        ) : i.developer?.name ? (
                          <bdi>{i.developer.name}</bdi>
                        ) : (
                          <span className="muted">{t("review.no_name")}</span>
                        )}
                      </td>
                      <td className="wait">
                        <span>{i.business_days === 1 ? t("review.day") : t("review.days", { n: i.business_days })}</span>
                        {i.over_sla && <span className="badge r-block">{t("review.over_sla")}</span>}
                      </td>
                      <td className="chk">
                        <ChecksBadges c={i.checks} id={`checks-${i.id}`} />
                      </td>
                      <td className="act">
                        {approved ? (
                          <span className="row-result ok">✓ {t(st.flow ? "review.row_flow" : "review.row_approved")}</span>
                        ) : (
                          <div className={guard ? "row-actions guarded" : "row-actions"}>
                            {guard ? (
                              // a short pill that fits the column; the whole sentence is its title, and Open's description
                              <span
                                className={guard === "blocked" ? "badge r-block guard-pill" : "badge guard-pill"}
                                title={t(guard === "blocked" ? "review.blocked_hint" : "review.own_hint")}
                              >
                                {t(guard === "blocked" ? "review.blocked_short" : "review.own_short")}
                                <span className="visually-hidden" id={`guard-${i.id}`}>
                                  {t(guard === "blocked" ? "review.blocked_hint" : "review.own_hint")}
                                </span>
                              </span>
                            ) : (
                              <button
                                type="button"
                                className="primary"
                                disabled={busy}
                                aria-label={`${t("review.approve")} ${i.plugin} ${i.version}`}
                                onClick={() => void approveAll([i])}
                              >
                                {st?.state === "working" ? t("review.row_working") : t("review.approve")}
                              </button>
                            )}
                            <button
                              type="button"
                              aria-label={`${t("review.open")} ${i.plugin} ${i.version}`}
                              aria-describedby={guard ? `guard-${i.id}` : undefined}
                              onClick={() => go(`/admin/submissions/${i.id}`)}
                            >
                              {t("review.open")}
                            </button>
                          </div>
                        )}
                        {st?.state === "error" && (
                          <p className="row-result bad" role="alert">
                            {st.text}
                          </p>
                        )}
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          )}
        </>
      )}
    </section>
  );
}

// ---- a submission ----------------------------------------------------------------------

export interface Check {
  id: string;
  result: string;
  code?: string;
  detail?: string;
  detail_ar?: string;
  /** C6 strings_link: each flagged text in both languages */
  strings?: { key: string; en: string; ar: string }[];
}

export interface Detail {
  submission: {
    id: string;
    plugin: string;
    version: string;
    status: string;
    first_version?: number | boolean;
    route_reasons?: string;
    flags?: string;
    created?: string;
    uploaded_by?: string;
    question?: string;
    answer?: string;
  };
  version: { notes_en: string; notes_ar: string; manifest: string } | null;
  report: {
    checks: Check[];
    capabilities: { required: string[]; optional: string[] };
    /** what its work starts from and gives, and the kind that follows (checks/work.ts) */
    work?: { starts: string[]; gives: string[]; response: "interactive" | "background" };
    diff?: { new_capabilities?: string[]; new_panels?: string[]; new_stages?: string[]; size_ratio?: number; trusted_changed?: boolean };
    flow?: { id: string; version: string; members: string[]; events: string[]; subscriptions: string[] };
  } | null;
  flow_chart: string;
  developer: string;
  /** each capability in the store's words */
  capability_words?: Record<string, { en: string; ar: string; risk: string }>;
  source: { size: number; url: string } | null;
  /** the versions this one replaced, each with any question asked of it (web/supersede.ts) */
  replaced?: { id: string; version: string; question: string; answer: string; asked_at: string | null; decided_at: string | null }[];
  /** for a replaced version: the one that replaced it */
  superseded_by?: { id: string; version: string; status: string } | null;
}

const parseList = (s: string | undefined): string[] => {
  try {
    const v = JSON.parse(s ?? "[]") as unknown;
    return Array.isArray(v) ? (v as string[]) : [];
  } catch {
    return [];
  }
};

const size = (n: number) => (n >= 1 << 20 ? `${(n / (1 << 20)).toFixed(1)} MB` : `${Math.max(1, Math.round(n / 1024))} KB`);

function Chips({ list }: { list: string[] }) {
  const { t } = useAdmin();
  if (!list.length) return <p className="muted">{t("admin.none")}</p>;
  return (
    <ul className="chips" dir="ltr">
      {list.map((c) => (
        <li key={c}>
          <code>{c}</code>
        </li>
      ))}
    </ul>
  );
}

const ORDER: Record<string, number> = { block: 0, warn: 1, pending: 2, skip: 3, pass: 4 };

export function SubmissionView({ id }: { id: string }) {
  const { t, lang, go, me, isAdmin, errorText, refreshCounts } = useAdmin();
  const { data: d, error, loading, reload } = useLoad<Detail>(`/v1/admin/submissions/${id}`);
  const [choice, setChoice] = useState<"approve" | "reject" | "ask">("approve");
  const [reasons, setReasons] = useState<string[]>([]);
  const [notes, setNotes] = useState("");
  const [question, setQuestion] = useState("");
  const [working, setWorking] = useState(false);
  const [msg, setMsg] = useState("");

  useEffect(() => {
    document.getElementById("admin-h1")?.focus();
  }, [d]);

  if (loading && !d) return <Loading />;
  if (error || !d) return <LoadError error={error} retry={reload} />;
  const s = d.submission;
  const checks = [...(d.report?.checks ?? [])].sort((a, b) => (ORDER[a.result] ?? 5) - (ORDER[b.result] ?? 5));
  const blocked = checks.filter((c) => c.result === "block").length;
  const own = !!s.uploaded_by && s.uploaded_by === me.id;
  const decidable = s.status === "in_review" || s.status === "asked";
  const diff = d.report?.diff;
  const why = whyItems(parseList(s.route_reasons), parseList(s.flags));

  const decide = async (path: string, body: unknown, done: string) => {
    setWorking(true);
    setMsg("");
    try {
      await withPasskey(() => api("POST", `/v1/admin/submissions/${id}/${path}`, body), {
        action: path as "approve" | "reject" | "ask",
        what: `${s.plugin} ${s.version}`,
      });
      refreshCounts();
      go("/admin", t(done, { plugin: s.plugin, version: s.version }));
    } catch (e) {
      setMsg(errorText(e));
      setWorking(false);
    }
  };

  const back = (
    <a
      className="back"
      href="/admin"
      onClick={(e) => {
        e.preventDefault();
        go("/admin");
      }}
    >
      <span aria-hidden="true">{lang === "ar" ? "→" : "←"}</span> {t("review.back")}
    </a>
  );

  return (
    <article className="submission" aria-labelledby="admin-h1">
      {back}
      <header className="sub-head">
        <h1 tabIndex={-1} id="admin-h1">
          <bdi dir="ltr">
            <code>{s.plugin}</code> <span className="ver">{s.version}</span>
          </bdi>
        </h1>
        <p className="tags">
          <span className={s.first_version ? "badge mark" : "badge"}>{t(s.first_version ? "review.first" : "review.update")}</span>
          {s.status === "asked" && <span className="badge">{t("review.asked")}</span>}
          {blocked > 0 && <span className="badge r-block">{t("review.checks_failed", { n: blocked })}</span>}
        </p>
        <dl className="meta">
          <div>
            <dt>{t("review.developer")}</dt>
            <dd>
              <bdi>{d.developer || "—"}</bdi>
            </dd>
          </div>
          {s.created && (
            <div>
              <dt>{t("review.submitted")}</dt>
              <dd>
                <When iso={s.created} />
              </dd>
            </div>
          )}
          {why.length > 0 && (
            <div>
              <dt>{t("review.why_human")}</dt>
              <dd className="tags">
                {why.map((r) => (
                  <WhyPill key={`${r.kind}:${r.key}`} item={r} idBase="why-head" />
                ))}
              </dd>
            </div>
          )}
        </dl>
      </header>

      {s.status === "superseded" && d.superseded_by && (
        <p className="sub-note" role="status">
          {t("review.superseded_lede")} {t("review.replaced_by")}{" "}
          <a
            href={`/admin/submissions/${d.superseded_by.id}`}
            onClick={(e) => {
              e.preventDefault();
              go(`/admin/submissions/${d.superseded_by!.id}`);
            }}
          >
            <bdi dir="ltr">{d.superseded_by.version}</bdi>
          </a>
        </p>
      )}

      <div className="sub-grid">
        <div className="evidence">
          <WhatToCheck d={d} />

          {d.replaced && d.replaced.length > 0 && (
            <section aria-labelledby="h-replaced">
              <h2 id="h-replaced">{t("review.replaces_title")}</h2>
              <p className="small muted">{t("review.replaced_lede")}</p>
              <ul className="replaced">
                {d.replaced.map((r) => (
                  <li key={r.id}>
                    <a
                      href={`/admin/submissions/${r.id}`}
                      onClick={(e) => {
                        e.preventDefault();
                        go(`/admin/submissions/${r.id}`);
                      }}
                    >
                      <bdi dir="ltr">{r.version}</bdi>
                    </a>
                    {r.question && (
                      <dl className="qa">
                        <dt>{t("review.question")}</dt>
                        <dd>
                          <bdi>{r.question}</bdi>
                        </dd>
                        {r.answer && (
                          <>
                            <dt>{t("review.answer")}</dt>
                            <dd>
                              <bdi>{r.answer}</bdi>
                            </dd>
                          </>
                        )}
                      </dl>
                    )}
                  </li>
                ))}
              </ul>
            </section>
          )}

          <section aria-labelledby="h-checks">
            <h2 id="h-checks">{t("review.checks")}</h2>
            {d.report ? (
              <>
                <ChecksBadges
                  id="checks-sum"
                  c={checks.reduce<ChecksSummary>(
                    (a, c) => (c.result in a ? { ...a, [c.result]: a[c.result as keyof ChecksSummary] + 1 } : a),
                    { pass: 0, warn: 0, block: 0, pending: 0, skip: 0 },
                  )}
                />
                <ul className="checks">
                  {checks.map((c, n) => (
                    <li key={n} className={`c-${c.result}`}>
                      <span className={`badge r-${c.result}`} title={RESULT_HINTS[c.result] ? t(RESULT_HINTS[c.result]) : undefined}>
                        {t(`result.${c.result}`)}
                        {RESULT_HINTS[c.result] && <span className="visually-hidden">: {t(RESULT_HINTS[c.result])}</span>}
                      </span>
                      <div>
                        <p className="check-id">
                          <strong>
                            <bdi dir="ltr">{c.id}</bdi> {checkName(c.id, lang)}
                          </strong>
                          {c.code && (
                            <>
                              {" · "}
                              {codeGuide(c.code)?.label[lang] ?? ""} <Ltr>{c.code}</Ltr>
                            </>
                          )}
                        </p>
                        {lang === "ar" && c.detail_ar ? (
                          <p dir="rtl" lang="ar">
                            {c.detail_ar}
                          </p>
                        ) : c.detail ? (
                          <p dir="ltr" lang="en">
                            {c.detail}
                          </p>
                        ) : null}
                      </div>
                    </li>
                  ))}
                </ul>
              </>
            ) : (
              <p className="muted">{t("review.checks_none")}</p>
            )}
          </section>

          <section aria-labelledby="h-caps">
            <h2 id="h-caps">{t("review.capabilities")}</h2>
            <h3>{t("review.cap_required")}</h3>
            <Chips list={d.report?.capabilities.required ?? []} />
            <h3>{t("review.cap_optional")}</h3>
            <Chips list={d.report?.capabilities.optional ?? []} />
          </section>

          {d.report?.work && (
            <section aria-labelledby="h-kind">
              <h2 id="h-kind">{t("review.kind")}</h2>
              <p>{t(`review.kind_${d.report.work.response}`)}</p>
              <p className="muted">
                {t("review.kind_why", { starts: d.report.work.starts.map((x) => t(`review.starts.${x}`)).join(t("list.sep")), gives: d.report.work.gives.map((x) => t(`review.gives.${x}`)).join(t("list.sep")) })}
              </p>
            </section>
          )}

          {diff && (
            <section aria-labelledby="h-diff">
              <h2 id="h-diff">{t("review.diff")}</h2>
              {!diff.new_capabilities?.length && !diff.new_panels?.length && !diff.new_stages?.length && !diff.trusted_changed && (diff.size_ratio ?? 1) <= 3 ? (
                <p className="muted">{t("review.diff_none")}</p>
              ) : null}
              <dl className="diff">
                {diff.new_capabilities?.length ? (
                  <div className="attn">
                    <dt>{t("review.diff_caps")}</dt>
                    <dd>
                      <Chips list={diff.new_capabilities} />
                    </dd>
                  </div>
                ) : null}
                {diff.new_panels?.length ? (
                  <div>
                    <dt>{t("review.diff_panels")}</dt>
                    <dd>
                      <Chips list={diff.new_panels} />
                    </dd>
                  </div>
                ) : null}
                {diff.new_stages?.length ? (
                  <div>
                    <dt>{t("review.diff_stages")}</dt>
                    <dd>
                      <Chips list={diff.new_stages} />
                    </dd>
                  </div>
                ) : null}
                {diff.size_ratio !== undefined && (
                  <div className={diff.size_ratio > 3 ? "attn" : undefined}>
                    <dt>{t("review.diff_size")}</dt>
                    <dd>
                      <bdi dir="ltr">{t("review.diff_size_value", { n: diff.size_ratio })}</bdi>
                    </dd>
                  </div>
                )}
                {diff.trusted_changed && (
                  <div className="attn">
                    <dt>{t("review.diff_trusted")}</dt>
                    <dd>✓</dd>
                  </div>
                )}
              </dl>
            </section>
          )}

          <section aria-labelledby="h-notes">
            <h2 id="h-notes">{t("review.notes_title")}</h2>
            <div className="notes-pair">
              <figure>
                <figcaption>{t("review.notes_en")}</figcaption>
                <blockquote dir="ltr" lang="en">
                  {d.version?.notes_en || <span className="muted">{t("review.notes_empty")}</span>}
                </blockquote>
              </figure>
              <figure>
                <figcaption>{t("review.notes_ar")}</figcaption>
                <blockquote dir="rtl" lang="ar">
                  {d.version?.notes_ar || <span className="muted">{t("review.notes_empty")}</span>}
                </blockquote>
              </figure>
            </div>
          </section>

          {(s.question || s.answer) && (
            <section aria-labelledby="h-qa">
              <h2 id="h-qa">{t("review.ask")}</h2>
              {s.question && (
                <>
                  <h3>{t("review.question_asked")}</h3>
                  <p className="said">
                    <bdi>{s.question}</bdi>
                  </p>
                </>
              )}
              {s.answer && (
                <>
                  <h3>{t("review.answer")}</h3>
                  <p className="said">
                    <bdi>{s.answer}</bdi>
                  </p>
                </>
              )}
            </section>
          )}

          {d.report?.flow && (
            <section aria-labelledby="h-flow">
              <h2 id="h-flow">
                {t("review.flow")}{" "}
                <Ltr>
                  {d.report.flow.id} {d.report.flow.version}
                </Ltr>
              </h2>
              {d.flow_chart && (
                <img
                  className="flow-chart"
                  alt={t("review.flow_chart")}
                  src={`data:image/svg+xml;charset=utf-8,${encodeURIComponent(d.flow_chart)}`}
                />
              )}
              <h3>{t("review.flow_events")}</h3>
              <Chips list={d.report.flow.events} />
              <h3>{t("review.flow_subscriptions")}</h3>
              <Chips list={d.report.flow.subscriptions} />
            </section>
          )}

          <section aria-labelledby="h-files">
            <h2 id="h-files">{t("review.files")}</h2>
            {d.source && (
              <p>
                <a className="button-link" href={d.source.url} download>
                  {t("review.source")}
                </a>{" "}
                <span className="muted small">
                  <bdi dir="ltr">{size(d.source.size)}</bdi>
                </span>
              </p>
            )}
            {d.version?.manifest && (
              <details>
                <summary>{t("review.manifest")}</summary>
                <pre dir="ltr" className="manifest">
                  {d.version.manifest}
                </pre>
              </details>
            )}
          </section>
        </div>

        <aside className="decision" aria-labelledby="h-decision">
          <h2 id="h-decision">{t("review.decision")}</h2>
          {!decidable ? (
            <p className="muted">{t(`status.${s.status}`)}</p>
          ) : (
            <>
              <fieldset className="segmented">
                <legend className="visually-hidden">{t("review.decision")}</legend>
                {(["approve", "reject", "ask"] as const).map((c) => (
                  <label key={c} className={choice === c ? "on" : undefined}>
                    <input type="radio" name="decision" value={c} checked={choice === c} onChange={() => setChoice(c)} />
                    {t(`review.d_${c}`)}
                  </label>
                ))}
              </fieldset>
              {choice === "approve" && (
                <div className="panel">
                  <p className="small">{t("review.approve_help")}</p>
                  {blocked > 0 && <p className="warn-box small">{t("review.approve_blocked", { n: blocked })}</p>}
                  {own && <p className="note small">{t(isAdmin ? "review.approve_own_admin" : "review.approve_own")}</p>}
                  <button
                    type="button"
                    className="primary wide"
                    disabled={working || (own && !isAdmin)}
                    onClick={() => void decide("approve", {}, "review.done_approved")}
                  >
                    {working ? t("review.working") : t("review.approve_version", { version: s.version })}
                  </button>
                </div>
              )}
              {choice === "reject" && (
                <div className="panel">
                  <fieldset>
                    <legend>{t("review.reasons")}</legend>
                    <p className="muted small">{t("review.reasons_help")}</p>
                    {REASONS.map((r) => (
                      <label key={r}>
                        <input
                          type="checkbox"
                          checked={reasons.includes(r)}
                          onChange={(e) => setReasons(e.target.checked ? [...reasons, r] : reasons.filter((x) => x !== r))}
                        />
                        {t(`reason.${r}`)}
                      </label>
                    ))}
                  </fieldset>
                  <label>
                    {t("review.notes")}
                    <textarea value={notes} onChange={(e) => setNotes(e.target.value)} rows={4} maxLength={4000} />
                  </label>
                  <button
                    type="button"
                    className="danger solid wide"
                    disabled={working || reasons.length === 0}
                    onClick={() => void decide("reject", { reasons, notes }, "review.done_rejected")}
                  >
                    {working ? t("review.working") : t("review.reject")}
                  </button>
                </div>
              )}
              {choice === "ask" && (
                <div className="panel">
                  <label>
                    {t("review.question")}
                    <textarea value={question} onChange={(e) => setQuestion(e.target.value)} rows={5} maxLength={4000} />
                  </label>
                  <p className="muted small">{t("review.question_help")}</p>
                  <button
                    type="button"
                    className="primary wide"
                    disabled={working || !question.trim()}
                    onClick={() => void decide("ask", { question: question.trim() }, "review.done_asked")}
                  >
                    {working ? t("review.working") : t("review.ask")}
                  </button>
                </div>
              )}
              <p className="muted small">{t("review.reauth")}</p>
              <Outcome ok={false} text={msg} />
            </>
          )}
        </aside>
      </div>
    </article>
  );
}
