// Story 54.53: what every plugin costs the machine, at /settings/plugins/usage (admins). Two
// tables: the programs (each with its processor, graphics and memory use, what it keeps
// loaded and the plugins it runs; the database and the language model beside them), and the
// plugins (whether someone waits on each, its work now, and its part of the database's work).
// A number nobody could measure says so; none is made up.
import { useEffect, useState } from "react";
import { Link } from "react-router-dom";
import { Badge } from "@ds/components/Badge/Badge";
import { bidiIsolate, useI18n } from "../../lib/i18n";
import { pluginsApi, type PluginsUsage, type UsageProcess } from "../../lib/pluginsApi";
import { joinNames } from "./componentWords";
import { refusalWords, type T } from "./pluginWords";
import { RunWhenSection } from "./RunWhen";
import "./plugins.css";

/** How often the page asks again: the machine measures every five minutes, the queues move. */
const REFRESH_MS = 30_000;

type N = (v: number) => string;

function programName(t: T, u: UsageProcess): string {
  // ml-0, ml-1: one group, a line each
  const nth = /-(\d+)$/.exec(u.process)?.[1];
  return programKind(t, u) + (nth === undefined ? "" : ` ${Number(nth) + 1}`);
}

function programKind(t: T, u: UsageProcess): string {
  for (const key of [`plugins.group.${u.group}`, `components.${u.component}.title`]) {
    const hit = t(key);
    if (hit !== key) return hit;
  }
  return u.process;
}

function memoryWords(t: T, n: N, mb: number | undefined): string {
  if (mb === undefined) return "–";
  return mb >= 1024
    ? t("plugins.usage.gb", { gb: n(Math.round((mb / 1024) * 10) / 10) })
    : t("plugins.resources.mb", { mb: n(mb) });
}

function percent(t: T, n: N, v: number | undefined): string {
  return v === undefined ? "–" : t("plugins.usage.pct", { pct: n(v) });
}

/** What a program keeps loaded, each model said loaded or let go; else whether it runs. */
function Loaded({ u }: { u: UsageProcess }) {
  const { t } = useI18n();
  const models = u.models ?? [];
  if (!u.running) return <>{t("plugins.usage.stopped")}</>;
  if (models.length === 0) return <>{t("plugins.usage.runs")}</>;
  return (
    <ul className="mkt-plugins__models">
      {models.map((m) => (
        <li key={m.name}>
          <bdi dir="ltr">{m.name.split("/").pop()}</bdi>:{" "}
          {t(m.loaded ? "plugins.usage.loaded" : "plugins.usage.unloaded")}
        </li>
      ))}
    </ul>
  );
}

function Response({ value }: { value: string }) {
  const { t } = useI18n();
  return (
    <Badge tone={value === "interactive" ? "accent" : "neutral"}>
      {t(`plugins.usage.response.${value === "interactive" ? "interactive" : "background"}`)}
    </Badge>
  );
}

export function PluginUsage() {
  const { t, locale, n } = useI18n();
  const [usage, setUsage] = useState<PluginsUsage | null>(null);
  const [error, setError] = useState("");

  useEffect(() => {
    let live = true;
    const read = async () => {
      try {
        const u = await pluginsApi.usage();
        if (live) {
          setUsage(u);
          setError("");
        }
      } catch (e) {
        if (live) setError(refusalWords(t, e));
      }
    };
    void read();
    const timer = setInterval(() => {
      if (document.visibilityState !== "hidden") void read();
    }, REFRESH_MS);
    return () => {
      live = false;
      clearInterval(timer);
    };
  }, [t]);

  const nameOf = (id: string) => {
    const names = usage?.plugins.find((p) => p.id === id)?.names.name;
    return bidiIsolate(names?.[locale] || names?.en || id);
  };
  const machines = new Set((usage?.processes ?? []).map((u) => u.machine).filter(Boolean));
  const programs = [...(usage?.processes ?? [])].sort(
    (a, b) => (b.rss_mb ?? -1) - (a.rss_mb ?? -1)
  );
  const db = usage?.database;

  return (
    <div className="mkt-settings__panel mkt-plugins">
      <Link to="/settings/plugins" className="mkt-plugins__back">
        {t("plugins.page.back")}
      </Link>
      <h2>{t("plugins.usage.title")}</h2>
      <p className="mkt-plugins__lead">{t("plugins.usage.lead")}</p>
      {error && <p role="alert">{error}</p>}
      {!usage && !error && <p>{t("plugins.page.loading")}</p>}
      {usage && (
        <>
          <section aria-labelledby="pu-programs">
            <h3 id="pu-programs">{t("plugins.usage.programs")}</h3>
            <div className="mkt-plugins__scroll">
              <table className="mkt-plugins__stages" data-testid="usage-programs">
                <thead>
                  <tr>
                    <th>{t("plugins.resources.process")}</th>
                    {machines.size > 1 && <th>{t("plugins.resources.machine")}</th>}
                    <th>{t("plugins.resources.cpu")}</th>
                    <th>{t("plugins.usage.gpu")}</th>
                    <th>{t("plugins.resources.memory")}</th>
                    <th>{t("plugins.usage.state")}</th>
                    <th>{t("plugins.usage.used_by")}</th>
                  </tr>
                </thead>
                <tbody>
                  {programs.map((u) => {
                    const who = u.plugins.map(nameOf);
                    if (u.core) who.unshift(t("plugins.resources.maktaba_itself"));
                    return (
                      <tr key={`${u.machine}|${u.component}|${u.process}`}>
                        <th scope="row">
                          {programName(t, u)} <Response value={u.response} />
                        </th>
                        {machines.size > 1 && <td>{bidiIsolate(u.machine)}</td>}
                        <td>{percent(t, n, u.cpu_pct)}</td>
                        <td>
                          {percent(t, n, u.gpu_pct)}
                          {u.gpu_mb ? ` · ${memoryWords(t, n, u.gpu_mb)}` : ""}
                        </td>
                        <td>{memoryWords(t, n, u.rss_mb)}</td>
                        <td>
                          <Loaded u={u} />
                        </td>
                        <td>{who.length ? joinNames(locale, who) : "–"}</td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            </div>
            <p className="mkt-plugins__hint">{t("plugins.usage.programs_note")}</p>
          </section>
          <section aria-labelledby="pu-plugins">
            <h3 id="pu-plugins">{t("plugins.usage.plugins")}</h3>
            <div className="mkt-plugins__scroll">
              <table className="mkt-plugins__stages" data-testid="usage-plugins">
                <thead>
                  <tr>
                    <th>{t("plugins.usage.plugin")}</th>
                    <th>{t("plugins.usage.waits")}</th>
                    <th>{t("plugins.usage.work")}</th>
                    <th>{t("plugins.usage.db")}</th>
                  </tr>
                </thead>
                <tbody>
                  {usage.plugins.map((p) => (
                    <tr key={p.id}>
                      <th scope="row">
                        <Link to={`/settings/plugins/${encodeURIComponent(p.id)}`}>
                          {nameOf(p.id)}
                        </Link>
                      </th>
                      <td>
                        <Response value={p.response} />
                      </td>
                      <td>
                        {t(`plugins.usage.work.${p.work}`)}
                        {p.running + p.pending > 0 &&
                          ` (${t("plugins.resources.jobs_now", {
                            running: n(p.running),
                            pending: n(p.pending),
                          })})`}
                      </td>
                      <td>{percent(t, n, p.db_pct)}</td>
                    </tr>
                  ))}
                  {db && (
                    <tr>
                      <th scope="row">{t("plugins.resources.maktaba_itself")}</th>
                      <td>–</td>
                      <td>–</td>
                      <td>{percent(t, n, db.maktaba_pct)}</td>
                    </tr>
                  )}
                </tbody>
              </table>
            </div>
            <p className="mkt-plugins__hint">
              {db
                ? t("plugins.usage.db_note", { minutes: n(Math.round(db.window_s / 60)) })
                : t("plugins.usage.db_none")}
            </p>
          </section>
          <RunWhenSection />
          <section aria-labelledby="pu-rule">
            <h3 id="pu-rule">{t("plugins.usage.rule")}</h3>
            <p>{t("plugins.usage.rule_interactive")}</p>
            <p>{t("plugins.usage.rule_background")}</p>
          </section>
        </>
      )}
    </div>
  );
}
