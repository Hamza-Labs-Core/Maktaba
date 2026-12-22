// One submission (story 54.16 §1: the report is shown to the developer): where it is, each
// check's result in words, the reviewer's question with a place to answer it, and the decision.
import { useEffect, useState } from "react";
import { ApiError, api } from "../api";
import { useShell } from "../App";
import { hasWord } from "../i18n";
import { useReauth } from "./Auth";

interface Check {
  id: string;
  result: string;
  code?: string;
  detail?: string;
  detail_ar?: string;
}

interface Data {
  id: string;
  plugin: string;
  version: string;
  status: string;
  decision: string;
  reasons: string;
  notes: string;
  question: string;
  report: { checks: Check[]; runner?: { c10: { toolchain?: string } } } | null;
}

/** How often a submission still being checked is read again. */
const POLL_MS = 15_000;

/** A code's words: its own, or its family's (`manifest_bad_id`: the manifest's). */
export function codeKey(code: string): string | null {
  for (const k of [`code.${code}`, `code.${code.split("_", 1)[0]}`]) if (hasWord(k)) return k;
  return null;
}

export function Submission({ id }: { id: string }) {
  const s = useShell();
  const { run, dialog } = useReauth();
  const [d, setD] = useState<Data | null>(null);
  const [answer, setAnswer] = useState("");
  const [error, setError] = useState("");
  const load = () =>
    api<Data>("GET", `/v1/submissions/${encodeURIComponent(id)}`).then(
      (r) => (setD(r), setError("")),
      (e) => setError(s.errorText(e)),
    );
  useEffect(() => {
    void load();
  }, [id]);
  const moving = d?.status === "checking";
  useEffect(() => {
    if (!moving) return;
    const t = setInterval(() => void load(), POLL_MS);
    return () => clearInterval(t);
  }, [moving, id]);

  const send = () =>
    run(async () => {
      try {
        await api("POST", `/v1/submissions/${encodeURIComponent(id)}/answer`, { answer: answer.trim() });
      } catch (e) {
        if (e instanceof ApiError && e.code === "reauth_required") throw e;
        setError(s.errorText(e)); // caught here: after the dialog no one else would show it
        return;
      }
      setAnswer("");
      await load();
    });

  const back = (
    <p>
      <a
        href="/developers"
        onClick={(e) => {
          e.preventDefault();
          s.go("/developers");
        }}
      >
        {s.t("dev.back")}
      </a>
    </p>
  );
  if (!d)
    return (
      <section>
        {back}
        {error && <p role="alert">{error}</p>}
      </section>
    );

  const reasons = JSON.parse(d.reasons || "[]") as string[];
  // the store's own faults say in their words that the same version may be sent again
  const mine = d.decision === "blocked" && !["runner_failed", "runner_timeout"].includes(reasons[0] ?? "");
  const toolchain = d.report?.runner?.c10.toolchain;
  return (
    <section>
      {back}
      <h1>
        <bdi dir="ltr">
          {d.plugin} {d.version}
        </bdi>
      </h1>
      <p>
        <span className={`badge st-${d.status}`}>{s.t(`status.${d.status}`)}</span>
      </p>
      {hasWord(`dev.sub.${d.status}`) && <p className="note">{s.t(`dev.sub.${d.status}`)}</p>}
      {mine && <p className="note">{s.t("dev.sub.blocked")}</p>}
      {error && <p role="alert">{error}</p>}
      {dialog}

      {d.status === "asked" && (
        <form
          onSubmit={(e) => {
            e.preventDefault();
            void send();
          }}
        >
          <h2>{s.t("dev.sub.question")}</h2>
          <p dir="auto" className="said">
            {d.question}
          </p>
          <label>
            {s.t("dev.sub.answer")}
            <textarea dir="auto" rows={4} maxLength={4000} required value={answer} onChange={(e) => setAnswer(e.target.value)} />
          </label>
          <button type="submit" disabled={!answer.trim()}>
            {s.t("dev.sub.send")}
          </button>
        </form>
      )}

      {d.status === "rejected" && d.decision !== "blocked" && (
        <>
          <h2>{s.t("dev.sub.why")}</h2>
          <ul>
            {reasons.map((r) => (
              <li key={r}>{s.t(`reason.${r}`)}</li>
            ))}
          </ul>
          {d.notes && (
            <p dir="auto" className="said">
              {d.notes}
            </p>
          )}
        </>
      )}

      {d.report && (
        <>
          <h2>{s.t("dev.sub.checks")}</h2>
          <ul className="checks">
            {d.report.checks.map((c, n) => {
              const words = c.code ? codeKey(c.code) : null;
              const own = s.lang === "ar" ? c.detail_ar : undefined;
              return (
                <li key={n}>
                  <span className={`badge r-${c.result}`}>{s.t(`result.${c.result}`)}</span>
                  <div>
                    <strong>{s.t(`check.${c.id}`)}</strong> <code dir="ltr">{c.id}</code>
                    {words && <p>{s.t(words)}</p>}
                    {own ? (
                      <p className="note">{own}</p>
                    ) : (
                      c.detail &&
                      c.result !== "pass" && (
                        <pre dir="ltr" lang="en">
                          {c.detail}
                        </pre>
                      )
                    )}
                    {c.id === "C10" && toolchain && (
                      <p className="note">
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
  );
}
