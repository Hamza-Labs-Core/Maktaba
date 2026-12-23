// The account: its email and roles, sign-in factors (passkeys, an authenticator app, recovery
// codes), sessions with sign out; and, a section of its own, linked homes and purchases (each can
// move to another linked home: twice a year, after re-authentication; story 54.19 §6).
import { type FormEvent, useState } from "react";
import { api, createPasskey } from "../api";
import { useShell } from "../App";
import { useReauth } from "../pages/Auth";
import { ConfirmButton, Copy, Empty, Go, LoadError, Loading, Outcome, Pill, SectionHead, When, useLoad, Pid } from "./kit";

type Result = { ok: boolean; text: string };

function useAct() {
  const s = useShell();
  const { run, dialog } = useReauth();
  const [res, setRes] = useState<Result>({ ok: true, text: "" });
  const [busy, setBusy] = useState(false);
  const act = (f: () => Promise<string | void>) => {
    setBusy(true);
    setRes({ ok: true, text: "" });
    return run(async () => {
      const done = await f();
      if (done) setRes({ ok: true, text: done });
    })
      .catch((e) => setRes({ ok: false, text: s.errorText(e) }))
      .finally(() => setBusy(false));
  };
  return { act, res, busy, dialog };
}

export function Security() {
  const s = useShell();
  const me = s.me!;
  const { act, res, busy, dialog } = useAct();
  const [totp, setTotp] = useState<{ setup_id: string; secret: string; otpauth: string } | null>(null);
  const [code, setCode] = useState("");
  const [recovery, setRecovery] = useState<string[] | null>(null);
  const passkeys = me.factors.filter((f) => f.kind === "passkey");
  const apps = me.factors.filter((f) => f.kind === "totp");
  const staff = me.roles.includes("store_admin") || me.roles.includes("store_reviewer");
  const roles = [
    me.roles.includes("store_admin") && s.t("role.store_admin"),
    !me.roles.includes("store_admin") && me.roles.includes("store_reviewer") && s.t("role.store_reviewer"),
    me.roles.includes("developer") && s.t("role.developer"),
  ].filter(Boolean) as string[];

  const remove = (id: string) =>
    act(async () => {
      await api("DELETE", `/v1/mfa/${id}`);
      await s.reload();
      return s.t("portal.security.removed");
    });
  const addPasskey = () =>
    act(async () => {
      const o = await api<{ challenge_id: string; publicKey: Parameters<typeof createPasskey>[0] }>("POST", "/v1/mfa/passkey/options");
      const r = await api<{ recovery_codes?: string[] }>("POST", "/v1/mfa/passkey", { challenge_id: o.challenge_id, credential: await createPasskey(o.publicKey) });
      setRecovery(r.recovery_codes ?? null);
      await s.reload();
      return s.t("portal.security.passkey_added");
    });
  const confirmTotp = (e: FormEvent) => {
    e.preventDefault();
    void act(async () => {
      const r = await api<{ recovery_codes?: string[] }>("POST", "/v1/mfa/totp/confirm", { setup_id: totp!.setup_id, code });
      setTotp(null);
      setCode("");
      setRecovery(r.recovery_codes ?? null);
      await s.reload();
      return s.t("portal.security.app_added");
    });
  };
  const signOut = (everywhere: boolean) =>
    act(async () => {
      await api("POST", "/v1/sessions/end", everywhere ? { everywhere: true } : {});
      await s.reload();
      s.go("/signin");
    });

  const factorRow = (f: (typeof me.factors)[number]) => (
    <li key={f.id} className="factor">
      <div>
        <p className="strong">
          <bdi>{f.name || s.t(f.kind === "passkey" ? "portal.security.passkey" : "portal.security.app")}</bdi>
        </p>
        <p className="muted small">
          {s.t("portal.security.added")} <When iso={f.added} /> · {s.t("portal.security.last_used")}{" "}
          {f.last_used ? <When iso={f.last_used} /> : s.t("portal.security.never")}
        </p>
      </div>
      <ConfirmButton danger disabled={busy} label={s.t("account.factor.remove")} confirmLabel={s.t("portal.security.remove_confirm")} onConfirm={() => remove(f.id)} />
    </li>
  );

  return (
    <section aria-labelledby="portal-h1">
      <SectionHead title={s.t("portal.nav.security")} lead={s.t("portal.security.lead")} />
      {dialog}
      <Outcome {...res} />

      <div className="card account-card">
        <dl className="meta">
          <div>
            <dt>{s.t("signin.email")}</dt>
            <dd>
              <bdi dir="ltr">{me.email}</bdi> {me.email_verified ? <Pill status="verified" label={s.t("portal.security.email_ok")} /> : <Pill status="pending" label={s.t("portal.security.email_todo")} />}
            </dd>
          </div>
          {me.display_name && (
            <div>
              <dt>{s.t("signup.name")}</dt>
              <dd>
                <bdi>{me.display_name}</bdi>
              </dd>
            </div>
          )}
          {roles.length > 0 && (
            <div>
              <dt>{s.t("account.roles")}</dt>
              <dd>{roles.join(s.t("list.sep"))}</dd>
            </div>
          )}
        </dl>
        {!me.email_verified && <p className="warn-box small">{s.t("account.unverified")}</p>}
        {staff && <p className="muted small">{s.t("portal.security.staff_passkey")}</p>}
      </div>

      {me.factors.length === 0 && <p className="warn-box">{s.t("dev.mfa")}</p>}

      <section aria-labelledby="h-passkeys" className="block">
        <div className="card-head">
          <h2 id="h-passkeys">{s.t("portal.security.passkeys")}</h2>
          <button type="button" className="primary" disabled={busy} onClick={() => void addPasskey()}>
            {s.t("account.passkey.add")}
          </button>
        </div>
        <p className="muted small">{s.t("portal.security.passkeys_why")}</p>
        {passkeys.length === 0 ? <Empty>{s.t("portal.security.no_passkeys")}</Empty> : <ul className="factors">{passkeys.map(factorRow)}</ul>}
      </section>

      <section aria-labelledby="h-app" className="block">
        <div className="card-head">
          <h2 id="h-app">{s.t("portal.security.second")}</h2>
          {!totp && (
            <button
              type="button"
              disabled={busy}
              onClick={() =>
                void act(async () => {
                  setTotp(await api("POST", "/v1/mfa/totp/begin"));
                })
              }
            >
              {s.t("account.totp.add")}
            </button>
          )}
        </div>
        <p className="muted small">{s.t("portal.security.second_why")}</p>
        {apps.length > 0 ? <ul className="factors">{apps.map(factorRow)}</ul> : !totp && <Empty>{s.t("portal.security.no_app")}</Empty>}
        {totp && (
          <form className="form-card" onSubmit={confirmTotp}>
            <p>{s.t("account.totp.secret")}</p>
            <p className="mono-row">
              <code dir="ltr" className="mono secret">
                {totp.secret}
              </code>
              <Copy value={totp.secret} label={s.t("portal.security.secret")} />
            </p>
            <label>
              {s.t("portal.security.code")}
              <input inputMode="numeric" value={code} onChange={(e) => setCode(e.target.value)} autoComplete="one-time-code" dir="ltr" maxLength={8} required />
            </label>
            <button type="submit" disabled={busy || code.trim().length < 6}>
              {s.t("account.totp.confirm")}
            </button>
            <button type="button" onClick={() => setTotp(null)}>
              {s.t("portal.cancel")}
            </button>
          </form>
        )}
      </section>

      {recovery && (
        <div className="recovery card" role="status">
          <p className="strong">{s.t("account.recovery")}</p>
          <ul className="codes" dir="ltr">
            {recovery.map((c) => (
              <li key={c}>
                <code>{c}</code>
              </li>
            ))}
          </ul>
          <Copy value={recovery.join("\n")} label={s.t("portal.security.codes")} />
        </div>
      )}

      <section aria-labelledby="h-sessions" className="block">
        <h2 id="h-sessions">{s.t("account.sessions")}</h2>
        <table className="dtable">
          <caption className="visually-hidden">{s.t("account.sessions")}</caption>
          <thead>
            <tr>
              <th scope="col" className="c-main">
                {s.t("portal.col.device")}
              </th>
              <th scope="col">{s.t("portal.col.signed_in")}</th>
              <th scope="col">{s.t("portal.col.last_seen")}</th>
            </tr>
          </thead>
          <tbody>
            {me.sessions.map((x) => (
              <tr key={x.id}>
                <td className="c-main">
                  <bdi className="device">{x.device || "—"}</bdi> {x.current && <Pill status="active" label={s.t("account.session.current")} />}
                </td>
                <td data-label={s.t("portal.col.signed_in")}>
                  <When iso={x.created} />
                </td>
                <td data-label={s.t("portal.col.last_seen")}>
                  <When iso={x.last_seen} time />
                </td>
              </tr>
            ))}
          </tbody>
        </table>
        <div className="row-actions start">
          <button type="button" disabled={busy} onClick={() => void signOut(false)}>
            {s.t("nav.signout")}
          </button>
          <ConfirmButton danger disabled={busy} label={s.t("account.signout.everywhere")} onConfirm={() => signOut(true)} />
        </div>
      </section>
    </section>
  );
}

// ---- homes and purchases ---------------------------------------------------------------

interface Home {
  id: string;
  name: string;
  server_version: string;
  platform: string;
  linked_at: string;
}

interface Purchase {
  id: string;
  plugin_id: string;
  product: "one_time" | "yearly";
  home_id: string;
  home_name: string;
  home_linked: boolean;
  status: string;
  moves_left: number;
  next_move_at: string | null;
}

export function Homes() {
  const s = useShell();
  const { act, res, busy, dialog } = useAct();
  const homes = useLoad<{ homes: Home[] }>("/v1/homes");
  const purchases = useLoad<{ purchases: Purchase[] }>("/v1/purchases");
  const [moveTo, setMoveTo] = useState<Record<string, string>>({});
  const hs = homes.data?.homes ?? [];

  return (
    <section aria-labelledby="portal-h1">
      <SectionHead
        title={s.t("portal.nav.homes")}
        lead={s.t("portal.homes.lead")}
        actions={
          <Go to="/link" className="button-link">
            {s.t("nav.link")}
          </Go>
        }
      />
      {dialog}
      <Outcome {...res} />

      <section aria-labelledby="h-homes" className="block">
        <h2 id="h-homes">{s.t("account.homes")}</h2>
        {homes.loading && !homes.data ? (
          <Loading />
        ) : homes.error && !homes.data ? (
          <LoadError error={homes.error} retry={() => void homes.reload()} />
        ) : hs.length === 0 ? (
          <Empty action={<Go to="/link">{s.t("nav.link")}</Go>}>{s.t("account.homes.none")}</Empty>
        ) : (
          <ul className="cards">
            {hs.map((h) => (
              <li key={h.id} className="card">
                <div className="card-head">
                  <p className="strong">
                    <bdi>{h.name || h.id}</bdi>
                  </p>
                  <ConfirmButton
                    danger
                    disabled={busy}
                    label={s.t("account.home.unlink")}
                    onConfirm={() =>
                      act(async () => {
                        await api("DELETE", `/v1/homes/${h.id}`);
                        await homes.reload();
                        return s.t("portal.homes.unlinked");
                      })
                    }
                  />
                </div>
                <p className="muted small">
                  <bdi dir="ltr">{h.server_version}</bdi> · <bdi dir="ltr">{h.platform}</bdi> · {s.t("portal.homes.linked")} <When iso={h.linked_at} />
                </p>
              </li>
            ))}
          </ul>
        )}
      </section>

      <section aria-labelledby="h-purchases" className="block">
        <h2 id="h-purchases">{s.t("account.purchases")}</h2>
        {purchases.loading && !purchases.data ? (
          <Loading />
        ) : purchases.error && !purchases.data ? (
          <LoadError error={purchases.error} retry={() => void purchases.reload()} />
        ) : (purchases.data?.purchases ?? []).length === 0 ? (
          <Empty>{s.t("account.purchases.none")}</Empty>
        ) : (
          <ul className="cards">
            {purchases.data!.purchases.map((p) => {
              const targets = hs.filter((h) => h.id !== p.home_id);
              const to = moveTo[p.id] ?? targets[0]?.id ?? "";
              return (
                <li key={p.id} className="card">
                  <div className="card-head">
                    <bdi dir="ltr">
                      <Pid id={p.plugin_id} />
                    </bdi>
                    <span className="tags">
                      <span className="badge">{s.t(`portal.homes.product_${p.product}`)}</span>
                      {p.status !== "paid" && <Pill status="suspended" label={s.t(`account.purchase.status.${p.status}`)} />}
                    </span>
                  </div>
                  <p className="small">
                    {s.t("account.purchase.on", { home: p.home_name || p.home_id })}
                    {!p.home_linked && <> {s.t("account.purchase.unlinked")}</>}
                  </p>
                  {p.moves_left > 0 && targets.length > 0 && (
                    <div className="inline-form">
                      <label>
                        {s.t("account.purchase.move_to")}
                        <select value={to} onChange={(e) => setMoveTo({ ...moveTo, [p.id]: e.target.value })}>
                          {targets.map((h) => (
                            <option key={h.id} value={h.id}>
                              {h.name || h.id}
                            </option>
                          ))}
                        </select>
                      </label>
                      <button
                        type="button"
                        disabled={busy}
                        onClick={() =>
                          void act(async () => {
                            await api("POST", `/v1/purchases/${p.id}/move`, { home_id: to });
                            await purchases.reload();
                            return s.t("account.purchase.moved");
                          })
                        }
                      >
                        {s.t("account.purchase.move")}
                      </button>
                      <span className="muted small">{s.t("account.purchase.moves_left", { n: p.moves_left })}</span>
                    </div>
                  )}
                  {p.next_move_at && (
                    <p className="muted small">{s.t("account.purchase.next_move", { date: new Date(p.next_move_at).toLocaleDateString(s.lang) })}</p>
                  )}
                </li>
              );
            })}
          </ul>
        )}
      </section>
    </section>
  );
}
