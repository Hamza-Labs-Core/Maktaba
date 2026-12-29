// Manage's first page (/manage, Epic 11 story 11.15): what needs attention, then every Manage
// page of this person by group. It asks the home nothing of its own: the counts and the state
// are the ones the navigation already follows.
import { Link } from "react-router-dom";
import { ErrorState } from "@ds/components/ErrorState/ErrorState";
import { NavCount, NavDot, dotNote } from "../../components/shell/NavBits";
import { TitleRow } from "../../help/HelpLink";
import { useI18n } from "../../lib/i18n";
import { ERRORS_PATH, FAMILY_PATH, HEALTH_PATH, UPDATES_PATH } from "../../nav/entries";
import { NavIcon, type IconName } from "../../nav/icons";
import { useNavLabel, useShellNav } from "../../nav/ShellNav";

export function ManageOverview() {
  const { t } = useI18n();
  const nav = useShellNav();
  const label = useNavLabel();
  if (!nav.hasManage)
    return (
      <section className="mkt-page">
        <ErrorState
          kind="permission"
          title={t("common.forbidden.title")}
          description={t("common.forbidden.desc")}
        />
      </section>
    );
  return (
    <section className="mkt-page mkt-overview">
      <TitleRow>
        <h1>{t("nav.overview")}</h1>
      </TitleRow>
      {nav.who.manage && <Attention />}
      <div className="mkt-overview__groups">
        {nav.groups.map((g) => (
          <section key={g.id} className="mkt-overview__group" aria-labelledby={`mkt-ov-${g.id}`}>
            <h2 id={`mkt-ov-${g.id}`}>
              <NavIcon name={g.icon} />
              {label(g)}
            </h2>
            <ul>
              {g.items.map((e) => (
                <li key={e.to}>
                  <Link to={e.to} aria-describedby={dotNote(nav.dot(e.to))}>
                    <NavIcon name={e.icon} />
                    <span className="mkt-overview__label">{label(e)}</span>
                    <NavDot dot={nav.dot(e.to)} />
                    <NavCount count={nav.count(e.to)} to={e.to} />
                  </Link>
                </li>
              ))}
            </ul>
          </section>
        ))}
      </div>
    </section>
  );
}

function Attention() {
  const { t, n } = useI18n();
  const nav = useShellNav();
  const errors = nav.count(ERRORS_PATH);
  const requests = nav.count(FAMILY_PATH);
  // the worst first
  const rows: Array<{ to: string; icon: IconName; tone: string; words: string }> = [];
  if (nav.healthDown)
    rows.push({ to: HEALTH_PATH, icon: "heart", tone: "bad", words: t("health.navDown") });
  if (errors > 0)
    rows.push({
      to: ERRORS_PATH,
      icon: "alert",
      tone: "bad",
      words: t("nav.admin.errorsNew", { count: n(errors) }),
    });
  if (requests > 0)
    rows.push({
      to: "/family/requests",
      icon: "family",
      tone: "note",
      words: t("family.requests.waiting", { count: n(requests) }),
    });
  if (nav.hasUpdate)
    rows.push({ to: UPDATES_PATH, icon: "refresh", tone: "note", words: t("update.badge") });
  return (
    <section className="mkt-overview__attention" aria-labelledby="mkt-ov-attention">
      <h2 id="mkt-ov-attention">{t("overview.attention")}</h2>
      {rows.length === 0 ? (
        <p className="mkt-muted">{t("overview.clear")}</p>
      ) : (
        <ul>
          {rows.map((r) => (
            <li key={r.to}>
              <Link to={r.to} className={`mkt-overview__row mkt-overview__row--${r.tone}`}>
                <NavIcon name={r.icon} />
                <span>{r.words}</span>
                <NavIcon name="chevron" className="mkt-side__chevron" />
              </Link>
            </li>
          ))}
        </ul>
      )}
    </section>
  );
}
