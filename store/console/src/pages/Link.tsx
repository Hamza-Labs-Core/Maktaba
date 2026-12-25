// /link (story 54.15 §5): the admin types the code their home shows, sees the home's name,
// version and platform, and confirms (re-auth applies). The code is never in the URL.
import { type FormEvent, useState } from "react";
import { api } from "../api";
import { useShell } from "../App";
import { Go, Outcome, SectionHead } from "../portal/kit";
import { useReauth } from "./Auth";

export function Link() {
  const s = useShell();
  const { run, dialog } = useReauth();
  const [code, setCode] = useState("");
  const [home, setHome] = useState<{ name: string; server_version: string; platform: string } | null>(null);
  const [done, setDone] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const find = (e: FormEvent) => {
    e.preventDefault();
    setError("");
    setBusy(true);
    run(async () => setHome(await api("POST", "/v1/homes/link", { user_code: code })))
      .catch((err) => setError(s.errorText(err)))
      .finally(() => setBusy(false));
  };
  const confirm = () => {
    setBusy(true);
    run(async () => {
      await api("POST", "/v1/homes/link", { user_code: code, confirm: true });
      setDone(true);
    })
      .catch((err) => setError(s.errorText(err)))
      .finally(() => setBusy(false));
  };
  return (
    <section aria-labelledby="portal-h1">
      <SectionHead title={s.t("link.title")} lead={s.t("portal.link.lead")} />
      {dialog}
      {done ? (
        <div className="card">
          <p role="status" className="outcome ok">
            {s.t("link.done")}
          </p>
          <Go to="/account/homes" className="button-link">
            {s.t("portal.nav.homes")}
          </Go>
        </div>
      ) : (
        <div className="card link-card">
          <form onSubmit={find} className="inline-form">
            <label>
              {s.t("link.code")}
              <input
                className="code-input"
                value={code}
                onChange={(e) => {
                  setCode(e.target.value.toUpperCase());
                  setHome(null);
                }}
                autoComplete="off"
                spellCheck={false}
                dir="ltr"
                maxLength={9}
                placeholder="XXXX-XXXX"
                required
              />
            </label>
            <button type="submit" disabled={busy || !code.trim()}>
              {s.t("link.find")}
            </button>
          </form>
          <p className="muted small">{s.t("portal.link.where")}</p>
          {home && (
            <div className="found">
              <dl className="meta">
                <div>
                  <dt>{s.t("portal.link.home")}</dt>
                  <dd>
                    <bdi>{home.name || "—"}</bdi>
                  </dd>
                </div>
                <div>
                  <dt>{s.t("portal.link.version")}</dt>
                  <dd>
                    <bdi dir="ltr">{home.server_version}</bdi>
                  </dd>
                </div>
                <div>
                  <dt>{s.t("portal.link.platform")}</dt>
                  <dd>
                    <bdi dir="ltr">{home.platform}</bdi>
                  </dd>
                </div>
              </dl>
              <button type="button" className="primary" disabled={busy} onClick={confirm}>
                {s.t("link.confirm", { name: home.name || "—", version: home.server_version, platform: home.platform })}
              </button>
            </div>
          )}
          <Outcome ok={false} text={error} />
        </div>
      )}
    </section>
  );
}
