// Signing keys: the public keys the store accepts a package's signature from. Adding and
// revoking one asks to confirm it's you (the server says when).
import { type FormEvent, useState } from "react";
import { api } from "../api";
import { useShell } from "../App";
import { type SortDef, ListTools, SortHeader, applyList, byNewest, byText, useListQuery } from "../lists";
import { useReauth } from "../pages/Auth";
import { ConfirmButton, Copy, type DevKey, Empty, Outcome, Pill, SectionHead, When, listWords, useDev } from "./kit";

export const keyState = (k: DevKey) => (k.revoked_at ? "revoked" : k.suspended_at ? "suspended" : "active");
const ORDER = ["active", "suspended", "revoked"];

/** The output of `mkp keys export-public`: {"id": "<32 hex>", "public": "<base64>"}, or why not. */
export function parseKey(text: string): { id: string; public: string } | "json" | "shape" | null {
  const t = text.trim();
  if (!t) return null;
  let v: unknown;
  try {
    v = JSON.parse(t);
  } catch {
    return "json";
  }
  const o = v as Record<string, unknown>;
  if (!o || typeof o.id !== "string" || typeof o.public !== "string" || !/^[0-9a-f]{32}$/.test(o.id) || o.public.length < 40) return "shape";
  return { id: o.id, public: o.public };
}

export function Keys() {
  const s = useShell();
  const dev = useDev();
  const d = dev.data!;
  const isDev = s.me!.roles.includes("developer");
  const { run, dialog } = useReauth();
  const [text, setText] = useState("");
  const [res, setRes] = useState({ ok: true, text: "" });
  const [busy, setBusy] = useState(false);
  const { query, set, clear, active } = useListQuery("new", ["new", "old", "name", "status"], ORDER);
  const parsed = parseKey(text);

  const sorts: SortDef<DevKey>[] = [
    { key: "new", label: s.t("list.sort.new"), dir: "descending", cmp: (a, b) => byNewest(a.added, b.added) },
    { key: "old", label: s.t("list.sort.old"), dir: "ascending", cmp: (a, b) => byNewest(b.added, a.added) },
    { key: "name", label: s.t("list.sort.id"), dir: "ascending", cmp: (a, b) => byText(a.id, b.id) },
    { key: "status", label: s.t("list.sort.status"), dir: "ascending", cmp: (a, b) => ORDER.indexOf(keyState(a)) - ORDER.indexOf(keyState(b)) || byNewest(a.added, b.added) },
  ];
  const shown = applyList(d.keys, query, { text: (k) => k.id, status: keyState, sorts });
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
  const add = (e: FormEvent) => {
    e.preventDefault();
    if (!parsed || typeof parsed === "string") return;
    void act(async () => {
      await api("POST", "/v1/developers/keys", parsed);
      setText("");
      setRes({ ok: true, text: s.t("portal.keys.added", { id: parsed.id }) });
      await dev.reload();
    });
  };
  const revoke = (k: DevKey) =>
    act(async () => {
      await api("DELETE", `/v1/developers/keys/${k.id}`);
      setRes({ ok: true, text: s.t("portal.keys.revoked", { id: k.id }) });
      await dev.reload();
    });

  return (
    <section aria-labelledby="portal-h1">
      <SectionHead title={s.t("dev.keys")} lead={s.t("portal.keys.lead")} />
      {dialog}
      <Outcome {...res} />
      {!isDev ? (
        <NotYet />
      ) : (
        <>
          {d.keys.length === 0 ? (
            <Empty>{s.t("portal.keys.empty")}</Empty>
          ) : (
            <>
              <ListTools
                query={query}
                set={set}
                clear={clear}
                active={active}
                words={listWords(s.t, shown.length, d.keys.length)}
                statuses={ORDER.map((v) => ({ value: v, label: s.t(`pill.${v}`) }))}
                sorts={sorts}
              />
              {shown.length === 0 ? (
                <Empty action={<button type="button" onClick={clear}>{s.t("list.clear")}</button>}>{s.t("list.none")}</Empty>
              ) : (
                <table className="dtable">
                  <caption className="visually-hidden">{s.t("dev.keys")}</caption>
                  <thead>
                    <tr>
                      {head(s.t("portal.col.key"), ["name"], "c-main")}
                      {head(s.t("portal.col.status"), ["status"])}
                      {head(s.t("portal.col.added"), ["new", "old"])}
                      <th scope="col" className="act">
                        <span className="visually-hidden">{s.t("portal.col.actions")}</span>
                      </th>
                    </tr>
                  </thead>
                  <tbody>
                    {shown.map((k) => {
                      const st = keyState(k);
                      return (
                        <tr key={k.id}>
                          <td className="c-main">
                            <span className="mono-row">
                              <bdi dir="ltr" className="mono">
                                {k.id}
                              </bdi>
                              <Copy value={k.id} label={k.id} />
                            </span>
                          </td>
                          <td data-label={s.t("portal.col.status")}>
                            <Pill status={st} />
                            {st === "suspended" && <p className="small muted">{s.t("dev.keys.suspended")}</p>}
                            {st === "revoked" && (
                              <p className="small muted">
                                <When iso={k.revoked_at} />
                              </p>
                            )}
                          </td>
                          <td data-label={s.t("portal.col.added")}>
                            <When iso={k.added} />
                          </td>
                          <td className="act">
                            {st === "active" && (
                              <ConfirmButton danger disabled={busy} label={s.t("dev.keys.revoke")} confirmLabel={s.t("portal.keys.revoke_confirm")} onConfirm={() => revoke(k)} />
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

          <form className="form-card" onSubmit={add}>
            <h2>{s.t("dev.keys.add")}</h2>
            <p className="muted small">{s.t("portal.keys.how")}</p>
            <pre className="cmd" dir="ltr">
              <code>mkp keys export-public</code>
            </pre>
            <label>
              {s.t("dev.keys.help")}
              <textarea
                dir="ltr"
                rows={3}
                spellCheck={false}
                value={text}
                placeholder='{"id": "…", "public": "…"}'
                aria-invalid={typeof parsed === "string" || undefined}
                aria-describedby="key-check"
                onChange={(e) => setText(e.target.value)}
              />
            </label>
            <p id="key-check" className={typeof parsed === "string" ? "field-error" : "muted small"} role={typeof parsed === "string" ? "alert" : undefined}>
              {parsed === "json"
                ? s.t("portal.keys.bad_json")
                : parsed === "shape"
                  ? s.t("portal.keys.bad_shape")
                  : parsed
                    ? s.t("portal.keys.will_add", { id: parsed.id })
                    : s.t("portal.keys.paste")}
            </p>
            <button type="submit" disabled={busy || !parsed || typeof parsed === "string"}>
              {s.t("dev.keys.add")}
            </button>
            <p className="muted small">{s.t("portal.reauth_note")}</p>
          </form>
        </>
      )}
    </section>
  );
}

/** A section for developers, opened by an account that is not one yet. */
export function NotYet() {
  const s = useShell();
  return (
    <div className="admin-state">
      <p>{s.t("portal.not_developer")}</p>
      <a
        className="button-link primary-link"
        href="/developers/agreement"
        onClick={(e) => {
          e.preventDefault();
          s.go("/developers/agreement");
        }}
      >
        {s.t("dev.become")}
      </a>
    </div>
  );
}
