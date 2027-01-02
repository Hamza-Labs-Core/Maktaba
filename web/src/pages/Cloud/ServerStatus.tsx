// Maktaba Cloud status (web-pages-batch2): whether this home is connected, and for an admin the
// form that connects it (ConnectCloud.tsx).
//
//   GET /api/system/health   { status, services:{name:{status,checks?,reason?}} }
//   GET /api/system/version  { version, build_sha, ... }
//   GET /api/server/cloud    admins: the supervisor's view (CloudDoc)
//   GET /api/me/cloud-link   { available }: this home is connected, for everyone
//
// A server whose relay is a peer service (one named "cloud" or "relay") reports its tunnel in
// the health. A home whose supervisor runs the relay agent does not: there the supervisor, and
// the linked accounts, say that Maktaba Cloud accepted it, which the page shows as Linked and
// never as a live tunnel.
import { useCallback, useEffect, useState } from "react";
import { Card } from "@ds/components/Card/Card";
import { Badge } from "@ds/components/Badge/Badge";
import { EmptyState } from "@ds/components/EmptyState/EmptyState";
import { useI18n } from "../../lib/i18n";
import { api } from "../../lib/api";
import { useAuth } from "../../lib/auth";
import { RELAY_DOMAIN } from "../../lib/cloudStatus";
import { serverSettingsApi, type CloudDoc } from "../../lib/serverSettingsApi";
import { TitleRow } from "../../help/HelpLink";
import { ConnectForm, ConnectSteps, LinkAccountCard } from "./ConnectCloud";

interface ServiceSnapshot {
  status?: string | null;
  checks?: Record<string, { status: string; reason?: string } | null> | null;
  reason?: string | null;
}
interface Health {
  status: string;
  services?: Record<string, ServiceSnapshot | null> | null;
}
interface Version {
  version: string;
  build_sha: string;
}

const REFRESH_MS = 30_000;
/** After Connect, while the server restarts: how often the page looks, and for how long. */
const CONNECT_POLL_MS = 3_000;
const CONNECT_WAIT_MS = 120_000;

function findCloudService(services: Health["services"]): [string, ServiceSnapshot | null] | null {
  // `services` can be null / missing (same bug class as Live TV hosts: null).
  for (const [name, svc] of Object.entries(services ?? {})) {
    if (/cloud|relay|tunnel/i.test(name)) return [name, svc];
  }
  return null;
}

export function ServerStatus() {
  const { t } = useI18n();
  const { user } = useAuth();
  const admin = user?.is_admin === true;
  const [health, setHealth] = useState<Health | null>(null);
  const [version, setVersion] = useState<Version | null>(null);
  const [healthErr, setHealthErr] = useState(false);
  // undefined: not answered yet; null: no answer (not an admin, an older server)
  const [home, setHome] = useState<CloudDoc | null | undefined>(admin ? undefined : null);
  const [linkable, setLinkable] = useState(false);
  const [connecting, setConnecting] = useState(false);

  const refresh = useCallback(() => {
    api
      .get<Health>("/api/system/health")
      .then((h) => {
        // 200 with `null` or an HTML page (string) is not a health report.
        if (!h || typeof h !== "object") throw new Error("not a health report");
        setHealth(h);
        setHealthErr(false);
      })
      .catch(() => setHealthErr(true));
    api
      .get<Version>("/api/system/version")
      .then(setVersion)
      .catch(() => setVersion(null));
    api
      .get<{ available?: boolean } | null>("/api/me/cloud-link")
      .then((l) => setLinkable(l?.available === true))
      .catch(() => {
        // no answer says nothing new: keep what is known
      });
    if (admin) {
      serverSettingsApi
        .cloud()
        .then((d) => setHome(d && typeof d === "object" ? d : null))
        .catch(() => setHome((known) => known ?? null));
    }
  }, [admin]);

  useEffect(() => {
    refresh();
    const id = setInterval(refresh, REFRESH_MS);
    return () => clearInterval(id);
  }, [refresh]);

  const cloud = health ? findCloudService(health.services) : null;
  const doc = home?.available ? home : null;
  const linked = doc?.claimed === true || linkable;
  const waiting = connecting && !linked && cloud === null;

  useEffect(() => {
    if (!waiting) return;
    const poll = setInterval(refresh, CONNECT_POLL_MS);
    const stop = setTimeout(() => setConnecting(false), CONNECT_WAIT_MS);
    return () => {
      clearInterval(poll);
      clearTimeout(stop);
    };
  }, [waiting, refresh]);

  return (
    <section className="mkt-page mkt-cloud-status">
      <header className="mkt-page__header">
        <TitleRow>
          <h1>{t("cloud.status.title")}</h1>
        </TitleRow>
        <span className="mkt-muted">{t("health.autoRefresh")}</span>
      </header>

      {waiting ? (
        // the server is restarting: no answer from it is expected, not "Down"
        <Card>
          <p role="status">{t("cloud.connect.connecting")}</p>
        </Card>
      ) : healthErr ? (
        <Card className="mkt-stat">
          <strong>{t("cloud.status.tunnel")}</strong>
          <Badge tone="error">{t("health.status.down")}</Badge>
          <p className="mkt-muted">{t("cloud.status.unreachable")}</p>
        </Card>
      ) : health === null || (home === undefined && cloud === null) ? (
        <p className="mkt-loading">{t("common.loading")}</p>
      ) : cloud !== null ? (
        <>
          <ConnectedView name={cloud[0]} svc={cloud[1]} version={version} />
          <LinkAccountCard />
        </>
      ) : linked ? (
        <>
          <div className="mkt-stage-cards">
            <Card className="mkt-stat">
              <strong>{t("cloud.status.link")}</strong>
              <Badge tone="success">{t("cloud.status.linked")}</Badge>
            </Card>
            {doc?.slug && (
              <Card className="mkt-stat">
                <strong>{t("cloud.status.address")}</strong>
                <span className="mkt-mono" dir="ltr">{`${doc.slug}.${RELAY_DOMAIN}`}</span>
              </Card>
            )}
          </div>
          <LinkAccountCard />
        </>
      ) : (
        <>
          <EmptyState
            title={t("cloud.status.notConfigured.title")}
            description={t("cloud.status.notConfigured.desc")}
          />
          {doc?.configured && <p role="status">{t("cloud.connect.pending")}</p>}
          {doc?.can_connect ? (
            <ConnectForm slug={doc.slug} name={doc.name} onConnecting={() => setConnecting(true)} />
          ) : (
            <ConnectSteps admin={admin} />
          )}
        </>
      )}
    </section>
  );
}

function ConnectedView({
  name,
  svc,
  version,
}: {
  name: string;
  svc: ServiceSnapshot | null;
  version: Version | null;
}) {
  const { t } = useI18n();
  const s = typeof svc?.status === "string" ? svc.status.toLowerCase() : "";
  const up = s === "ok" || s === "up" || s === "healthy" || s === "ready";
  const heartbeat = svc?.checks?.heartbeat?.reason ?? svc?.reason ?? null;

  return (
    <div className="mkt-stage-cards">
      <Card className="mkt-stat">
        <strong>{t("cloud.status.tunnel")}</strong>
        <Badge tone={up ? "success" : "error"}>
          {up ? t("cloud.status.connected") : t("cloud.status.disconnected")}
        </Badge>
      </Card>
      <Card className="mkt-stat">
        <strong>{t("cloud.status.serverId")}</strong>
        <span className="mkt-mono">{version?.build_sha?.slice(0, 12) || name}</span>
      </Card>
      <Card className="mkt-stat">
        <strong>{t("cloud.status.heartbeat")}</strong>
        <span>{heartbeat || t("cloud.status.noData")}</span>
      </Card>
      <Card className="mkt-stat">
        <strong>{t("cloud.status.bandwidth")}</strong>
        <span className="mkt-muted">{t("cloud.status.noData")}</span>
      </Card>
    </div>
  );
}
