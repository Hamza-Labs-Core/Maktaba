// My plugins: each plugin of the developer with its listing status, the version homes install
// now and its latest submission; a listed one can be withdrawn (re-auth applies).
import { useState } from "react";
import { api } from "../api";
import { useShell } from "../App";
import { type SortDef, ListTools, SortHeader, applyList, byNewest, byText, useListQuery } from "../lists";
import { useReauth } from "../pages/Auth";
import { ConfirmButton, type DevPlugin, Empty, Go, Outcome, Pill, SectionHead, When, listWords, nameOf, phaseOf, useDev, Pid } from "./kit";

const ORDER = ["listed", "draft", "delisted", "removed"];

export function Plugins() {
  const s = useShell();
  const dev = useDev();
  const d = dev.data!;
  const { run, dialog } = useReauth();
  const [res, setRes] = useState({ ok: true, text: "" });
  const { query, set, clear, active } = useListQuery("name", ["name", "name_za", "new", "old", "status"], ORDER);

  const latest = (id: string) => [...d.submissions].filter((x) => x.plugin === id).sort((a, b) => byNewest(a.created, b.created))[0];
  const sorts: SortDef<DevPlugin>[] = [
    { key: "name", label: s.t("list.sort.name"), dir: "ascending", cmp: (a, b) => byText(a.id, b.id) },
    { key: "name_za", label: s.t("list.sort.name_za"), dir: "descending", cmp: (a, b) => byText(b.id, a.id) },
    { key: "new", label: s.t("list.sort.released_new"), dir: "descending", cmp: (a, b) => byNewest(a.live_released, b.live_released) || byText(a.id, b.id) },
    { key: "old", label: s.t("list.sort.released_old"), dir: "ascending", cmp: (a, b) => byNewest(b.live_released ?? "~", a.live_released ?? "~") || byText(a.id, b.id) },
    { key: "status", label: s.t("list.sort.status"), dir: "ascending", cmp: (a, b) => ORDER.indexOf(a.status) - ORDER.indexOf(b.status) || byText(a.id, b.id) },
  ];
  const shown = applyList(d.plugins, query, {
    text: (p) => `${p.id} ${nameOf(p, "en")} ${nameOf(p, "ar")} ${p.live_version ?? ""}`,
    status: (p) => p.status,
    sorts,
  });
  const dirOf = (k: string) => sorts.find((x) => x.key === k)?.dir ?? "ascending";
  const head = (label: string, keys: string[], className?: string) => (
    <SortHeader label={label} keys={keys} sort={query.sort} onSort={(k) => set({ sort: k })} dirOf={dirOf} className={className} hint={s.t("list.sort_by", { label })} />
  );

  const withdraw = (p: DevPlugin) =>
    run(async () => {
      await api("POST", `/v1/plugins/${encodeURIComponent(p.id)}/withdraw`);
      setRes({ ok: true, text: s.t("portal.plugins.withdrawn", { id: p.id }) });
      await dev.reload();
    }).catch((e) => setRes({ ok: false, text: s.errorText(e) }));

  return (
    <section aria-labelledby="portal-h1">
      <SectionHead
        title={s.t("portal.nav.plugins")}
        lead={s.t("portal.plugins.lead")}
        actions={
          <Go to="/developers/submit" className="button-link primary-link">
            {s.t("portal.nav.submit")}
          </Go>
        }
      />
      {dialog}
      <Outcome {...res} />
      {d.plugins.length === 0 ? (
        <Empty action={<Go to="/developers/submit">{s.t("portal.nav.submit")}</Go>}>{s.t("portal.plugins.empty")}</Empty>
      ) : (
        <>
          <ListTools
            query={query}
            set={set}
            clear={clear}
            active={active}
            words={listWords(s.t, shown.length, d.plugins.length)}
            placeholder="tv.maktaba"
            statuses={ORDER.map((v) => ({ value: v, label: s.t(`pill.${v}`) }))}
            sorts={sorts}
          />
          {shown.length === 0 ? (
            <Empty action={<button type="button" onClick={clear}>{s.t("list.clear")}</button>}>{s.t("list.none")}</Empty>
          ) : (
            <table className="dtable">
              <caption className="visually-hidden">{s.t("portal.nav.plugins")}</caption>
              <thead>
                <tr>
                  {head(s.t("portal.col.plugin"), ["name", "name_za"], "c-main")}
                  {head(s.t("portal.col.status"), ["status"])}
                  <th scope="col">{s.t("portal.col.live")}</th>
                  {head(s.t("portal.col.released"), ["new", "old"])}
                  <th scope="col">{s.t("portal.col.latest")}</th>
                  <th scope="col" className="act">
                    <span className="visually-hidden">{s.t("portal.col.actions")}</span>
                  </th>
                </tr>
              </thead>
              <tbody>
                {shown.map((p) => {
                  const last = latest(p.id);
                  const name = nameOf(p, s.lang);
                  return (
                    <tr key={p.id}>
                      <td className="c-main">
                        <span className="pid" title={p.id}>
                          <bdi dir="ltr">
                            <Pid id={p.id} />
                          </bdi>
                        </span>
                        {name && <span className="muted small name">{name}</span>}
                      </td>
                      <td data-label={s.t("portal.col.status")}>
                        <Pill status={p.status} />
                      </td>
                      <td data-label={s.t("portal.col.live")}>
                        {p.live_version ? (
                          <bdi dir="ltr" className="ver">
                            {p.live_version}
                          </bdi>
                        ) : (
                          <span className="muted">{s.t("portal.plugins.not_live")}</span>
                        )}
                      </td>
                      <td data-label={s.t("portal.col.released")}>
                        <When iso={p.live_released} />
                      </td>
                      <td data-label={s.t("portal.col.latest")}>
                        {last ? (
                          <Go to={`/developers/submissions/${last.id}`} className="latest" label={`${p.id} ${last.version}: ${s.t(`pill.${phaseOf(last, d.plugins)}`)}`}>
                            <bdi dir="ltr" className="ver">
                              {last.version}
                            </bdi>{" "}
                            <Pill status={phaseOf(last, d.plugins)} />
                          </Go>
                        ) : (
                          <span className="muted">—</span>
                        )}
                      </td>
                      <td className="act">
                        <div className="row-actions">
                          {p.status === "listed" && (
                            <a className="button-link" href={`${s.lang === "ar" ? "/ar" : ""}/p/${p.id}`} aria-label={`${s.t("portal.plugins.view")} ${p.id}`}>
                              {s.t("portal.plugins.view")}
                            </a>
                          )}
                          {(p.status === "listed" || p.status === "draft") && (
                            <ConfirmButton danger label={s.t("dev.withdraw")} confirmLabel={s.t("portal.plugins.withdraw_confirm")} onConfirm={() => withdraw(p)} />
                          )}
                        </div>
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
