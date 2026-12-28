// Story 54.54: when background work runs, on the Resource use page: one choice for every
// background part, and one for each. The list is the server's: what someone waits on (a
// search, live TV) is worked out from what starts it and where its result goes, and is never
// on it.
import { useCallback, useEffect, useState } from "react";
import { Select } from "@ds/components/Select/Select";
import { useI18n, type Locale } from "../../lib/i18n";
import { pluginsApi, type RunWhen, type RunWhenPart } from "../../lib/pluginsApi";
import { joinNames } from "./componentWords";
import { refusalWords, type T } from "./pluginWords";

/** What a plugin's work starts from and gives, in words. */
export function workWords(
  t: T,
  locale: Locale,
  w: { starts?: string[]; gives?: string[] }
): string {
  const words = (kind: "starts" | "gives") =>
    joinNames(
      locale,
      (w[kind] ?? []).map((v) => t(`plugins.${kind}.${v}`))
    );
  return t("plugins.work.line", { starts: words("starts"), gives: words("gives") });
}

export function RunWhenSection() {
  const { t, locale } = useI18n();
  const [data, setData] = useState<RunWhen | null>(null);
  const [busy, setBusy] = useState(false);
  const [note, setNote] = useState("");

  const run = useCallback(
    async (ask: () => Promise<RunWhen>, saved: string) => {
      setBusy(true);
      try {
        setData(await ask());
        setNote(saved);
      } catch (e) {
        setNote(refusalWords(t, e));
      } finally {
        setBusy(false);
      }
    },
    [t]
  );
  useEffect(() => {
    void run(pluginsApi.runWhen, "");
  }, [run]);

  const save = (part: string, choice: string) =>
    void run(() => pluginsApi.setRunWhen(part, choice), t("plugins.when.saved"));
  const word = (choice: string) => t(`plugins.when.${choice === "quiet" ? "quiet" : "any"}`);
  const name = (p: RunWhenPart) => p.names?.[locale] || p.names?.en || t(p.title_key);
  const choices = ["any", "quiet"].map((value) => ({ value, label: word(value) }));

  return (
    <section aria-labelledby="pu-when" id="when">
      <h3 id="pu-when">{t("plugins.when.title")}</h3>
      <p>{t("plugins.when.lead")}</p>
      {data && (
        <>
          <Select
            label={t("plugins.when.all")}
            value={data.all}
            disabled={busy}
            options={choices}
            onChange={(e) => save("", e.currentTarget.value)}
          />
          {data.watching && <p>{t("plugins.when.watching")}</p>}
          <div className="mkt-plugins__scroll">
            <table className="mkt-plugins__stages" data-testid="run-when">
              <thead>
                <tr>
                  <th>{t("plugins.usage.plugin")}</th>
                  <th>{t("plugins.work.title")}</th>
                  <th>{t("plugins.when.column")}</th>
                </tr>
              </thead>
              <tbody>
                {data.parts.map((p) => (
                  <tr key={p.id}>
                    <th scope="row">
                      <bdi>{name(p)}</bdi>
                    </th>
                    <td>{workWords(t, locale, p)}</td>
                    <td>
                      <Select
                        aria-label={t("plugins.when.of", { name: name(p) })}
                        value={p.choice}
                        disabled={busy}
                        options={[
                          {
                            value: "all",
                            label: t("plugins.when.follow", { choice: word(data.all) }),
                          },
                          ...choices,
                        ]}
                        onChange={(e) => save(p.id, e.currentTarget.value)}
                      />
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </>
      )}
      {note && <p role="status">{note}</p>}
    </section>
  );
}
