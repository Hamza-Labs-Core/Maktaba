// "Connect a home" on /homes: a claim code for a home that is not in this cloud account yet
// (POST /v1/servers/claims: 8 characters, 10 minutes, one use), with what to do with it on the
// home: Manage → System → Cloud status takes the code, and Account → Linked accounts then links
// the person's own account there, which is what puts the home in the list above.
import { useEffect, useState } from "react";
import { Button } from "@ds/components/Button/Button";
import { Card } from "@ds/components/Card/Card";
import { copyText } from "../../../src/lib/clipboard";
import { api } from "../shared/api";
import { useI18n } from "../shared/i18n";
import { Banner, useErrorMessage } from "../shared/ui";

/** POST /v1/servers/claims. */
interface Claim {
  code: string;
  expires_at: string;
}

/** True once the time `at` has passed (false for none, or one that cannot be read). */
function useExpired(at: string | undefined): boolean {
  const [expired, setExpired] = useState(false);
  useEffect(() => {
    setExpired(false);
    const ms = at ? Date.parse(at) - Date.now() : NaN;
    if (Number.isNaN(ms)) return;
    const timer = setTimeout(() => setExpired(true), Math.max(0, ms));
    return () => clearTimeout(timer);
  }, [at]);
  return expired;
}

export function ConnectHome() {
  const { t, formatDate } = useI18n();
  const errorMessage = useErrorMessage();
  const [claim, setClaim] = useState<Claim | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>(null);
  const [copied, setCopied] = useState<"copied" | "failed" | null>(null);
  const expired = useExpired(claim?.expires_at);

  async function mint() {
    setBusy(true);
    setError(null);
    setCopied(null);
    try {
      setClaim(await api.post<Claim>("/v1/servers/claims"));
    } catch (e) {
      setError(e);
    } finally {
      setBusy(false);
    }
  }

  return (
    <Card role="region" aria-labelledby="connect-home">
      <h2 id="connect-home">{t("homes.connect.title")}</h2>
      <p className="mkc-muted">{t("homes.connect.intro")}</p>
      {error !== null && <Banner tone="error">{errorMessage(error)}</Banner>}
      {claim && !expired && (
        <>
          <div className="mkc-row">
            <span className="mkc-muted">{t("homes.connect.code")}</span>
            <code className="mkc-claim" dir="ltr" data-testid="claim-code">
              {claim.code}
            </code>
            <Button
              variant="secondary"
              size="sm"
              onClick={() =>
                void copyText(claim.code).then((ok) => setCopied(ok ? "copied" : "failed"))
              }
            >
              {copied === "copied" ? t("homes.connect.copied") : t("homes.connect.copy")}
            </Button>
          </div>
          {copied === "failed" && <p role="status">{t("homes.connect.copyFailed")}</p>}
          <p className="mkc-muted">
            {t("homes.connect.expires", { time: formatDate(claim.expires_at) })}
          </p>
        </>
      )}
      {claim && expired && <Banner tone="warn">{t("homes.connect.expired")}</Banner>}
      <ol className="mkc-guide">
        <li>{t("homes.connect.step1")}</li>
        <li>{t("homes.connect.step2")}</li>
      </ol>
      <Button
        variant={claim && !expired ? "secondary" : "primary"}
        loading={busy}
        onClick={() => void mint()}
      >
        {claim ? t("homes.connect.newCode") : t("homes.connect.getCode")}
      </Button>
    </Card>
  );
}
