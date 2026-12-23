// The portal's first page: where the developer's setup is (the next step called out), what
// waits for them, their recent submissions and their plugins with the version homes install.
import { useShell } from "../App";
import { byNewest } from "../lists";
import { Empty, Go, Ltr, Pill, SectionHead, SubPill, When, nameOf, phaseOf, setupOf, useDev, Pid } from "./kit";

const STEP_PATH = {
  agreement: "/developers/agreement",
  factor: "/account",
  key: "/developers/keys",
  prefix: "/developers/prefixes",
} as const;

export function Overview() {
  const s = useShell();
  const { data: d } = useDev();
  const me = s.me!;
  const setup = setupOf(d, me.factors.length, me.roles);
  const subs = [...(d?.submissions ?? [])].sort((a, b) => byNewest(a.created, b.created));
  const plugins = d?.plugins ?? [];
  const asked = subs.filter((x) => x.status === "asked");
  const inReview = subs.filter((x) => ["uploading", "checking", "in_review"].includes(x.status)).length;
  const live = plugins.filter((p) => p.status === "listed" && p.live_version).length;
  const done = setup.order.filter((k) => setup.steps[k]).length;

  return (
    <section aria-labelledby="portal-h1" className="overview">
      <SectionHead
        title={s.t("portal.overview.title", { name: me.display_name || me.email })}
        lead={s.t(setup.ready ? "portal.overview.lead_ready" : "portal.overview.lead_setup")}
        actions={
          setup.ready ? (
            <Go to="/developers/submit" className="button-link primary-link">
              {s.t("portal.nav.submit")}
            </Go>
          ) : undefined
        }
      />

      {!me.email_verified && <p className="warn-box">{s.t("account.unverified")}</p>}

      {asked.length > 0 && (
        <div className="attention" role="note">
          <p className="strong">{s.t("portal.overview.asked", { n: asked.length })}</p>
          <ul className="plain">
            {asked.map((x) => (
              <li key={x.id}>
                <Go to={`/developers/submissions/${x.id}`}>
                  <Ltr>
                    {x.plugin} {x.version}
                  </Ltr>
                </Go>{" "}
                <span className="muted small">· {s.t("portal.overview.asked_answer")}</span>
              </li>
            ))}
          </ul>
        </div>
      )}

      {!setup.ready && (
        <section className="setup card" aria-labelledby="h-setup">
          <div className="card-head">
            <h2 id="h-setup">{s.t("portal.setup.title")}</h2>
            <span className="muted small">{s.t("portal.setup.progress", { done, n: setup.order.length })}</span>
          </div>
          <div
            className="meter"
            role="progressbar"
            aria-label={s.t("portal.setup.title")}
            aria-valuemin={0}
            aria-valuemax={setup.order.length}
            aria-valuenow={done}
          >
            <span style={{ inlineSize: `${(done / setup.order.length) * 100}%` }} />
          </div>
          <ol className="checklist">
            {setup.order.map((k) => {
              const ok = setup.steps[k];
              const next = setup.next === k;
              return (
                <li key={k} className={ok ? "done" : next ? "next" : undefined} aria-current={next ? "step" : undefined}>
                  <span className="mark" aria-hidden="true">
                    {ok ? "✓" : ""}
                  </span>
                  <div>
                    <p className="strong">
                      {s.t(`portal.setup.${k}`)}
                      <span className="visually-hidden"> · {s.t(ok ? "portal.setup.done" : "portal.setup.todo")}</span>
                    </p>
                    <p className="muted small">{s.t(`portal.setup.${k}_why`)}</p>
                    {next && <p className="next-label small">{s.t("portal.setup.next")}</p>}
                  </div>
                  {!ok && (
                    <Go to={STEP_PATH[k]} className={next ? "button-link primary-link" : "button-link"}>
                      {s.t(`portal.setup.${k}_go`)}
                    </Go>
                  )}
                </li>
              );
            })}
          </ol>
        </section>
      )}

      <dl className="stats">
        <div>
          <dt>{s.t("portal.stats.plugins")}</dt>
          <dd>{plugins.length}</dd>
        </div>
        <div>
          <dt>{s.t("portal.stats.live")}</dt>
          <dd>{live}</dd>
        </div>
        <div>
          <dt>{s.t("portal.stats.moving")}</dt>
          <dd>{inReview}</dd>
        </div>
        <div className={asked.length ? "attn" : undefined}>
          <dt>{s.t("portal.stats.asked")}</dt>
          <dd>{asked.length}</dd>
        </div>
      </dl>

      <div className="overview-grid">
        <section aria-labelledby="h-recent">
          <div className="card-head">
            <h2 id="h-recent">{s.t("portal.overview.recent")}</h2>
            {subs.length > 0 && <Go to="/developers/submissions">{s.t("portal.overview.all_submissions")}</Go>}
          </div>
          {subs.length === 0 ? (
            <Empty action={setup.ready ? <Go to="/developers/submit">{s.t("portal.nav.submit")}</Go> : undefined}>{s.t("portal.subs.empty")}</Empty>
          ) : (
            <ul className="rows">
              {subs.slice(0, 6).map((x) => (
                <li key={x.id}>
                  <Go to={`/developers/submissions/${x.id}`} className="pid">
                    <bdi dir="ltr">
                      <Pid id={x.plugin} /> <span className="ver">{x.version}</span>
                    </bdi>
                  </Go>
                  <span className="row-meta">
                    <SubPill phase={phaseOf(x, plugins)} by={x.superseded_by_version} />
                    <span className="muted small">
                      <When iso={x.created} />
                    </span>
                  </span>
                </li>
              ))}
            </ul>
          )}
        </section>

        <section aria-labelledby="h-plugins">
          <div className="card-head">
            <h2 id="h-plugins">{s.t("portal.nav.plugins")}</h2>
            {plugins.length > 0 && <Go to="/developers/plugins">{s.t("portal.overview.all_plugins")}</Go>}
          </div>
          {plugins.length === 0 ? (
            <Empty>{s.t("portal.plugins.empty")}</Empty>
          ) : (
            <ul className="rows">
              {[...plugins]
                .sort((a, b) => a.id.localeCompare(b.id))
                .slice(0, 8)
                .map((p) => (
                  <li key={p.id}>
                    <span className="pid">
                      <bdi dir="ltr">
                        <Pid id={p.id} />
                      </bdi>
                      {nameOf(p, s.lang) && <span className="muted small name">{nameOf(p, s.lang)}</span>}
                    </span>
                    <span className="row-meta">
                      {p.live_version ? (
                        <span className="ver" title={s.t("portal.plugins.live")}>
                          <bdi dir="ltr">{p.live_version}</bdi>
                        </span>
                      ) : (
                        <span className="muted small">{s.t("portal.plugins.not_live")}</span>
                      )}
                      <Pill status={p.status} />
                    </span>
                  </li>
                ))}
            </ul>
          )}
        </section>
      </div>
    </section>
  );
}
