// The developer agreement: becoming a developer is accepting it, and a new version asks again
// before the next submission (re-auth applies).
import { useState } from "react";
import { api } from "../api";
import { useShell } from "../App";
import { useReauth } from "../pages/Auth";
import { Go, Outcome, Pill, SectionHead, useDev } from "./kit";

export function Agreement() {
  const s = useShell();
  const dev = useDev();
  const d = dev.data!;
  const { run, dialog } = useReauth();
  const [agree, setAgree] = useState(false);
  const [busy, setBusy] = useState(false);
  const [res, setRes] = useState({ ok: true, text: "" });
  const isDev = s.me!.roles.includes("developer") && !!d.developer;
  const current = isDev && d.developer!.agreement_version === d.agreement_current;
  const suspended = d.developer?.status && d.developer.status !== "active";

  const accept = () => {
    setBusy(true);
    setRes({ ok: true, text: "" });
    void run(async () => {
      await api("POST", "/v1/developers", { agreement_version: d.agreement_current });
      await s.reload();
      await dev.reload();
      setRes({ ok: true, text: s.t("portal.agreement.accepted_now", { version: d.agreement_current }) });
    })
      .catch((e) => setRes({ ok: false, text: s.errorText(e) }))
      .finally(() => setBusy(false));
  };

  return (
    <section aria-labelledby="portal-h1">
      <SectionHead title={s.t("portal.nav.agreement")} lead={s.t("portal.agreement.lead")} />
      {dialog}
      <div className="card agreement">
        <div className="card-head">
          <h2>{s.t("portal.agreement.version", { version: d.agreement_current })}</h2>
          {suspended ? (
            <Pill status="suspended" label={s.t(`portal.agreement.dev_${d.developer!.status}`)} />
          ) : current ? (
            <Pill status="verified" label={s.t("portal.agreement.accepted")} />
          ) : (
            <Pill status="pending" label={s.t(isDev ? "portal.agreement.new" : "portal.agreement.not_yet")} />
          )}
        </div>
        {isDev && !current && <p className="warn-box">{s.t("dev.agreement.new")}</p>}
        <ul className="plain bullets">
          <li>{s.t("portal.agreement.p1")}</li>
          <li>{s.t("portal.agreement.p2")}</li>
          <li>{s.t("portal.agreement.p3")}</li>
          <li>{s.t("portal.agreement.p4")}</li>
        </ul>
        {!current && !suspended && (
          <form
            onSubmit={(e) => {
              e.preventDefault();
              if (agree) accept();
            }}
          >
            <label>
              <input type="checkbox" checked={agree} onChange={(e) => setAgree(e.target.checked)} />
              {s.t("dev.agreement", { version: d.agreement_current })}
            </label>
            <button type="submit" disabled={!agree || busy || !s.me!.email_verified}>
              {s.t(isDev ? "portal.agreement.accept" : "dev.become")}
            </button>
            {!s.me!.email_verified && <p className="muted small">{s.t("account.unverified")}</p>}
          </form>
        )}
        <Outcome {...res} />
        {current && (
          <p className="muted small">
            {s.t("portal.agreement.next")} <Go to="/developers">{s.t("portal.nav.overview")}</Go>
          </p>
        )}
      </div>
    </section>
  );
}
