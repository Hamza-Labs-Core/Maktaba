// Submissions: every version the developer sent (the last 100), where each is, searchable,
// filtered by where it is and sorted; each opens its own page.
import { useShell } from "../App";
import { type SortDef, ListTools, SortHeader, applyList, byNewest, byText, useListQuery } from "../lists";
import { type DevSubmission, Empty, Flash, Go, PHASES, SectionHead, SubPill, When, listWords, phaseOf, useDev, Pid } from "./kit";

export function Submissions() {
  const s = useShell();
  const dev = useDev();
  const d = dev.data!;
  const { query, set, clear, active } = useListQuery("new", ["new", "old", "name", "name_za", "status", "updated"], PHASES);
  const phase = (x: DevSubmission) => phaseOf(x, d.plugins);
  const updated = (x: DevSubmission) => x.decided_at ?? x.asked_at ?? x.checked_at ?? x.checking_at ?? x.created;

  const sorts: SortDef<DevSubmission>[] = [
    { key: "new", label: s.t("list.sort.new"), dir: "descending", cmp: (a, b) => byNewest(a.created, b.created) },
    { key: "old", label: s.t("list.sort.old"), dir: "ascending", cmp: (a, b) => byNewest(b.created, a.created) },
    { key: "name", label: s.t("list.sort.name"), dir: "ascending", cmp: (a, b) => byText(a.plugin, b.plugin) || byText(b.version, a.version) },
    { key: "name_za", label: s.t("list.sort.name_za"), dir: "descending", cmp: (a, b) => byText(b.plugin, a.plugin) || byText(b.version, a.version) },
    {
      key: "status",
      label: s.t("list.sort.status"),
      dir: "ascending",
      // what needs the developer first: a question, then what moves, then what is decided
      cmp: (a, b) => STATUS_ORDER.indexOf(phase(a)) - STATUS_ORDER.indexOf(phase(b)) || byNewest(a.created, b.created),
    },
    { key: "updated", label: s.t("list.sort.updated"), dir: "descending", cmp: (a, b) => byNewest(updated(a), updated(b)) },
  ];
  const shown = applyList(d.submissions, query, { text: (x) => `${x.plugin} ${x.version}`, status: phase, sorts });
  const dirOf = (k: string) => sorts.find((x) => x.key === k)?.dir ?? "ascending";
  const head = (label: string, keys: string[], className?: string) => (
    <SortHeader label={label} keys={keys} sort={query.sort} onSort={(k) => set({ sort: k })} dirOf={dirOf} className={className} hint={s.t("list.sort_by", { label })} />
  );
  const present = new Set(d.submissions.map(phase));

  return (
    <section aria-labelledby="portal-h1">
      <SectionHead
        title={s.t("portal.nav.submissions")}
        lead={s.t("portal.subs.lead")}
        actions={
          <>
            <button type="button" onClick={() => void dev.reload()} disabled={dev.loading}>
              {s.t("portal.refresh")}
            </button>
            <Go to="/developers/submit" className="button-link primary-link">
              {s.t("portal.nav.submit")}
            </Go>
          </>
        }
      />
      <Flash />
      {d.submissions.length === 0 ? (
        <Empty action={<Go to="/developers/submit">{s.t("portal.nav.submit")}</Go>}>{s.t("portal.subs.empty")}</Empty>
      ) : (
        <>
          <ListTools
            query={query}
            set={set}
            clear={clear}
            active={active}
            words={listWords(s.t, shown.length, d.submissions.length)}
            placeholder="tv.maktaba.review"
            statuses={PHASES.filter((p) => present.has(p) || p === query.status || CORE.includes(p)).map((v) => ({ value: v, label: s.t(`pill.${v}`) }))}
            sorts={sorts}
          />
          {shown.length === 0 ? (
            <Empty action={<button type="button" onClick={clear}>{s.t("list.clear")}</button>}>{s.t("list.none")}</Empty>
          ) : (
            <table className="dtable subs">
              <caption className="visually-hidden">{s.t("portal.nav.submissions")}</caption>
              <thead>
                <tr>
                  {head(s.t("portal.col.version"), ["name", "name_za"], "c-main")}
                  {head(s.t("portal.col.status"), ["status"])}
                  {head(s.t("portal.col.submitted"), ["new", "old"])}
                  {head(s.t("portal.col.updated"), ["updated"])}
                  <th scope="col" className="act">
                    <span className="visually-hidden">{s.t("portal.col.actions")}</span>
                  </th>
                </tr>
              </thead>
              <tbody>
                {shown.map((x) => (
                  <tr key={x.id} className={x.status === "asked" ? "needs-you" : undefined}>
                    <td className="c-main">
                      <Go to={`/developers/submissions/${x.id}`} className="pid">
                        <bdi dir="ltr">
                          <Pid id={x.plugin} /> <span className="ver">{x.version}</span>
                        </bdi>
                      </Go>
                      {x.status === "asked" && <span className="small next-label">{s.t("portal.overview.asked_answer")}</span>}
                    </td>
                    <td data-label={s.t("portal.col.status")}>
                      <SubPill phase={phase(x)} by={x.superseded_by_version} />
                    </td>
                    <td data-label={s.t("portal.col.submitted")}>
                      <When iso={x.created} />
                    </td>
                    <td data-label={s.t("portal.col.updated")}>
                      <When iso={updated(x)} />
                    </td>
                    <td className="act">
                      <Go to={`/developers/submissions/${x.id}`} className="button-link" label={`${s.t("portal.open")} ${x.plugin} ${x.version}`}>
                        {s.t("portal.open")}
                      </Go>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
        </>
      )}
    </section>
  );
}

const STATUS_ORDER = ["asked", "uploading", "checking", "in_review", "approved", "published", "rejected", "withdrawn", "superseded"];
/** the statuses the filter always offers; the rare ones only when a submission has them */
const CORE: string[] = ["checking", "in_review", "asked", "approved", "published", "rejected"];
