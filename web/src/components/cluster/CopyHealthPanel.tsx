// A full machine's copy of this home's database, in detail (Admin > Machines, Epic 37):
// each table still being copied (copying, catching up, or stuck: nothing moved for five
// minutes), the slots the home keeps for it with the changes each holds against the cap,
// and Repair, which runs now what the home does every minute (a stuck table's copy
// restarted, a slot no table needs dropped). Admin only: the API checks it.
import { useCallback, useState } from "react";
import { Badge } from "@ds/components/Badge/Badge";
import { Button } from "@ds/components/Button/Button";
import { ApiError } from "../../lib/api";
import { clusterApi, type CopyAction, type CopyHealth, type CopyTable } from "../../lib/clusterApi";
import { useI18n } from "../../lib/i18n";
import { useClusterFmt } from "./format";

const TABLE_TONE: Record<string, "neutral" | "accent" | "success" | "warn" | "error"> = {
  waiting: "neutral",
  copying: "accent",
  catching_up: "accent",
  done: "success",
  stuck: "error",
};

function minutes(s: number): number {
  return Math.max(1, Math.round(s / 60));
}

export function CopyHealthPanel({ nodeId }: { nodeId: string }) {
  const { t } = useI18n();
  const f = useClusterFmt();
  const [health, setHealth] = useState<CopyHealth | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [done, setDone] = useState<CopyAction[] | null>(null);

  const problem = useCallback(
    (e: unknown) =>
      setError(e instanceof ApiError ? e.problem.detail || e.problem.title : t("common.error")),
    [t]
  );
  const load = useCallback(() => {
    setError(null);
    clusterApi.copyHealth(nodeId).then(setHealth).catch(problem);
  }, [nodeId, problem]);
  const repair = () => {
    setBusy(true);
    setError(null);
    clusterApi
      .repairCopy(nodeId)
      .then((h) => {
        setHealth(h);
        setDone(h.actions ?? []);
      })
      .catch(problem)
      .finally(() => setBusy(false));
  };

  const tableState = (tb: CopyTable) => {
    const word = t(`machines.copyHealth.state.${tb.state}`);
    return word === `machines.copyHealth.state.${tb.state}` ? tb.state : word;
  };
  const actionText = (a: CopyAction) => {
    const vars = {
      table: a.table ?? "",
      slot: a.slot ?? "",
      minutes: String(minutes(a.idle_s ?? 0)),
      held: f.bytes(a.held_bytes ?? 0),
    };
    const key = `machines.copyHealth.action.${a.kind}`;
    const text = t(key, vars);
    const line = text === key ? a.kind : text;
    return a.error ? `${line} ${t("machines.copyHealth.actionFailed", { error: a.error })}` : line;
  };
  const stuck = health?.tables.filter((tb) => tb.state === "stuck").length ?? 0;
  const orphans = health?.slots.filter((s) => s.kind === "orphan").length ?? 0;

  return (
    <details
      className="mkt-mc-note"
      data-testid="copy-health"
      onToggle={(e) => {
        if ((e.currentTarget as HTMLDetailsElement).open && !health) load();
      }}
    >
      <summary>{t("machines.copyHealth.title")}</summary>
      {error && (
        <p className="mkt-mc-note mkt-mc-note--warn" role="alert">
          {error}
        </p>
      )}
      {!health && !error && <p className="mkt-mc-muted">{t("common.loading")}</p>}
      {health && (
        <>
          <p className="mkt-mc-muted">
            {health.cap_bytes >= 0
              ? t("machines.copyHealth.cap", { cap: f.bytes(health.cap_bytes) })
              : t("machines.copyHealth.noCap")}
          </p>
          {(stuck > 0 || orphans > 0) && (
            <p className="mkt-mc-note mkt-mc-note--warn" role="note">
              {t("machines.copyHealth.attention", {
                stuck: String(stuck),
                orphans: String(orphans),
              })}
            </p>
          )}
          <h4>{t("machines.copyHealth.tables")}</h4>
          {health.tables.length === 0 ? (
            <p className="mkt-mc-muted">{t("machines.copyHealth.allCopied")}</p>
          ) : (
            <div className="mkt-mc-table-wrap">
              <table className="mkt-mc-table">
                <thead>
                  <tr>
                    <th scope="col">{t("machines.copyHealth.col.table")}</th>
                    <th scope="col">{t("machines.copyHealth.col.state")}</th>
                    <th scope="col">{t("machines.copyHealth.col.received")}</th>
                    <th scope="col">{t("machines.copyHealth.col.held")}</th>
                  </tr>
                </thead>
                <tbody>
                  {health.tables.map((tb) => (
                    <tr key={tb.table} data-testid={`copy-table-${tb.table}`}>
                      <td dir="ltr">{tb.table}</td>
                      <td>
                        <Badge tone={TABLE_TONE[tb.state] ?? "neutral"}>{tableState(tb)}</Badge>
                        {tb.state === "stuck" && (
                          <span className="mkt-mc-muted">
                            {" "}
                            {t("machines.copyHealth.idle", { minutes: String(minutes(tb.idle_s)) })}
                          </span>
                        )}
                        {(tb.restarts ?? 0) > 0 && (
                          <span className="mkt-mc-muted">
                            {" "}
                            {t("machines.copyHealth.restarts", { n: String(tb.restarts) })}
                          </span>
                        )}
                      </td>
                      <td>{tb.received_bytes >= 0 ? f.bytes(tb.received_bytes) : "–"}</td>
                      <td>{tb.held_bytes >= 0 ? f.bytes(tb.held_bytes) : "–"}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
          <h4>{t("machines.copyHealth.slots")}</h4>
          <ul className="mkt-mc-copy-list">
            {health.slots.map((s) => (
              <li key={s.name} data-testid={`copy-slot-${s.name}`}>
                <span dir="ltr">{s.table ?? s.name}</span>{" "}
                <Badge tone={s.kind === "orphan" ? "warn" : "neutral"}>
                  {t(`machines.copyHealth.kind.${s.kind}`)}
                </Badge>{" "}
                <span className="mkt-mc-muted">
                  {s.held_bytes >= 0
                    ? t("machines.copyHealth.holds", { held: f.bytes(s.held_bytes) })
                    : t("machines.copyHealth.lost")}
                  {s.streaming ? ` · ${t("machines.copyHealth.streaming")}` : ""}
                </span>
              </li>
            ))}
          </ul>
          <p className="mkt-mc-muted">{t("machines.copyHealth.repairWhat")}</p>
          <Button size="sm" variant="secondary" loading={busy} onClick={repair}>
            {t("machines.copyHealth.repair")}
          </Button>
          {done && (
            <div role="status" data-testid="copy-repaired">
              {done.length === 0 ? (
                <p>{t("machines.copyHealth.nothingToDo")}</p>
              ) : (
                <ul className="mkt-mc-copy-list">
                  {done.map((a, i) => (
                    <li key={i}>{actionText(a)}</li>
                  ))}
                </ul>
              )}
            </div>
          )}
        </>
      )}
    </details>
  );
}
