// A machine that cannot read its libraries (System health → Dependencies → library
// storage, GET /api/admin/system/status kind storage_check): the folders of its path map
// and why each fails (the share is not mounted, an empty mount point its dropped mount
// left, no permission, files not there), how the folder is mounted, and the fix: Remount
// when the machine can mount it itself (POST /api/cluster/storage/remount, admin only on
// the server), else exactly what to run on that machine. With no definition yet, the
// admin can give the NFS export here (PUT /api/cluster/storage/mounts/{machine}).
// Meanwhile the jobs that need the files wait parked and resume by themselves.
import { useState } from "react";
import { Button } from "@ds/components/Button/Button";
import { ApiError } from "../../lib/api";
import { clusterApi, type MountDef, type RemountRequest } from "../../lib/clusterApi";
import { useI18n } from "../../lib/i18n";
import type { StatusItem } from "../../lib/systemStatus";
import { useFmt } from "../../components/queue/format";

interface Diag {
  prefix: string | null;
  local: string;
  cause: string;
  libraries?: string[];
  mount?: MountDef | null;
  remount?: { supported: boolean; code: string } | null;
}

const CAUSES = new Set(["mount_missing", "empty_mount_point", "permission", "files_missing"]);
const CODES = new Set([
  "mounted",
  "already_mounted",
  "not_empty",
  "mount_failed",
  "no_definition",
  "not_in_path_map",
  "invalid_definition",
  "needs_root",
  "unsupported_platform",
  "smb",
]);
/** a dropped mount: what a definition and a remount can fix */
const MOUNT_CAUSES = new Set(["mount_missing", "empty_mount_point"]);

export function StorageProblem({ it }: { it: StatusItem }) {
  const { t } = useI18n();
  const fmt = useFmt();
  const d = it.details ?? {};
  const machineId = typeof d.machine_id === "string" ? d.machine_id : "";
  const machine = it.name;
  const pathMap = (d.path_map ?? {}) as Record<string, string>;
  const diagnosis = (Array.isArray(d.diagnosis) ? d.diagnosis : []) as Diag[];
  const first = diagnosis[0];
  const [req, setReq] = useState<RemountRequest | null>(
    (d.remount_request as RemountRequest | undefined) ?? null
  );
  const [saved, setSaved] = useState<MountDef | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [form, setForm] = useState({ host: "", export: "", options: "rw" });

  const mount = saved ?? first?.mount ?? null;
  const code = typeof d.remount_code === "string" ? d.remount_code : first?.remount?.code;
  // a definition saved here is remounted by a machine that mounts as its user (the
  // server and the machine check it again)
  const canRemount = d.remount_supported === true || (saved !== null && code === "no_definition");
  const pending = req && (req.state === "requested" || req.state === "running");
  const command = typeof d.command === "string" ? d.command : "";

  const why = (e: unknown) =>
    e instanceof ApiError
      ? e.problem.detail || e.problem.title || t("common.error")
      : t("common.error");

  const remount = () => {
    if (!first) return;
    setBusy(true);
    setError("");
    clusterApi
      .remount(machineId, first.local)
      .then((r) => setReq(r.remount))
      .catch((e: unknown) =>
        setError(e instanceof ApiError && e.status === 409 ? t("health.storage.pending") : why(e))
      )
      .finally(() => setBusy(false));
  };

  const save = () => {
    if (!first) return;
    setBusy(true);
    setError("");
    clusterApi
      .putMount(machineId, { local: first.local, ...form })
      .then((r) => {
        const def = r.mounts.find((m) => m.local === first.local) ?? null;
        setSaved(def);
      })
      .catch((e: unknown) => setError(why(e)))
      .finally(() => setBusy(false));
  };

  const codeText = (c?: string, message?: string | null) => {
    if (!c) return "";
    return CODES.has(c)
      ? t(`health.storage.code.${c}`, { message: message ?? "", machine })
      : `${c}${message ? `: ${message}` : ""}`;
  };

  return (
    <div className="mkt-health-storage" data-testid={`storage-problem-${machineId}`}>
      {Object.keys(pathMap).length > 0 && (
        <div>
          <span className="mkt-muted">{t("health.storage.pathMap")}</span>
          <ul className="mkt-health-storage__map">
            {Object.entries(pathMap).map(([from, to]) => (
              <li key={from} dir="ltr">
                <code>{from}</code> → <code>{to}</code>
              </li>
            ))}
          </ul>
        </div>
      )}
      {diagnosis.length > 0 && (
        <ul className="mkt-health-storage__folders">
          {diagnosis.map((g) => (
            <li key={g.local}>
              <code dir="ltr">{g.local}</code>{" "}
              {CAUSES.has(g.cause) ? t(`health.storage.cause.${g.cause}`) : g.cause}
            </li>
          ))}
        </ul>
      )}
      {mount && (
        <p className="mkt-muted">
          {t(mount.origin === "admin" ? "health.storage.mountGiven" : "health.storage.mountLearnt")}{" "}
          <code dir="ltr">{`${mount.host}:${mount.export}${mount.options ? ` (${mount.options})` : ""}`}</code>
        </p>
      )}
      <p className="mkt-muted">{t("health.storage.waiting")}</p>

      {req && (
        <p role="status" data-testid="storage-remount-state">
          {req.state === "requested" &&
            t("health.storage.state.requested", { time: fmt.ago(req.requested_at) })}
          {req.state === "running" && t("health.storage.state.running")}
          {req.state === "done" &&
            t("health.storage.state.done", {
              time: req.finished_at ? fmt.ago(req.finished_at) : "",
              why: codeText(req.code),
            })}
          {req.state === "failed" &&
            t("health.storage.state.failed", { why: codeText(req.code, req.message) })}
        </p>
      )}

      {canRemount && first && (
        <div className="mkt-health-storage__actions">
          <Button size="sm" onClick={remount} disabled={busy || !!pending}>
            {busy || pending ? t("health.storage.remounting") : t("health.storage.remount")}
          </Button>
        </div>
      )}

      {!canRemount && command && (
        <div>
          <p>
            {t(code === "needs_root" ? "health.storage.runAsRoot" : "health.storage.runThis", {
              machine,
            })}
          </p>
          <pre className="mkt-health-storage__cmd" dir="ltr">
            <code>{command}</code>
          </pre>
        </div>
      )}
      {!canRemount && !command && code === "smb" && <p>{t("health.storage.smb", { machine })}</p>}
      {!canRemount && first?.cause === "permission" && (
        <p>{t("health.storage.permissionFix", { machine, local: first.local })}</p>
      )}
      {!canRemount && first?.cause === "files_missing" && <p>{t("health.storage.filesFix")}</p>}

      {!mount && first && MOUNT_CAUSES.has(first.cause) && (
        <form
          className="mkt-health-storage__form"
          onSubmit={(e) => {
            e.preventDefault();
            save();
          }}
        >
          <p className="mkt-muted">{t("health.storage.define")}</p>
          <label>
            {t("health.storage.host")}
            <input
              dir="ltr"
              required
              value={form.host}
              placeholder="192.168.1.10"
              onChange={(e) => setForm({ ...form, host: e.target.value })}
            />
          </label>
          <label>
            {t("health.storage.export")}
            <input
              dir="ltr"
              required
              value={form.export}
              placeholder="/volume1/Media"
              onChange={(e) => setForm({ ...form, export: e.target.value })}
            />
          </label>
          <label>
            {t("health.storage.options")}
            <input
              dir="ltr"
              value={form.options}
              onChange={(e) => setForm({ ...form, options: e.target.value })}
            />
          </label>
          <Button size="sm" variant="secondary" type="submit" disabled={busy}>
            {t("health.storage.save")}
          </Button>
        </form>
      )}
      {error && (
        <p role="alert" className="mkt-health-storage__error">
          {error}
        </p>
      )}
    </div>
  );
}
