// The review pages (story 54.16 §3) at plugins.maktaba.tv/admin: the queue, with the decision
// on each row and several approved at once, and a submission's evidence beside a decision panel
// that stays in view. Every decision asks for a passkey confirmed in the last 5 minutes (the
// server checks; the page asks when told, once for a whole selection).
import { useEffect, useMemo, useState } from "react";
import { ApiError, api } from "../api";
import { Empty, Loading, LoadError, Ltr, Outcome, SectionHead, When, useAdmin, useLoad, withPasskey } from "./kit";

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
}

type RowState = { state: "working" } | { state: "approved"; flow?: boolean } | { state: "error"; text: string };

/** Why a row cannot be approved from the queue, or "" when it can. */
export function rowGuard(i: QueueItem, isAdmin: boolean): "" | "blocked" | "own" {
  if ((i.checks?.block ?? 0) > 0) return "blocked";
  if (i.own && !isAdmin) return "own";
  return "";
}

function ChecksBadges({ c }: { c: ChecksSummary | null | undefined }) {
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
  return (
    <ul className="check-sum" aria-label={t("review.checks_summary", { text: shown.map(([, k, n]) => t(k, { n })).join(", ") })}>
      {shown.map(([k, w, n]) => (
        <li key={k} className={`badge r-${k}`} aria-hidden="true">
          <span className="dot" />
          {t(w, { n })}
        </li>
      ))}
    </ul>
  );
}

export function Queue() {
  const { t, go, isAdmin, flash, setFlash, errorText, refreshCounts } = useAdmin();
  const { data, error, loading, reload } = useLoad<{ items: QueueItem[] }>("/v1/admin/queue");
  const [selected, setSelected] = useState<Set<string>>(new Set());
  const [rows, setRows] = useState<Record<string, RowState>>({});
  const [confirming, setConfirming] = useState(false);
  const [progress, setProgress] = useState<{ done: number; n: number } | null>(null);
  const [summary, setSummary] = useState<{ ok: number; failed: number } | null>(null);
  const [filter, setFilter] = useState("");

  const items = data?.items ?? [];
  const shown = useMemo(() => items.filter((i) => i.plugin.toLowerCase().includes(filter.trim().toLowerCase())), [items, filter]);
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

  /** Approves each id in turn: the first asks for the passkey if it is not fresh, the rest reuse it. */
  async function approveAll(list: QueueItem[]) {
    setSummary(null);
    setFlash("");
    setProgress({ done: 0, n: list.length });
    const done = new Set<string>();
    let ok = 0;
    let failed = 0;
    for (const [n, i] of list.entries()) {
      if (done.has(i.id)) {
        ok++;
        setProgress({ done: n + 1, n: list.length });
        continue;
      }
      setRows((r) => ({ ...r, [i.id]: { state: "working" } }));
      try {
        const res = await withPasskey(() => api<{ approved?: string[] }>("POST", `/v1/admin/submissions/${i.id}/approve`));
        // a flow is approved as a whole: its other members leave the queue with it
        const also = (res.approved ?? [i.id]).filter((x) => x !== i.id);
        for (const x of [i.id, ...also]) done.add(x);
        setRows((r) => ({
          ...r,
          [i.id]: { state: "approved" },
          ...Object.fromEntries(also.map((x) => [x, { state: "approved", flow: true } as RowState])),
        }));
        ok++;
      } catch (e) {
        failed++;
        setRows((r) => ({ ...r, [i.id]: { state: "error", text: errorText(e) } }));
        // the passkey refused: the rest would ask again, one by one; stop here
        if (!(e instanceof ApiError)) {
          for (const rest of list.slice(n + 1)) setRows((r) => ({ ...r, [rest.id]: { state: "error", text: errorText(e) } }));
          failed += list.length - n - 1;
          break;
        }
      }
      setProgress({ done: n + 1, n: list.length });
    }
    setProgress(null);
    setSelected(new Set());
    setSummary({ ok, failed });
    refreshCounts();
  }

  const statusText = progress
    ? t("review.bulk_progress", progress)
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
          <div className="queue-tools">
            <label className="filter">
              <span>{t("review.filter_label")}</span>
              <input type="search" dir="ltr" value={filter} onChange={(e) => setFilter(e.target.value)} placeholder="tv.maktaba" />
            </label>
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
                  <th scope="col">{t("review.col_plugin")}</th>
                  <th scope="col">{t("review.col_waiting")}</th>
                  <th scope="col">{t("review.col_checks")}</th>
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
                          <span className={i.first_version ? "badge mark" : "badge"}>{t(i.first_version ? "review.first" : "review.update")}</span>
                          {i.status === "asked" && <span className="badge">{t("review.asked")}</span>}
                          {[...i.reasons, ...i.flags]
                            .filter((r) => r !== "first_version")
                            .map((r) => (
                              <span key={r} className="badge quiet-badge" dir="ltr">
                                {r}
                              </span>
                            ))}
                        </span>
                      </td>
                      <td className="wait">
                        <span>{t("review.days", { n: i.business_days })}</span>
                        {i.over_sla && <span className="badge r-block">{t("review.over_sla")}</span>}
                      </td>
                      <td className="chk">
                        <ChecksBadges c={i.checks} />
                      </td>
                      <td className="act">
                        {approved ? (
                          <span className="row-result ok">✓ {t(st.flow ? "review.row_flow" : "review.row_approved")}</span>
                        ) : (
                          <div className="row-actions">
                            {guard ? (
                              <span className="guard small">{t(guard === "blocked" ? "review.blocked_hint" : "review.own_hint")}</span>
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

interface Check {
  id: string;
  result: string;
  code?: string;
  detail?: string;
  detail_ar?: string;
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
    diff?: { new_capabilities?: string[]; new_panels?: string[]; new_stages?: string[]; size_ratio?: number; trusted_changed?: boolean };
    flow?: { id: string; version: string; members: string[]; events: string[]; subscriptions: string[] };
  } | null;
  flow_chart: string;
  developer: string;
  source: { size: number; url: string } | null;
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
  const why = [...parseList(s.route_reasons), ...parseList(s.flags)];

  const decide = async (path: string, body: unknown, done: string) => {
    setWorking(true);
    setMsg("");
    try {
      await withPasskey(() => api("POST", `/v1/admin/submissions/${id}/${path}`, body));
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
              <dd className="tags" dir="ltr">
                {why.map((r) => (
                  <span key={r} className="badge quiet-badge">
                    {r}
                  </span>
                ))}
              </dd>
            </div>
          )}
        </dl>
      </header>

      <div className="sub-grid">
        <div className="evidence">
          <section aria-labelledby="h-checks">
            <h2 id="h-checks">{t("review.checks")}</h2>
            {d.report ? (
              <>
                <ChecksBadges
                  c={checks.reduce<ChecksSummary>(
                    (a, c) => (c.result in a ? { ...a, [c.result]: a[c.result as keyof ChecksSummary] + 1 } : a),
                    { pass: 0, warn: 0, block: 0, pending: 0, skip: 0 },
                  )}
                />
                <ul className="checks">
                  {checks.map((c, n) => (
                    <li key={n} className={`c-${c.result}`}>
                      <span className={`badge r-${c.result}`}>{t(`result.${c.result}`)}</span>
                      <div>
                        <p className="check-id" dir="ltr">
                          <strong>{c.id}</strong> {c.code && <code>{c.code}</code>}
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
