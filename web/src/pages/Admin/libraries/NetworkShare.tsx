// The folder picker's network shares: a place whose share is not connected, with
// Reconnect, its progress and why it failed (or what to run where the server cannot
// mount), and the form that adds an NFS share as a new place. They sit inside the
// library's own form, so nothing here is a <form> or submits it.
import { useId, useState } from "react";
import { Button } from "@ds/components/Button/Button";
import { ApiError } from "../../../lib/api";
import { clusterApi } from "../../../lib/clusterApi";
import { useI18n } from "../../../lib/i18n";
import { problemMessage, type Place } from "../../../lib/libraryAdminApi";
import { remountCodeText } from "../../../lib/remountText";

const HOME = "home";
/** a request older than this no longer holds the server (the API's RemountStale) */
const STALE_MS = 5 * 60_000;
const RUN_KEYS: Record<string, string> = {
  needs_root: "health.storage.runAsRoot",
  container: "health.storage.runOnHost",
};
/** where an address typed here leads somewhere: the server mounts it, or says the command */
const TAKES_ADDRESS = new Set(["no_definition", "needs_root", "container"]);

/** The share is being connected now (asked by someone, or by the server itself). */
export function isConnecting(p: Place): boolean {
  const r = p.share?.request;
  return (
    p.share?.state === "disconnected" &&
    !!r &&
    (r.state === "requested" || r.state === "running") &&
    Date.now() - Date.parse(r.requested_at) < STALE_MS
  );
}

const isConflict = (e: unknown, reason?: string) =>
  e instanceof ApiError &&
  e.status === 409 &&
  (reason === undefined || (e.problem as { reason?: unknown }).reason === reason);

/** "smb://nas/Media", "//nas/Media" or "\\\\nas\\Media": a Windows share, not NFS. */
const looksLikeSMB = (host: string) => /^(smb:|cifs:|\/\/|\\\\)/i.test(host.trim());

/** An NFS address typed in one go ("nas:/volume1/Media", "nfs://nas/volume1/Media"). */
export function splitAddress(host: string): { host: string; export: string } | null {
  const m = /^(?:nfs:\/\/([^/]+)|(\[[^\]]+\]|[^/:]+):)(\/(?!\/).+)$/i.exec(host.trim());
  return m ? { host: (m[1] ?? m[2])!, export: m[3]! } : null;
}

/** The NFS server and export of a share, as a group with its own button. */
function AddressFields({
  title,
  submit,
  onSubmit,
  onCancel,
}: {
  title: string;
  submit: string;
  onSubmit: (a: { host: string; export: string }) => Promise<void>;
  onCancel?: () => void;
}) {
  const { t } = useI18n();
  const id = useId();
  const [host, setHost] = useState("");
  const [path, setPath] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const smb = looksLikeSMB(host);

  async function send() {
    if (busy || smb || !host.trim() || !path.trim()) return;
    setBusy(true);
    setError("");
    try {
      await onSubmit({ host: host.trim(), export: path.trim() });
    } catch (e) {
      setError(
        e instanceof ApiError && e.status === 400
          ? t("libraryAdmin.picker.share.badAddress")
          : isConflict(e, "pending")
            ? t("libraryAdmin.picker.share.busy")
            : problemMessage(e, t("common.error"))
      );
    } finally {
      setBusy(false);
    }
  }
  const enter = (e: React.KeyboardEvent) => {
    if (e.key !== "Enter") return;
    e.preventDefault(); // never the library's own form
    void send();
  };
  return (
    <div className="mkt-libadmin__share-form" role="group" aria-label={title}>
      <label htmlFor={`${id}h`}>{t("libraryAdmin.picker.share.host")}</label>
      <input
        id={`${id}h`}
        className="mkt-input"
        dir="ltr"
        value={host}
        placeholder="192.168.1.10"
        onKeyDown={enter}
        onChange={(e) => setHost(e.target.value)}
        onBlur={() => {
          // a whole address was typed or pasted here: each part to its field
          const both = splitAddress(host);
          if (!both) return;
          setHost(both.host);
          setPath(both.export);
        }}
      />
      <label htmlFor={`${id}e`}>{t("libraryAdmin.picker.share.export")}</label>
      <input
        id={`${id}e`}
        className="mkt-input"
        dir="ltr"
        value={path}
        placeholder="/volume1/Media"
        onKeyDown={enter}
        onChange={(e) => setPath(e.target.value)}
      />
      <p className="mkt-muted mkt-libadmin__small" role={smb ? "alert" : undefined}>
        {t("libraryAdmin.picker.share.smb")}
      </p>
      {error && (
        <p className="mkt-error" role="alert">
          {error}
        </p>
      )}
      <div className="mkt-libadmin__picker-bar">
        <Button
          type="button"
          size="sm"
          onClick={() => void send()}
          disabled={busy || smb || !host.trim() || !path.trim()}
        >
          {submit}
        </Button>
        {onCancel && (
          <Button type="button" size="sm" variant="ghost" onClick={onCancel}>
            {t("common.cancel")}
          </Button>
        )}
      </div>
    </div>
  );
}

/** A place whose share is not connected, or does not answer. */
export function DisconnectedPlace({
  place,
  onAsked,
  onForgotten,
}: {
  place: Place;
  /** the server was asked to connect it: watch for it */
  onAsked: () => void;
  onForgotten: () => void;
}) {
  const { t } = useI18n();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const share = place.share!;
  const machine = t("libraryAdmin.picker.share.server");
  const connecting = isConnecting(place);
  const req = share.request;

  /** Runs one action; a conflict says what holds it. */
  async function run(action: () => Promise<unknown>, done: () => void) {
    setBusy(true);
    setError("");
    try {
      await action();
      done();
    } catch (e) {
      if (isConflict(e, "in_use")) setError(t("libraryAdmin.picker.share.inUse"));
      else if (isConflict(e)) {
        // another connection is under way: this one is asked again once it is over
        setError(t("libraryAdmin.picker.share.busy"));
        done();
      } else setError(problemMessage(e, t("common.error")));
    } finally {
      setBusy(false);
    }
  }
  return (
    <li className="mkt-libadmin__share" data-testid={`share-${place.local_path}`}>
      <div>
        <bdi>{place.name}</bdi>{" "}
        <bdi dir="ltr" className="mkt-muted mkt-libadmin__path">
          {place.path}
        </bdi>
      </div>
      <p role="status">
        {connecting
          ? t("libraryAdmin.picker.share.connecting")
          : t(`libraryAdmin.picker.share.${share.state}`)}
      </p>
      {share.mount && (
        <p className="mkt-muted mkt-libadmin__small">
          {t("libraryAdmin.picker.share.address")}{" "}
          <bdi dir="ltr" className="mkt-libadmin__path">
            {`${share.mount.host}:${share.mount.export}`}
          </bdi>
        </p>
      )}
      {!connecting && req?.state === "failed" && (
        <p className="mkt-error">
          {t("libraryAdmin.picker.share.failed", {
            why: remountCodeText(t, req.code, machine, req.message),
          })}
        </p>
      )}
      {error && (
        <p className="mkt-error" role="alert">
          {error}
        </p>
      )}
      {share.state === "disconnected" && (
        <>
          {share.command && (
            <>
              <p>{t(RUN_KEYS[share.code] ?? "health.storage.runThis", { machine })}</p>
              <pre className="mkt-libadmin__share-cmd" dir="ltr">
                <code>{share.command}</code>
              </pre>
            </>
          )}
          {!share.supported && !share.command && !TAKES_ADDRESS.has(share.code) && (
            <p>{remountCodeText(t, share.code, machine)}</p>
          )}
          {!share.mount && TAKES_ADDRESS.has(share.code) && (
            <>
              <p>{t("libraryAdmin.picker.share.whereIsIt")}</p>
              <AddressFields
                title={t("libraryAdmin.picker.share.addressOf", { name: place.name })}
                submit={t("libraryAdmin.picker.share.connect")}
                onSubmit={async (a) => {
                  await clusterApi.putMount(HOME, { local: place.local_path, options: "", ...a });
                  if (share.code === "no_definition")
                    await clusterApi.remount(HOME, place.local_path);
                  onAsked();
                }}
              />
            </>
          )}
          <div className="mkt-libadmin__picker-bar">
            {share.supported && (
              <Button
                type="button"
                size="sm"
                disabled={busy || connecting}
                onClick={() => void run(() => clusterApi.remount(HOME, place.local_path), onAsked)}
              >
                {t("libraryAdmin.picker.share.reconnect")}
              </Button>
            )}
            {share.network && !connecting && (
              <Button
                type="button"
                size="sm"
                variant="ghost"
                disabled={busy}
                onClick={() =>
                  void run(() => clusterApi.forgetNetworkFolder(place.local_path), onForgotten)
                }
              >
                {t("libraryAdmin.picker.share.forget")}
              </Button>
            )}
          </div>
        </>
      )}
    </li>
  );
}

/** Adds an NFS share of the network as a place to browse. */
export function AddNetworkFolder({
  available,
  code,
  onAdded,
}: {
  available: boolean;
  code: string;
  /** the folder the share opens at, on the server */
  onAdded: (local: string) => void;
}) {
  const { t } = useI18n();
  const [open, setOpen] = useState(false);
  if (!open)
    return (
      <Button type="button" size="sm" variant="secondary" onClick={() => setOpen(true)}>
        {t("libraryAdmin.picker.share.add")}
      </Button>
    );
  if (!available)
    return (
      <div className="mkt-libadmin__share-form">
        <p>{remountCodeText(t, code, t("libraryAdmin.picker.share.server"))}</p>
        <p className="mkt-muted">{t("libraryAdmin.picker.share.addByHand")}</p>
      </div>
    );
  return (
    <AddressFields
      title={t("libraryAdmin.picker.share.add")}
      submit={t("libraryAdmin.picker.share.connect")}
      onCancel={() => setOpen(false)}
      onSubmit={async (a) => {
        const r = await clusterApi.addNetworkFolder(a);
        setOpen(false);
        onAdded(r.local.replace(/\/$/, ""));
      }}
    />
  );
}
