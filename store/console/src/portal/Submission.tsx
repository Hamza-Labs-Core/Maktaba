// One submission (story 54.16 §1: the report is shown to the developer): where it is, a
// timeline, each check's result in words, the reviewer's question with a place to answer it,
// and the decision with its reasons. A submission still being checked is read again on its own.
import { type FormEvent, useEffect, useState } from "react";
import { ApiError, api } from "../api";
import { useShell } from "../App";
import { hasWord } from "../i18n";
import { checkGuidance, reasonGuidance, type Guidance } from "../guidance";
import { useReauth } from "../pages/Auth";
import { Flash, Go, LoadError, Loading, Ltr, Outcome, SubPill, When, phaseOf, useDev, useLoad, Pid } from "./kit";

interface Check {
  id: string;
  result: string;
  code?: string;
  detail?: string;
  detail_ar?: string;
}

export interface SubmissionData {
  id: string;
  plugin: string;
  version: string;
  status: string;
  decision: string;
  reasons: string;
  notes: string;
  question: string;
  answer?: string;
  created?: string;
  checking_at?: string | null;
  checked_at?: string | null;
  asked_at?: string | null;
  decided_at?: string | null;
  /** for a replaced version: the one that replaced it (web/supersede.ts) */
  superseded_by?: { id: string; version: string } | null;
  /** the versions this one replaced, with any question the reviewer had asked of them */
  replaced?: { id: string; version: string; question: string; answer: string }[];
  report: { checks: Check[]; runner?: { c10: { toolchain?: string } } } | null;
}

/** How often a submission still being checked is read again. */
const POLL_MS = 15_000;

/** A code's words: its own, or its family's (`manifest_bad_id`: the manifest's). */
export function codeKey(code: string): string | null {
  for (const k of [`code.${code}`, `code.${code.split("_", 1)[0]}`]) if (hasWord(k)) return k;
  return null;
}

const ORDER: Record<string, number> = { block: 0, warn: 1, pending: 2, skip: 3, pass: 4 };

const parse = (s: string | undefined): string[] => {
  try {
    const v = JSON.parse(s || "[]") as unknown;
    return Array.isArray(v) ? (v as string[]) : [];
  } catch {
    return [];
  }
};

type Step = { key: string; at?: string | null; state: "done" | "now" | "later" | "bad"; params?: Record<string, string> };

/** The submission's way through the store, as far as it went, and what comes next. */
export function timelineOf(d: SubmissionData, phase: string): Step[] {
  const st = d.status;
  const after = (...ss: string[]) => ss.includes(st);
  const steps: Step[] = [{ key: "submitted", at: d.created, state: "done" }];
  steps.push({
    key: "checks",
    at: d.checked_at ?? d.checking_at,
    state: st === "uploading" ? "later" : st === "checking" ? "now" : d.decision === "blocked" ? "bad" : "done",
  });
  if (d.replaced?.length) steps.push({ key: "replaced", state: "done", params: { versions: d.replaced.map((r) => r.version).join(", ") } });
  if (d.asked_at || d.question) {
    steps.push({ key: "asked", at: d.asked_at, state: st === "asked" ? "now" : "done" });
    if (st !== "asked") steps.push({ key: "answered", state: "done" });
  }
  if (d.decision !== "blocked")
    steps.push({ key: "review", state: after("in_review") ? "now" : after("approved", "rejected", "superseded") ? "done" : "later", at: undefined });
  if (st === "rejected") steps.push({ key: d.decision === "blocked" ? "stopped" : "rejected", at: d.decided_at, state: "bad" });
  else if (st === "withdrawn") steps.push({ key: "withdrawn", at: d.decided_at, state: "bad" });
  else if (st === "superseded")
    steps.push({ key: d.superseded_by ? "superseded_by" : "superseded", at: d.decided_at, state: "done", params: { version: d.superseded_by?.version ?? "" } });
  else {
    steps.push({ key: "approved", at: d.decided_at, state: st === "approved" ? "done" : "later" });
    steps.push({ key: "published", state: phase === "published" ? "done" : st === "approved" ? "now" : "later" });
  }
  return steps;
}

export function Submission({ id }: { id: string }) {
  const s = useShell();
  const dev = useDev();
  const { run, dialog } = useReauth();
  const { data: d, error, loading, reload } = useLoad<SubmissionData>(`/v1/submissions/${encodeURIComponent(id)}`);
  const [answer, setAnswer] = useState("");
  const [res, setRes] = useState({ ok: true, text: "" });
  const [sending, setSending] = useState(false);

  const moving = d?.status === "checking" || d?.status === "uploading";
  useEffect(() => {
    if (!moving) return;
    const t = setInterval(() => void reload(), POLL_MS);
    return () => clearInterval(t);
  }, [moving, reload]);

  const back = (
    <Go to="/developers/submissions" className="back">
      <span aria-hidden="true">{s.lang === "ar" ? "→" : "←"}</span> {s.t("portal.subs.back")}
    </Go>
  );
  if (loading && !d)
    return (
      <section>
        {back}
        <Loading />
      </section>
    );
  if (!d)
    return (
      <section>
        {back}
        <LoadError error={error} retry={() => void reload()} />
      </section>
    );

  const send = (e: FormEvent) => {
    e.preventDefault();
    setSending(true);
    setRes({ ok: true, text: "" });
    void run(async () => {
      try {
        await api("POST", `/v1/submissions/${encodeURIComponent(id)}/answer`, { answer: answer.trim() });
      } catch (err) {
        if (err instanceof ApiError && err.code === "reauth_required") throw err;
        setRes({ ok: false, text: s.errorText(err) }); // caught here: after the dialog no one else would show it
        return;
      }
      setAnswer("");
      setRes({ ok: true, text: s.t("portal.sub.answered") });
      await reload();
      void dev.reload();
    }).finally(() => setSending(false));
  };

  const phase = phaseOf(d, dev.data?.plugins);
  const reasons = parse(d.reasons);
  const blocked = d.decision === "blocked";
  // the store's own faults say in their words that the same version may be sent again
  const mine = blocked && !["runner_failed", "runner_timeout"].includes(reasons[0] ?? "");
  const toolchain = d.report?.runner?.c10.toolchain;
  const checks = [...(d.report?.checks ?? [])].sort((a, b) => (ORDER[a.result] ?? 5) - (ORDER[b.result] ?? 5));
  const count = (r: string) => checks.filter((c) => c.result === r).length;
  const steps = timelineOf(d, phase);

  return (
    <article className="submission" aria-labelledby="portal-h1">
      {back}
      <Flash />
      <header className="sub-head">
        <h1 tabIndex={-1} id="portal-h1">
          <bdi dir="ltr">
            <Pid id={d.plugin} /> <span className="ver">{d.version}</span>
          </bdi>
        </h1>
        <p className="tags">
          <SubPill phase={phase} by={d.superseded_by?.version} />
          {count("block") > 0 && <span className="badge r-block">{s.t("portal.sub.n_blocked", { n: count("block") })}</span>}
        </p>
        {hasWord(`dev.sub.${d.status}`) && <p className="muted lead">{s.t(`dev.sub.${d.status}`)}</p>}
        {phase === "approved" && <p className="muted lead">{s.t("portal.sub.approved_note")}</p>}
        {phase === "published" && <p className="muted lead">{s.t("portal.sub.published_note")}</p>}
        {mine && <p className="warn-box">{s.t("dev.sub.blocked")}</p>}
        {blocked && !mine && reasons[0] && <p className="warn-box">{s.t(`code.${reasons[0]}`)}</p>}
      </header>

      {dialog}

      <div className="sub-grid">
        <div className="evidence">
          {d.status === "rejected" && !blocked && (
            <section aria-labelledby="h-why" className="rejected">
              <h2 id="h-why">{s.t("dev.sub.why")}</h2>
              {reasons.length > 0 && (
                <ul className="guides reasons">
                  {reasons.map((r) => {
                    const g = reasonGuidance(r, s.lang);
                    return (
                      <li key={r}>
                        <p className="guide-label">
                          <strong>{g ? g.label : hasWord(`reason.${r}`) ? s.t(`reason.${r}`) : <Ltr>{r}</Ltr>}</strong>
                        </p>
                        {g && <GuideText g={g} />}
                      </li>
                    );
                  })}
                </ul>
              )}
              {d.notes && (
                <>
                  <h3>{s.t("portal.sub.reviewer_notes")}</h3>
                  <p dir="auto" className="said">
                    {d.notes}
                  </p>
                </>
              )}
              <p className="muted small">{s.t("portal.sub.rejected_next")}</p>
            </section>
          )}

          {d.status === "superseded" && d.superseded_by && (
            <p className="muted">
              {s.t("portal.sub.superseded")}{" "}
              <Go to={`/developers/submissions/${d.superseded_by.id}`}>
                <bdi dir="ltr">{d.superseded_by.version}</bdi>
              </Go>
            </p>
          )}

          {d.replaced?.some((r) => r.question) && (
            <section aria-labelledby="h-replaced-qa">
              <h2 id="h-replaced-qa">{s.t("portal.sub.replaced_question")}</h2>
              {d.replaced
                .filter((r) => r.question)
                .map((r) => (
                  <div key={r.id}>
                    <p className="small muted">
                      <bdi dir="ltr">{r.version}</bdi>
                    </p>
                    <p dir="auto" className="said">
                      {r.question}
                    </p>
                    {r.answer && (
                      <p dir="auto" className="said mine">
                        {r.answer}
                      </p>
                    )}
                  </div>
                ))}
            </section>
          )}

          {(d.question || d.answer) && d.status !== "asked" && (
            <section aria-labelledby="h-qa">
              <h2 id="h-qa">{s.t("dev.sub.question")}</h2>
              <p dir="auto" className="said">
                {d.question}
              </p>
              {d.answer && (
                <>
                  <h3>{s.t("dev.sub.answer")}</h3>
                  <p dir="auto" className="said mine">
                    {d.answer}
                  </p>
                </>
              )}
            </section>
          )}

          <section aria-labelledby="h-checks">
            <h2 id="h-checks">{s.t("dev.sub.checks")}</h2>
            {!d.report ? (
              <p className="admin-state">
                {moving && <span className="spinner" aria-hidden="true" />}
                {s.t(moving ? "portal.sub.checks_running" : "portal.sub.checks_none")}
              </p>
            ) : (
              <>
                <ul className="check-sum">
                  {(["block", "warn", "pending", "pass", "skip"] as const)
                    .filter((r) => count(r) > 0)
                    .map((r) => (
                      <li key={r} className={`badge r-${r}`}>
                        <span className="dot" aria-hidden="true" />
                        {s.t(`portal.sub.sum_${r}`, { n: count(r) })}
                      </li>
                    ))}
                </ul>
                <ul className="checks">
                  {checks.map((c, n) => {
                    const g = c.code ? checkGuidance(c.code, s.lang) : null;
                    const words = !g && c.code ? codeKey(c.code) : null;
                    const own = s.lang === "ar" ? c.detail_ar : undefined;
                    const name = hasWord(`check.${c.id}`) ? s.t(`check.${c.id}`) : c.id;
                    const shown = c.result !== "pass" && (own || c.detail);
                    return (
                      <li key={n} className={`c-${c.result}`}>
                        <span className={`badge r-${c.result}`}>{s.t(`result.${c.result}`)}</span>
                        <div>
                          <p className="check-id">
                            <strong>{g ? g.label : name}</strong>{" "}
                            <span className="muted small">
                              {g && (
                                <>
                                  <span>{name}</span> ·{" "}
                                </>
                              )}
                              <Ltr>{c.id}</Ltr>
                            </span>
                          </p>
                          {g && c.result !== "pass" && <GuideText g={g} />}
                          {words && <p>{s.t(words)}</p>}
                          {shown && (
                            <div className="guide-evidence">
                              <p className="note small">{g?.evidence ?? s.t("portal.guide.evidence")}</p>
                              {own ? (
                                <p className="note">{own}</p>
                              ) : (
                                <pre dir="ltr" lang="en">
                                  {c.detail}
                                </pre>
                              )}
                            </div>
                          )}
                          {c.id === "C10" && toolchain && (
                            <p className="note small">
                              {s.t("dev.sub.toolchain")} <bdi dir="ltr">{toolchain}</bdi>
                            </p>
                          )}
                          {c.code && (
                            <p className="note small">
                              {s.t("dev.sub.code")} <code dir="ltr">{c.code}</code>
                            </p>
                          )}
                        </div>
                      </li>
                    );
                  })}
                </ul>
              </>
            )}
          </section>
        </div>

        <aside className="decision" aria-labelledby="h-where">
          {d.status === "asked" ? (
            <form onSubmit={send} className="answer">
              <h2 id="h-where">{s.t("dev.sub.question")}</h2>
              <p dir="auto" className="said">
                {d.question}
              </p>
              <label>
                {s.t("dev.sub.answer")}
                <textarea dir="auto" rows={5} maxLength={4000} required value={answer} onChange={(e) => setAnswer(e.target.value)} />
              </label>
              <p className="muted small">{s.t("portal.sub.answer_help")}</p>
              <button type="submit" className="wide" disabled={!answer.trim() || sending}>
                {sending ? s.t("portal.working") : s.t("dev.sub.send")}
              </button>
              <Outcome {...res} />
            </form>
          ) : (
            <>
              <h2 id="h-where">{s.t("portal.sub.timeline")}</h2>
              <Outcome {...res} />
            </>
          )}
          <ol className="timeline" aria-label={s.t("portal.sub.timeline")}>
            {steps.map((x) => (
              <li key={x.key} className={`t-${x.state}`} aria-current={x.state === "now" ? "step" : undefined}>
                <span className="t-mark" aria-hidden="true" />
                <div>
                  <p className="strong">{s.t(`portal.tl.${x.key}`, x.params)}</p>
                  {x.at ? (
                    <p className="muted small">
                      <When iso={x.at} time />
                    </p>
                  ) : x.state === "now" ? (
                    <p className="muted small">{s.t("portal.tl.now")}</p>
                  ) : null}
                </div>
              </li>
            ))}
          </ol>
          {phase === "published" && (
            <p>
              <a className="button-link" href={`${s.lang === "ar" ? "/ar" : ""}/p/${d.plugin}`}>
                {s.t("portal.plugins.view")}
              </a>
            </p>
          )}
          {(d.status === "rejected" || phase === "published") && (
            <p>
              <Go to="/developers/submit" className="button-link">
                {s.t("portal.sub.submit_next")}
              </Go>
            </p>
          )}
        </aside>
      </div>
    </article>
  );
}

/** What a check or reason means and what the developer can do about it. */
function GuideText({ g }: { g: Guidance }) {
  const s = useShell();
  return (
    <>
      <p className="guide-means">{g.means}</p>
      <p className="guide-todo">
        <strong>{s.t("portal.guide.todo")}</strong> {g.todo}
      </p>
    </>
  );
}
