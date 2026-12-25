// The admin pages beside the review queue: reports, revocations, accounts and roles, the
// tv.maktaba publisher and the audit log. Each is a thin screen on its /v1/admin route; the
// server checks the role and the passkey on every call, whatever this page shows.
import { type FormEvent, useMemo, useState } from "react";
import { api } from "../api";
import {
  ConfirmButton,
  Empty,
  FilterBar,
  Loading,
  LoadError,
  Ltr,
  Outcome,
  Pick,
  SectionHead,
  When,
  matches,
  useAdmin,
  useLoad,
  useQueryState,
  whenText,
  withPasskey,
} from "./kit";
import type { Intent } from "./passkey-core";

const REPORT_REASONS = ["malware", "data_misuse", "does_not_work", "misleading", "offensive", "copyright", "other"];
const byDate = (sort: string) => (a: string, b: string) => (sort === "newest" ? b.localeCompare(a) : a.localeCompare(b));

type Result = { ok: boolean; text: string };

/** Runs a staff action with the passkey retry and turns its end into a result line. */
function useAct() {
  const { errorText } = useAdmin();
  const [res, setRes] = useState<Result>({ ok: true, text: "" });
  const [busy, setBusy] = useState(false);
  async function act<T>(f: () => Promise<T>, done: (r: T) => string, intent: Intent): Promise<boolean> {
    setBusy(true);
    setRes({ ok: true, text: "" });
    try {
      const r = await withPasskey(f, intent);
      setRes({ ok: true, text: done(r) });
      return true;
    } catch (e) {
      setRes({ ok: false, text: errorText(e) });
      return false;
    } finally {
      setBusy(false);
    }
  }
  return { res, busy, act };
}

// ---- reports -----------------------------------------------------------------------------

const OUTCOMES = ["no_action", "contact_developer", "warn", "delist", "disable", "suspend_developer"];

interface ReportRow {
  id: string;
  plugin: string;
  version: string;
  reason: string;
  details: string;
  account: string;
  home: string;
  urgent: number;
  created: string;
  logs_key?: string;
}

interface ReportedReview {
  id: string;
  plugin: string;
  author: string;
  stars: number;
  text: string;
  reported: number;
}

function ReportCard({ r, onDone }: { r: ReportRow; onDone: () => void }) {
  const { t, lang } = useAdmin();
  const [outcome, setOutcome] = useState("");
  const { res, busy, act } = useAct();
  return (
    <li className={r.urgent ? "card urgent" : "card"}>
      <div className="card-head">
        <Ltr>
          {r.plugin}
          {r.version ? ` ${r.version}` : ""}
        </Ltr>
        <span className="tags">
          {!!r.urgent && <span className="badge r-block">{t("reports.urgent")}</span>}
          <span className="badge">{t(`report.reason.${r.reason}`)}</span>
        </span>
      </div>
      <p className="muted small">
        {t("reports.filed", { date: whenText(lang, r.created) })} · {t(r.home ? "reports.from_home" : "reports.from_account")}
      </p>
      {r.details && (
        <p className="said">
          <bdi>{r.details}</bdi>
        </p>
      )}
      {r.logs_key && (
        <p>
          <a href={`/v1/admin/reports/${r.id}/logs`} download>
            {t("reports.logs")}
          </a>
        </p>
      )}
      <form
        className="inline-form"
        onSubmit={(e) => {
          e.preventDefault();
          void act(
            () => api("POST", `/v1/admin/reports/${r.id}/resolve`, { outcome }),
            () => t("reports.resolved"),
            { action: "report_resolve", what: `${r.plugin} ${r.version}` },
          ).then((ok) => ok && onDone());
        }}
      >
        <label>
          {t("reports.outcome")}
          <select value={outcome} onChange={(e) => setOutcome(e.target.value)} required>
            <option value="" disabled>
              —
            </option>
            {OUTCOMES.map((o) => (
              <option key={o} value={o}>
                {t(`outcome.${o}`)}
              </option>
            ))}
          </select>
        </label>
        <button type="submit" disabled={!outcome || busy}>
          {t("reports.resolve")}
        </button>
      </form>
      <Outcome {...res} />
    </li>
  );
}

function ReviewCard({ r, onDone }: { r: ReportedReview; onDone: () => void }) {
  const { t } = useAdmin();
  const { res, busy, act } = useAct();
  return (
    <li className="card">
      <div className="card-head">
        <Ltr>{r.plugin}</Ltr>
        <span className="tags">
          <span className="badge" aria-label={t("reports.stars", { n: r.stars })}>
            {"★".repeat(r.stars)}
            {"☆".repeat(5 - r.stars)}
          </span>
          <span className="badge r-warn">{t("reports.times", { n: r.reported })}</span>
        </span>
      </div>
      <p className="muted small">
        <bdi>{r.author}</bdi>
      </p>
      {r.text && (
        <p className="said">
          <bdi>{r.text}</bdi>
        </p>
      )}
      <ConfirmButton
        label={t("reports.hide")}
        danger
        disabled={busy}
        onConfirm={() =>
          void act(
            () => api("POST", `/v1/admin/ratings/${r.id}/hide`),
            () => t("reports.hidden"),
            { action: "rating_hide" },
          ).then((ok) => ok && onDone())
        }
      />
      <Outcome {...res} />
    </li>
  );
}

export function Reports() {
  const { t, refreshCounts } = useAdmin();
  const { data, error, loading, reload } = useLoad<{ reports: ReportRow[]; reviews: ReportedReview[] }>("/v1/admin/reports");
  const [f, setF, clearF, changed] = useQueryState(
    { q: "", reason: "all", urgent: "", sort: "oldest" },
    { reason: ["all", ...REPORT_REASONS], urgent: ["", "1"], sort: ["oldest", "newest"] },
  );
  const done = () => {
    reload();
    refreshCounts();
  };
  const all = data?.reports ?? [];
  // the urgent ones first whatever the order (malware and data misuse: within 24 hours)
  const reports = all
    .filter((r) => (!f.q || matches(`${r.plugin} ${r.version} ${r.details}`, f.q)) && (f.reason === "all" || r.reason === f.reason) && (!f.urgent || r.urgent))
    .sort((a, b) => b.urgent - a.urgent || byDate(f.sort)(a.created, b.created));
  const reviews = (data?.reviews ?? []).filter((r) => !f.q || matches(`${r.plugin} ${r.author} ${r.text}`, f.q));
  return (
    <section aria-labelledby="admin-h1">
      <SectionHead title={t("reports.title")} lead={t("reports.lead")} actions={<button type="button" onClick={reload}>{t("admin.refresh")}</button>} />
      {loading && !data ? (
        <Loading />
      ) : error ? (
        <LoadError error={error} retry={reload} />
      ) : (
        <>
          <FilterBar shown={reports.length} total={all.length} changed={changed} clear={clearF}>
            <label className="filter">
              <span>{t("reports.search")}</span>
              <input type="search" dir="auto" value={f.q} onChange={(e) => setF({ q: e.target.value })} />
            </label>
            <Pick
              label={t("reports.reason")}
              value={f.reason}
              onChange={(v) => setF({ reason: v })}
              options={[["all", t("filter.all")], ...REPORT_REASONS.map((r) => [r, t(`report.reason.${r}`)] as [string, string])]}
            />
            <Pick
              label={t("filter.sort")}
              value={f.sort}
              onChange={(v) => setF({ sort: v })}
              options={[
                ["oldest", t("sort.oldest")],
                ["newest", t("sort.newest")],
              ]}
            />
            <label className="late-only">
              <input type="checkbox" checked={!!f.urgent} onChange={(e) => setF({ urgent: e.target.checked ? "1" : "" })} />
              {t("reports.urgent_only")}
            </label>
          </FilterBar>
          {reports.length === 0 ? (
            <Empty>{t("reports.empty")}</Empty>
          ) : (
            <ul className="cards">
              {reports.map((r) => (
                <ReportCard key={r.id} r={r} onDone={done} />
              ))}
            </ul>
          )}
          <h2>{t("reports.reviews")}</h2>
          {reviews.length === 0 ? (
            <Empty>{t("reports.reviews_empty")}</Empty>
          ) : (
            <ul className="cards">
              {reviews.map((r) => (
                <ReviewCard key={r.id} r={r} onDone={done} />
              ))}
            </ul>
          )}
        </>
      )}
    </section>
  );
}

// ---- revocations -------------------------------------------------------------------------

interface Revocation {
  id: number;
  plugin_id: string;
  versions: string;
  developer_key_id: string;
  action: string;
  reason_code: string;
  issued: string;
  issued_by: string;
  lifted_at: string | null;
}

export function Revocations() {
  const { t } = useAdmin();
  const { data, error, loading, reload } = useLoad<{ active: Revocation[]; lifted: Revocation[] }>("/v1/admin/revocations");
  const [q, setQ, clearQ, changed] = useQueryState(
    { q: "", action: "all", sort: "newest" },
    { action: ["all", "warn", "disable", "delist"], sort: ["newest", "oldest"] },
  );
  const keep = (r: Revocation) => (!q.q || matches(`${r.plugin_id} ${r.versions} ${r.reason_code}`, q.q)) && (q.action === "all" || r.action === q.action);
  const active = (data?.active ?? []).filter(keep).sort((a, b) => byDate(q.sort)(a.issued, b.issued));
  const lifted = (data?.lifted ?? []).filter(keep).sort((a, b) => byDate(q.sort)(a.lifted_at ?? "", b.lifted_at ?? ""));
  const [f, setF] = useState({ plugin_id: "", versions: "*", action: "warn", reason_code: "", developer_key_id: "" });
  const add = useAct();
  const lift = useAct();
  const submit = (e: FormEvent) => {
    e.preventDefault();
    void add
      .act(
        () => api<{ id: number }>("POST", "/v1/admin/revocations", { ...f, developer_key_id: f.developer_key_id || undefined }),
        (r) => t("rev.added", { id: r.id }),
        { action: "revocation_add", what: f.plugin_id },
      )
      .then((ok) => {
        if (ok) {
          setF({ plugin_id: "", versions: "*", action: "warn", reason_code: "", developer_key_id: "" });
          reload();
        }
      });
  };
  const table = (rows: Revocation[], live: boolean) => (
    <div className="table-wrap">
      <table className="data">
        <thead>
          <tr>
            <th scope="col">{t("rev.col_id")}</th>
            <th scope="col">{t("rev.col_plugin")}</th>
            <th scope="col">{t("rev.col_versions")}</th>
            <th scope="col">{t("rev.col_action")}</th>
            <th scope="col">{t("rev.col_reason")}</th>
            <th scope="col">{t("rev.col_issued")}</th>
            {live && <th scope="col" className="visually-hidden-th"><span className="visually-hidden">{t("rev.lift")}</span></th>}
          </tr>
        </thead>
        <tbody>
          {rows.map((r) => (
            <tr key={r.id}>
              <td data-label={t("rev.col_id")}>
                <Ltr code={false}>{r.id}</Ltr>
              </td>
              <td data-label={t("rev.col_plugin")}>
                <Ltr>{r.plugin_id}</Ltr>
              </td>
              <td data-label={t("rev.col_versions")}>
                <Ltr>{r.versions}</Ltr>
              </td>
              <td data-label={t("rev.col_action")}>
                <span className={r.action === "warn" ? "badge r-warn" : "badge r-block"}>{t(`action.${r.action}`)}</span>
              </td>
              <td data-label={t("rev.col_reason")}>
                <Ltr>{r.reason_code}</Ltr>
              </td>
              <td data-label={t("rev.col_issued")}>
                <When iso={live ? r.issued : r.lifted_at} />
              </td>
              {live && (
                <td>
                  <ConfirmButton
                    label={t("rev.lift")}
                    disabled={lift.busy}
                    onConfirm={() =>
                      void lift
                        .act(
                          () => api("DELETE", `/v1/admin/revocations/${r.id}`),
                          () => t("rev.lifted_done", { id: r.id }),
                          { action: "revocation_lift", what: r.plugin_id },
                        )
                        .then((ok) => ok && reload())
                    }
                  />
                </td>
              )}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
  return (
    <section aria-labelledby="admin-h1">
      <SectionHead title={t("rev.title")} lead={t("rev.lead")} />
      {data && (
        <FilterBar shown={active.length} total={data.active.length} changed={changed} clear={clearQ}>
          <label className="filter">
            <span>{t("rev.search")}</span>
            <input type="search" dir="ltr" value={q.q} onChange={(e) => setQ({ q: e.target.value })} />
          </label>
          <Pick
            label={t("rev.action")}
            value={q.action}
            onChange={(v) => setQ({ action: v })}
            options={[["all", t("filter.all")], ...["warn", "disable", "delist"].map((a) => [a, t(`action.${a}`)] as [string, string])]}
          />
          <Pick
            label={t("filter.sort")}
            value={q.sort}
            onChange={(v) => setQ({ sort: v })}
            options={[
              ["newest", t("sort.newest")],
              ["oldest", t("sort.oldest")],
            ]}
          />
        </FilterBar>
      )}
      <h2>{t("rev.active")}</h2>
      <Outcome {...lift.res} />
      {loading && !data ? (
        <Loading />
      ) : error ? (
        <LoadError error={error} retry={reload} />
      ) : active.length === 0 ? (
        <Empty>{t("rev.empty")}</Empty>
      ) : (
        table(active, true)
      )}
      <form className="form-card" onSubmit={submit}>
        <h2>{t("rev.add")}</h2>
        <div className="form-grid">
          <label>
            {t("rev.plugin")}
            <input dir="ltr" required maxLength={128} value={f.plugin_id} onChange={(e) => setF({ ...f, plugin_id: e.target.value })} />
          </label>
          <label>
            {t("rev.versions")}
            <input dir="ltr" required maxLength={100} value={f.versions} onChange={(e) => setF({ ...f, versions: e.target.value })} />
          </label>
          <label>
            {t("rev.action")}
            <select value={f.action} onChange={(e) => setF({ ...f, action: e.target.value })}>
              {["warn", "disable", "delist"].map((a) => (
                <option key={a} value={a}>
                  {t(`action.${a}`)}
                </option>
              ))}
            </select>
          </label>
          <label>
            {t("rev.reason")}
            <input
              dir="ltr"
              required
              pattern="[a-z_]+"
              maxLength={40}
              value={f.reason_code}
              onChange={(e) => setF({ ...f, reason_code: e.target.value })}
            />
          </label>
          <label className="span2">
            {t("rev.key")}
            <input dir="ltr" maxLength={64} value={f.developer_key_id} onChange={(e) => setF({ ...f, developer_key_id: e.target.value })} />
          </label>
        </div>
        <button type="submit" disabled={add.busy}>
          {t("rev.submit")}
        </button>
        <Outcome {...add.res} />
      </form>
      {lifted.length > 0 && (
        <details className="lifted">
          <summary>
            {t("rev.lifted")} ({lifted.length})
          </summary>
          {table(lifted, false)}
        </details>
      )}
    </section>
  );
}

// ---- accounts and roles ------------------------------------------------------------------

interface AccountRow {
  id: string;
  email: string;
  display_name: string;
  status: string;
  created: string;
  roles: string[];
  mfa_reset_until: string | null;
}

const GRANTABLE = ["store_reviewer", "store_admin", "developer"];

function AccountCard({ a, onChange }: { a: AccountRow; onChange: () => void }) {
  const { t, lang, me } = useAdmin();
  const { res, busy, act } = useAct();
  const [role, setRole] = useState("store_reviewer");
  const [reason, setReason] = useState("");
  const run = (f: () => Promise<unknown>, done: (r: unknown) => string, intent: Intent) => void act(f, done, { what: a.email, ...intent }).then((ok) => ok && onChange());
  return (
    <li className="card account">
      <div className="card-head">
        <div>
          <strong>
            <bdi>{a.display_name || "—"}</bdi>
          </strong>
          <p className="muted small">
            <bdi dir="ltr">{a.email}</bdi> · <Ltr>{a.id}</Ltr>
          </p>
        </div>
        <span className={a.status === "active" ? "badge r-pass" : "badge r-block"}>{t(`acc.status.${a.status}`)}</span>
      </div>
      <p className="muted small">{t("acc.created", { date: whenText(lang, a.created) })}</p>
      <div className="role-row">
        <span className="small strong">{t("acc.roles")}</span>
        <ul className="chips">
          {a.roles.length === 0 && <li className="muted small">{t("acc.no_roles")}</li>}
          {a.roles.map((r) => (
            <li key={r} className="chip-role">
              {t(`role.${r}`)}
              {r !== "buyer" && !(r === "store_admin" && a.id === me.id) && (
                <button
                  type="button"
                  className="chip-x"
                  aria-label={t("acc.revoke_role", { role: t(`role.${r}`) })}
                  disabled={busy}
                  onClick={() => run(() => api("DELETE", `/v1/admin/roles/${a.id}/${r}`), () => t("acc.revoked"), { action: "role_revoke" })}
                >
                  ×
                </button>
              )}
            </li>
          ))}
        </ul>
      </div>
      <form
        className="inline-form"
        onSubmit={(e) => {
          e.preventDefault();
          run(() => api("POST", "/v1/admin/roles", { account: a.id, role }), () => t("acc.granted"), { action: "role_grant" });
        }}
      >
        <label>
          {t("acc.grant")}
          <select value={role} onChange={(e) => setRole(e.target.value)}>
            {GRANTABLE.filter((r) => !a.roles.includes(r)).map((r) => (
              <option key={r} value={r}>
                {t(`role.${r}`)}
              </option>
            ))}
          </select>
        </label>
        <button type="submit" disabled={busy || GRANTABLE.every((r) => a.roles.includes(r))}>
          {t("acc.grant_go")}
        </button>
      </form>
      {a.status === "active" && a.id !== me.id && (
        <div className="danger-zone">
          <label>
            {t("acc.suspend_reason")}
            <input value={reason} maxLength={200} onChange={(e) => setReason(e.target.value)} />
          </label>
          <div className="row-actions">
            <ConfirmButton
              label={t("acc.suspend")}
              danger
              disabled={busy}
              onConfirm={() => run(() => api("POST", `/v1/admin/accounts/${a.id}/suspend`, { reason: reason || undefined }), () => t("acc.suspended"), { action: "suspend" })}
            />
            {a.mfa_reset_until ? (
              <>
                <span className="small">{t("acc.mfa_pending", { date: whenText(lang, a.mfa_reset_until) })}</span>
                <button
                  type="button"
                  disabled={busy}
                  onClick={() => run(() => api("DELETE", `/v1/admin/accounts/${a.id}/mfa-reset`), () => t("acc.mfa_cancelled"), { action: "mfa_reset_cancel" })}
                >
                  {t("acc.mfa_cancel")}
                </button>
              </>
            ) : (
              <ConfirmButton
                label={t("acc.mfa_start")}
                disabled={busy}
                onConfirm={() =>
                  run(
                    () => api<{ completes_at: string }>("POST", `/v1/admin/accounts/${a.id}/mfa-reset`),
                    (r) => t("acc.mfa_started", { date: whenText(lang, (r as { completes_at: string }).completes_at) }),
                    { action: "mfa_reset_start" },
                  )
                }
              />
            )}
          </div>
        </div>
      )}
      <Outcome {...res} />
    </li>
  );
}

export function Accounts() {
  const { t } = useAdmin();
  const [f, setF, , changed] = useQueryState(
    { q: "", status: "all", role: "all", sort: "newest" },
    { status: ["all", "active", "suspended"], role: ["all", "store_admin", "store_reviewer", "developer", "buyer"], sort: ["newest", "oldest", "name"] },
  );
  const [q, setQ] = useState(f.q);
  const asked = f.q.trim().length >= 2 ? f.q.trim() : null;
  const { data, error, loading, reload } = useLoad<{ accounts: AccountRow[] }>(asked ? `/v1/admin/accounts?q=${encodeURIComponent(asked)}` : null);
  const found = data?.accounts ?? [];
  const accounts = found
    .filter((a) => (f.status === "all" || a.status === f.status) && (f.role === "all" || a.roles.includes(f.role)))
    .sort((a, b) =>
      f.sort === "name" ? (a.display_name || a.email).localeCompare(b.display_name || b.email) : byDate(f.sort)(a.created, b.created),
    );
  return (
    <section aria-labelledby="admin-h1">
      <SectionHead title={t("acc.title")} lead={t("acc.lead")} />
      <form
        className="search-form"
        role="search"
        onSubmit={(e) => {
          e.preventDefault();
          if (q.trim().length >= 2) {
            if (asked === q.trim()) reload();
            else setF({ q: q.trim() });
          }
        }}
      >
        <label>
          {t("acc.search")}
          <input type="search" dir="auto" value={q} onChange={(e) => setQ(e.target.value)} minLength={2} maxLength={120} />
        </label>
        <button type="submit" disabled={q.trim().length < 2}>
          {t("acc.search_go")}
        </button>
      </form>
      {!asked ? (
        <p className="muted small">{t("acc.search_short")}</p>
      ) : loading && !data ? (
        <Loading />
      ) : error ? (
        <LoadError error={error} retry={reload} />
      ) : (
        <>
          <FilterBar shown={accounts.length} total={found.length} changed={changed && (f.status !== "all" || f.role !== "all")} clear={() => setF({ status: "all", role: "all" })}>
            <Pick
              label={t("acc.filter_status")}
              value={f.status}
              onChange={(v) => setF({ status: v })}
              options={[["all", t("filter.all")], ...["active", "suspended"].map((x) => [x, t(`acc.status.${x}`)] as [string, string])]}
            />
            <Pick
              label={t("acc.filter_role")}
              value={f.role}
              onChange={(v) => setF({ role: v })}
              options={[["all", t("filter.all")], ...["store_admin", "store_reviewer", "developer", "buyer"].map((x) => [x, t(`role.${x}`)] as [string, string])]}
            />
            <Pick
              label={t("filter.sort")}
              value={f.sort}
              onChange={(v) => setF({ sort: v })}
              options={[
                ["newest", t("sort.newest")],
                ["oldest", t("sort.oldest")],
                ["name", t("sort.name")],
              ]}
            />
          </FilterBar>
          {accounts.length === 0 ? (
            <Empty>{t("acc.empty")}</Empty>
          ) : (
            <ul className="cards">
              {accounts.map((a) => (
                <AccountCard key={a.id} a={a} onChange={reload} />
              ))}
            </ul>
          )}
        </>
      )}
    </section>
  );
}

// ---- the tv.maktaba publisher ------------------------------------------------------------

interface Publisher {
  account: string;
  verified_at: string | null;
  lapsed_at: string | null;
  email?: string;
  display_name?: string;
  status?: string;
  plugins: number;
}

export function PublisherSection() {
  const { t, lang } = useAdmin();
  const { data, error, loading, reload } = useLoad<{ publisher: Publisher | null }>("/v1/admin/maktaba-publisher");
  const [account, setAccount] = useState("");
  const [reason, setReason] = useState("");
  const { res, busy, act } = useAct();
  const p = data?.publisher ?? null;
  return (
    <section aria-labelledby="admin-h1">
      <SectionHead title={t("pub.title")} lead={t("pub.lead")} />
      {loading && !data ? (
        <Loading />
      ) : error ? (
        <LoadError error={error} retry={reload} />
      ) : (
        <>
          <h2>{t("pub.current")}</h2>
          {p ? (
            <div className="card">
              <div className="card-head">
                <div>
                  <strong>
                    <bdi>{p.display_name || "—"}</bdi>
                  </strong>
                  <p className="muted small">
                    {p.email && <bdi dir="ltr">{p.email}</bdi>} · <Ltr>{p.account}</Ltr>
                  </p>
                </div>
                <span className="badge mark">
                  <bdi dir="ltr">tv.maktaba</bdi>
                </span>
              </div>
              <p className="small">
                {t("pub.plugins", { n: p.plugins })}
                {p.verified_at && <> · {t("pub.verified", { date: whenText(lang, p.verified_at) })}</>}
              </p>
            </div>
          ) : (
            <Empty>{t("pub.none")}</Empty>
          )}
          <form
            className="form-card"
            onSubmit={(e) => {
              e.preventDefault();
              const target = account.trim();
              void act(
                () =>
                  p
                    ? api("POST", "/v1/admin/maktaba-publisher/move", { account: target, reason: reason || undefined })
                    : api("POST", "/v1/admin/maktaba-publisher", { account: target }),
                () => t("pub.moved", { account: target }),
                { action: "publisher", what: target },
              ).then((ok) => {
                if (ok) {
                  setAccount("");
                  setReason("");
                  reload();
                }
              });
            }}
          >
            <h2>{t(p ? "pub.move" : "pub.set")}</h2>
            <label>
              {t("pub.account")}
              <input dir="ltr" required maxLength={64} value={account} onChange={(e) => setAccount(e.target.value)} />
            </label>
            {p && (
              <label>
                {t("pub.reason")}
                <input maxLength={200} value={reason} onChange={(e) => setReason(e.target.value)} />
              </label>
            )}
            <button type="submit" disabled={busy || !account.trim()}>
              {t(p ? "pub.move_go" : "pub.set_go")}
            </button>
            <Outcome {...res} />
          </form>
        </>
      )}
    </section>
  );
}

// ---- the audit log -----------------------------------------------------------------------

interface AuditRow {
  id: number;
  actor: string;
  action: string;
  target: string;
  at: string;
  ip_prefix: string;
  result: string;
}

export function Audit() {
  const { t } = useAdmin();
  const [before, setBefore] = useState<number | null>(null);
  const [pages, setPages] = useState<AuditRow[][]>([]);
  const path = `/v1/admin/audit${before ? `?before=${before}` : ""}`;
  const { data, error, loading, reload } = useLoad<{ rows: AuditRow[] }>(path);
  const [f, setF, clearF, changed] = useQueryState(
    // the action is any audited action, matched as text; the outcome and the sort only from their lists
    { q: "", action: "all", outcome: "all", sort: "newest" },
    { outcome: ["all", "ok", "refused"], sort: ["newest", "oldest"] },
  );
  // the page being fetched keeps showing until the next arrives: one row per id
  const all = useMemo(() => [...new Map([...pages.flat(), ...(data?.rows ?? [])].map((r) => [r.id, r])).values()], [pages, data]);
  const actions = useMemo(() => [...new Set(all.map((r) => r.action))].sort(), [all]);
  const rows = all
    .filter(
      (r) =>
        (!f.q || matches(`${r.actor} ${r.action} ${r.target} ${r.result}`, f.q)) &&
        (f.action === "all" || r.action === f.action) &&
        (f.outcome === "all" || (f.outcome === "ok") === (r.result === "ok" || r.result === "self_approved")),
    )
    .sort((a, b) => (f.sort === "oldest" ? a.id - b.id : b.id - a.id));
  const last = data?.rows.at(-1);
  const more = (data?.rows.length ?? 0) >= 200;
  return (
    <section aria-labelledby="admin-h1">
      <SectionHead
        title={t("audit.title")}
        lead={t("audit.lead")}
        actions={
          <button
            type="button"
            onClick={() => {
              setPages([]);
              if (before === null) reload();
              else setBefore(null);
            }}
          >
            {t("admin.refresh")}
          </button>
        }
      />
      <FilterBar shown={rows.length} total={all.length} changed={changed} clear={clearF}>
        <label className="filter">
          <span>{t("audit.filter")}</span>
          <input type="search" dir="ltr" value={f.q} onChange={(e) => setF({ q: e.target.value })} />
        </label>
        <Pick
          label={t("audit.action")}
          value={f.action}
          onChange={(v) => setF({ action: v })}
          options={[["all", t("filter.all")], ...[...new Set([...actions, ...(f.action === "all" ? [] : [f.action])])].map((a) => [a, a] as [string, string])]}
        />
        <Pick
          label={t("audit.outcome")}
          value={f.outcome}
          onChange={(v) => setF({ outcome: v })}
          options={[
            ["all", t("filter.all")],
            ["ok", t("audit.outcome_ok")],
            ["refused", t("audit.outcome_refused")],
          ]}
        />
        <Pick
          label={t("filter.sort")}
          value={f.sort}
          onChange={(v) => setF({ sort: v })}
          options={[
            ["newest", t("sort.newest")],
            ["oldest", t("sort.oldest")],
          ]}
        />
      </FilterBar>
      {error ? (
        <LoadError error={error} retry={reload} />
      ) : all.length === 0 && loading ? (
        <Loading />
      ) : rows.length === 0 ? (
        <Empty>{t("audit.empty")}</Empty>
      ) : (
        <>
          <div className="table-wrap">
            <table className="data audit">
              <thead>
                <tr>
                  <th scope="col">{t("audit.col_at")}</th>
                  <th scope="col">{t("audit.col_actor")}</th>
                  <th scope="col">{t("audit.col_action")}</th>
                  <th scope="col">{t("audit.col_target")}</th>
                  <th scope="col">{t("audit.col_result")}</th>
                </tr>
              </thead>
              <tbody>
                {rows.map((r) => (
                  <tr key={r.id} className={r.result === "ok" ? undefined : "refused"}>
                    <td data-label={t("audit.col_at")}>
                      <When iso={r.at} />
                    </td>
                    <td data-label={t("audit.col_actor")}>
                      <Ltr>{r.actor}</Ltr>
                    </td>
                    <td data-label={t("audit.col_action")}>
                      <Ltr>{r.action}</Ltr>
                    </td>
                    <td data-label={t("audit.col_target")} className="target">
                      <Ltr>{r.target}</Ltr>
                    </td>
                    <td data-label={t("audit.col_result")}>
                      <span className={r.result === "ok" ? "badge r-pass" : "badge r-warn"}>
                        <bdi dir="ltr">{r.result}</bdi>
                      </span>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </>
      )}
      {more && last ? (
        <button
          type="button"
          disabled={loading}
          onClick={() => {
            setPages((p) => [...p, data!.rows]);
            setBefore(last.id);
          }}
        >
          {loading ? t("admin.loading") : t("admin.older")}
        </button>
      ) : all.length > 0 && !loading ? (
        <p className="muted small">{t("audit.end")}</p>
      ) : null}
    </section>
  );
}
