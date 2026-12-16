// Settings → Storage & discovery (admins): a secure name for this home (Epic 50, story 50.37).
// Every home, linked to Maktaba Cloud or not, gets a public name and a certificate the system
// trusts, so TVs and AirPlay reach it on the network. On by default.
//
//   GET   /api/public-name       { enabled, state, name, not_after, error, lan_urls }
//   GET   /api/rules             the public_name section's enabled
//   PATCH /api/rules/public_name { set, reset }
//
// Viewed from the LAN, the page tries lan_urls from the browser, as direct access does: none
// answering means the router blocks DNS rebinding (direct.rebinding). A 404 (a machine joined
// to a home, or an older home) hides the card.
import { useCallback, useEffect, useState } from "react";
import { Toggle } from "@ds/components/Choice/Toggle";
import { useToast } from "@ds/components/Toast/Toast";
import { api, ApiError } from "../../lib/api";
import { useI18n } from "../../lib/i18n";
import { rulesApi, rulesError } from "../../lib/rulesApi";
import { DIRECT_POLL_MS, nameAnswers, onLAN } from "./DirectAccessSection";

export interface PublicNameStatus {
  enabled: boolean;
  state: "off" | "asking" | "pending" | "ok" | "failed" | "busy";
  name?: string;
  not_after?: string;
  error?: string;
  lan_urls?: string[];
}

/** The sentence for the state (the story's words); null while asking. */
export function publicNameKey(s: PublicNameStatus): string | null {
  if (!s.enabled) return "direct.publicName.off";
  switch (s.state) {
    case "ok":
      return "direct.publicName.ok";
    case "pending":
      return "direct.publicName.pending";
    case "failed":
      return "direct.publicName.failed";
    case "busy":
      return "direct.publicName.busy";
  }
  return null;
}

export function PublicNameSection({
  pollMs = DIRECT_POLL_MS,
  probe = nameAnswers,
  here = window.location.hostname,
}: {
  pollMs?: number;
  probe?: (url: string) => Promise<boolean>;
  here?: string;
}) {
  const { t, formatDate } = useI18n();
  const toast = useToast();
  const [status, setStatus] = useState<PublicNameStatus | null>(null);
  const [on, setOn] = useState<boolean | null>(null);
  const [absent, setAbsent] = useState(false);
  const [busy, setBusy] = useState(false);
  const [rebinding, setRebinding] = useState(false);

  const load = useCallback(async () => {
    try {
      const [s, r] = await Promise.all([
        api.get<PublicNameStatus>("/api/public-name"),
        rulesApi.list(),
      ]);
      setStatus(s);
      const sec = r.sections.find((x) => x.key === "public_name");
      if (sec) setOn(sec.fields.find((f) => f.name === "enabled")?.value !== false);
    } catch (e) {
      if (e instanceof ApiError && e.status === 404) setAbsent(true);
    }
  }, []);

  useEffect(() => {
    void load();
    const id = setInterval(() => void load(), pollMs);
    return () => clearInterval(id);
  }, [load, pollMs]);

  const lanKey = status?.enabled && onLAN(here) ? (status.lan_urls ?? []).join(" ") : "";
  useEffect(() => {
    setRebinding(false);
    if (lanKey === "") return;
    let live = true;
    void Promise.all(lanKey.split(" ").map((u) => probe(u))).then((ok) => {
      if (live) setRebinding(!ok.some(Boolean));
    });
    return () => {
      live = false;
    };
  }, [lanKey, probe]);

  if (absent) return null;

  async function toggle() {
    setBusy(true);
    try {
      await rulesApi.patch("public_name", { enabled: !on }, []);
      await load();
    } catch (e) {
      toast.show({ tone: "error", message: rulesError(e).message });
    } finally {
      setBusy(false);
    }
  }

  const key = status ? publicNameKey(status) : null;
  return (
    <section className="mkt-settings__panel" data-testid="public-name">
      <h2>{t("direct.publicName.title")}</h2>
      <Toggle
        checked={on === true}
        disabled={on === null || busy}
        onChange={() => void toggle()}
        label={t("direct.publicName.toggle")}
      />
      <p className="mkt-muted">{t("direct.publicName.what")}</p>
      {key && (
        <p role="status">
          {t(key, { date: status?.not_after ? formatDate(status.not_after) : "" })}
        </p>
      )}
      {rebinding && <p data-testid="public-name-rebinding">{t("direct.rebinding")}</p>}
    </section>
  );
}
