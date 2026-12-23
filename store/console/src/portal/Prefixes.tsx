// Plugin id prefixes: the start of every id the developer may publish under, proven by a DNS
// TXT record on their domain, or a community handle under tv.maktaba.community.
import { type FormEvent, useState } from "react";
import { api } from "../api";
import { useShell } from "../App";
import { type SortDef, ListTools, SortHeader, applyList, byNewest, byText, useListQuery } from "../lists";
import { useReauth } from "../pages/Auth";
import { Copy, type DevPrefix, Empty, Outcome, Pill, SectionHead, When, listWords, useDev } from "./kit";
import { NotYet } from "./Keys";

export const prefixState = (p: DevPrefix) => (p.lapsed_at ? "lapsed" : p.verified_at ? "verified" : "pending");
const ORDER = ["pending", "lapsed", "verified"];
const domainOf = (prefix: string) => prefix.split(".").reverse().join(".");

export function Prefixes() {
  const s = useShell();
  const dev = useDev();
  const d = dev.data!;
  const isDev = s.me!.roles.includes("developer");
  const { run, dialog } = useReauth();
  const [kind, setKind] = useState<"dns" | "community">("dns");
  const [value, setValue] = useState("");
  const [res, setRes] = useState({ ok: true, text: "" });
  const [busy, setBusy] = useState(false);
  const { query, set, clear, active } = useListQuery("name", ["name", "name_za", "new", "status"], ORDER);

  const sorts: SortDef<DevPrefix>[] = [
    { key: "name", label: s.t("list.sort.name"), dir: "ascending", cmp: (a, b) => byText(a.prefix, b.prefix) },
    { key: "name_za", label: s.t("list.sort.name_za"), dir: "descending", cmp: (a, b) => byText(b.prefix, a.prefix) },
    { key: "new", label: s.t("list.sort.verified_new"), dir: "descending", cmp: (a, b) => byNewest(a.verified_at, b.verified_at) || byText(a.prefix, b.prefix) },
    { key: "status", label: s.t("list.sort.status"), dir: "ascending", cmp: (a, b) => ORDER.indexOf(prefixState(a)) - ORDER.indexOf(prefixState(b)) || byText(a.prefix, b.prefix) },
  ];
  const shown = applyList(d.prefixes, query, { text: (p) => `${p.prefix} ${domainOf(p.prefix)}`, status: prefixState, sorts });
  const dirOf = (k: string) => sorts.find((x) => x.key === k)?.dir ?? "ascending";
  const head = (label: string, keys: string[], className?: string) => (
    <SortHeader label={label} keys={keys} sort={query.sort} onSort={(k) => set({ sort: k })} dirOf={dirOf} className={className} hint={s.t("list.sort_by", { label })} />
  );

  const act = (f: () => Promise<void>) => {
    setBusy(true);
    setRes({ ok: true, text: "" });
    return run(f)
      .catch((e) => setRes({ ok: false, text: s.errorText(e) }))
      .finally(() => setBusy(false));
  };
  const v = value.trim().toLowerCase();
  const problem =
    !v
      ? ""
      : kind === "dns"
        ? !/^[a-z0-9-]+(\.[a-z0-9-]+)+$/.test(v)
          ? s.t("error.prefix_invalid")
          : v.startsWith("tv.maktaba")
            ? s.t("portal.prefixes.reserved")
            : ""
        : !/^[a-z][a-z0-9-]{2,30}$/.test(v)
          ? s.t("error.handle_invalid")
          : "";
  const claim = (e: FormEvent) => {
    e.preventDefault();
    if (!v || problem) return;
    void act(async () => {
      const r = await api<{ prefix: string; verified: boolean }>("POST", "/v1/developers/prefixes", kind === "dns" ? { prefix: v } : { community: v });
      setValue("");
      setRes({ ok: true, text: s.t(r.verified ? "portal.prefixes.claimed_verified" : "portal.prefixes.claimed_dns", { prefix: r.prefix }) });
      await dev.reload();
    });
  };
  const check = (p: DevPrefix) =>
    act(async () => {
      const r = await api<{ verified: boolean }>("POST", `/v1/developers/prefixes/${encodeURIComponent(p.prefix)}/check`);
      setRes(r.verified ? { ok: true, text: s.t("portal.prefixes.found", { prefix: p.prefix }) } : { ok: false, text: s.t("portal.prefixes.not_found", { domain: domainOf(p.prefix) }) });
      await dev.reload();
    });

  return (
    <section aria-labelledby="portal-h1">
      <SectionHead title={s.t("portal.nav.prefixes")} lead={s.t("portal.prefixes.lead")} />
      {dialog}
      <Outcome {...res} />
      {!isDev ? (
        <NotYet />
      ) : (
        <>
          {d.prefixes.length === 0 ? (
            <Empty>{s.t("portal.prefixes.empty")}</Empty>
          ) : (
            <>
              <ListTools
                query={query}
                set={set}
                clear={clear}
                active={active}
                words={listWords(s.t, shown.length, d.prefixes.length)}
                statuses={ORDER.map((x) => ({ value: x, label: s.t(`pill.${x}`) }))}
                sorts={sorts}
              />
              {shown.length === 0 ? (
                <Empty action={<button type="button" onClick={clear}>{s.t("list.clear")}</button>}>{s.t("list.none")}</Empty>
              ) : (
                <table className="dtable">
                  <caption className="visually-hidden">{s.t("portal.nav.prefixes")}</caption>
                  <thead>
                    <tr>
                      {head(s.t("portal.col.prefix"), ["name", "name_za"], "c-main")}
                      <th scope="col">{s.t("portal.col.kind")}</th>
                      {head(s.t("portal.col.status"), ["status"])}
                      {head(s.t("portal.col.verified"), ["new"])}
                      <th scope="col" className="act">
                        <span className="visually-hidden">{s.t("portal.col.actions")}</span>
                      </th>
                    </tr>
                  </thead>
                  <tbody>
                    {shown.map((p) => {
                      const st = prefixState(p);
                      const txt = p.token ? `maktaba-developer=${p.token}` : "";
                      return (
                        <tr key={p.prefix}>
                          <td className="c-main">
                            <span className="mono-row">
                              <bdi dir="ltr" className="mono">
                                {p.prefix}
                              </bdi>
                              <Copy value={p.prefix} label={p.prefix} />
                            </span>
                            {p.kind === "dns" && st !== "verified" && txt && (
                              <div className="txt-box">
                                <p className="small">{s.t("portal.prefixes.add_txt", { domain: domainOf(p.prefix) })}</p>
                                <dl className="record" dir="ltr">
                                  <div>
                                    <dt>{s.t("portal.prefixes.host")}</dt>
                                    <dd>
                                      <code>{domainOf(p.prefix)}</code> <Copy value={domainOf(p.prefix)} label={domainOf(p.prefix)} />
                                    </dd>
                                  </div>
                                  <div>
                                    <dt>TXT</dt>
                                    <dd>
                                      <code>{txt}</code> <Copy value={txt} label="TXT" />
                                    </dd>
                                  </div>
                                </dl>
                              </div>
                            )}
                          </td>
                          <td data-label={s.t("portal.col.kind")}>{s.t(`portal.prefixes.kind_${p.kind}`)}</td>
                          <td data-label={s.t("portal.col.status")}>
                            <Pill status={st} />
                            {st === "lapsed" && <p className="small muted">{s.t("dev.prefix.lapsed")}</p>}
                          </td>
                          <td data-label={s.t("portal.col.verified")}>
                            <When iso={p.verified_at} />
                          </td>
                          <td className="act">
                            {p.kind === "dns" && (
                              <button type="button" disabled={busy} onClick={() => void check(p)} aria-label={`${s.t("dev.prefix.check")}: ${p.prefix}`}>
                                {s.t(st === "verified" ? "portal.prefixes.recheck" : "dev.prefix.check")}
                              </button>
                            )}
                          </td>
                        </tr>
                      );
                    })}
                  </tbody>
                </table>
              )}
            </>
          )}

          <form className="form-card" onSubmit={claim}>
            <h2>{s.t("portal.prefixes.claim_title")}</h2>
            <fieldset className="segmented two">
              <legend className="visually-hidden">{s.t("portal.prefixes.claim_title")}</legend>
              {(["dns", "community"] as const).map((k) => (
                <label key={k} className={kind === k ? "on" : undefined}>
                  <input type="radio" name="prefix-kind" value={k} checked={kind === k} onChange={() => (setKind(k), setValue(""))} />
                  {s.t(`portal.prefixes.kind_${k}`)}
                </label>
              ))}
            </fieldset>
            <p className="muted small">{s.t(kind === "dns" ? "portal.prefixes.dns_help" : "portal.prefixes.community_help")}</p>
            <div className="field">
              <label htmlFor="prefix-value">{s.t(kind === "dns" ? "dev.prefix.domain" : "portal.prefixes.handle")}</label>
              <span className={kind === "community" ? "affix" : undefined} dir="ltr">
                {kind === "community" && (
                  <span className="affix-text" aria-hidden="true">
                    tv.maktaba.community.
                  </span>
                )}
                <input
                  id="prefix-value"
                  dir="ltr"
                  value={value}
                  spellCheck={false}
                  autoCapitalize="none"
                  placeholder={kind === "dns" ? "dev.example" : "handle"}
                  aria-invalid={!!problem || undefined}
                  aria-describedby="prefix-check"
                  onChange={(e) => setValue(e.target.value)}
                />
              </span>
            </div>
            <p id="prefix-check" className={problem ? "field-error" : "muted small"} role={problem ? "alert" : undefined}>
              {problem ||
                (v && kind === "dns"
                  ? s.t("portal.prefixes.will_prove", { domain: domainOf(v) })
                  : v
                    ? s.t("portal.prefixes.will_claim", { prefix: `tv.maktaba.community.${v}` })
                    : "")}
            </p>
            <button type="submit" disabled={busy || !v || !!problem}>
              {s.t("dev.prefix.claim")}
            </button>
            <p className="muted small">{s.t("portal.reauth_note")}</p>
          </form>
        </>
      )}
    </section>
  );
}
