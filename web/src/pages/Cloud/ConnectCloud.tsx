// Connecting this home to Maktaba Cloud, on the Cloud status page (ServerStatus.tsx): the
// admin's form, the instructions where the form cannot work, and the way on to Linked accounts
// once the home is connected.
//
//   POST /api/server/cloud/connect { claim_code, slug, name? } -> 202, and the server restarts;
//   422 { errors: [{ field, message }] }; 409 { error, detail } (already_claimed, ...)
import { useState, type FormEvent } from "react";
import { Link } from "react-router-dom";
import { Button } from "@ds/components/Button/Button";
import { Card } from "@ds/components/Card/Card";
import { Input } from "@ds/components/Input/Input";
import { ApiError } from "../../lib/api";
import { RELAY_DOMAIN } from "../../lib/cloudStatus";
import { useI18n } from "../../lib/i18n";
import { fieldErrors, problemMessage } from "../../lib/libraryAdminApi";
import { serverSettingsApi } from "../../lib/serverSettingsApi";

/** Maktaba Cloud's page that gives a claim code. */
export const CLOUD_HOMES_URL = "https://app.maktaba.tv/homes";

// As the server checks them (cmd/maktaba-server/serve_cloud.go).
const CODE_RE = /^[A-Z0-9]{8}$/;
const SLUG_RE = /^[a-z0-9][a-z0-9-]{0,28}[a-z0-9]$/;
const NAME_MAX = 60;

const FIELDS = ["claim_code", "slug", "name"] as const;
type Field = (typeof FIELDS)[number];

function CloudHomesLink() {
  return (
    <a href={CLOUD_HOMES_URL} target="_blank" rel="noreferrer" dir="ltr">
      {CLOUD_HOMES_URL.replace("https://", "")}
    </a>
  );
}

export function ConnectForm({
  slug: savedSlug = "",
  name: savedName = "",
  onConnecting,
}: {
  slug?: string;
  name?: string;
  /** the server took the connection and is restarting with it */
  onConnecting: () => void;
}) {
  const { t } = useI18n();
  const [code, setCode] = useState("");
  const [slug, setSlug] = useState(savedSlug);
  const [name, setName] = useState(savedName);
  const [bad, setBad] = useState<ReadonlySet<Field>>(new Set());
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  async function submit(e: FormEvent) {
    e.preventDefault();
    const body = {
      claim_code: code.replace(/[\s-]/g, "").toUpperCase(),
      slug: slug.trim(),
      name: name.trim(),
    };
    const wrong = new Set<Field>();
    if (!CODE_RE.test(body.claim_code)) wrong.add("claim_code");
    if (!SLUG_RE.test(body.slug)) wrong.add("slug");
    setBad(wrong);
    setError(null);
    if (wrong.size > 0) return;
    setBusy(true);
    try {
      await serverSettingsApi.connectCloud({
        claim_code: body.claim_code,
        slug: body.slug,
        ...(body.name ? { name: body.name } : {}),
      });
      onConnecting();
    } catch (err) {
      const refused = FIELDS.filter((f) => fieldErrors(err).some((fe) => fe.field === f));
      setBad(new Set(refused));
      if (refused.length === 0) {
        const why = err instanceof ApiError && (err.problem as { error?: unknown }).error;
        setError(
          why === "already_claimed"
            ? t("cloud.connect.error.already_claimed")
            : problemMessage(err, t("common.error"))
        );
      }
      setBusy(false);
    }
  }

  const errorOf = (f: Field) => (bad.has(f) ? t(`cloud.connect.error.${f}`) : undefined);

  return (
    <Card header={<strong>{t("cloud.status.setup.title")}</strong>}>
      <form
        className="mkt-form"
        aria-label={t("cloud.status.setup.title")}
        noValidate
        onSubmit={(e) => void submit(e)}
      >
        <p>
          {t("cloud.connect.intro")} <CloudHomesLink />
        </p>
        <Input
          label={t("cloud.connect.code")}
          description={t("cloud.connect.code.hint")}
          error={errorOf("claim_code")}
          value={code}
          onChange={(e) => setCode(e.target.value.toUpperCase())}
          className="mkt-mono"
          dir="ltr"
          // room for a code pasted with spaces or a dash
          maxLength={12}
          autoComplete="off"
          autoCapitalize="characters"
          spellCheck={false}
          required
        />
        <Input
          label={t("cloud.connect.slug")}
          description={
            <>
              {t("cloud.connect.slug.hint")}{" "}
              <bdi dir="ltr" data-testid="cloud-address">
                {`${slug.trim() || t("cloud.connect.slug.example")}.${RELAY_DOMAIN}`}
              </bdi>
            </>
          }
          error={errorOf("slug")}
          value={slug}
          onChange={(e) => setSlug(e.target.value.toLowerCase())}
          dir="ltr"
          maxLength={30}
          autoComplete="off"
          autoCapitalize="none"
          spellCheck={false}
          required
        />
        <Input
          label={t("cloud.connect.name")}
          description={t("cloud.connect.name.hint")}
          error={errorOf("name")}
          value={name}
          onChange={(e) => setName(e.target.value)}
          dir="auto"
          maxLength={NAME_MAX}
          autoComplete="off"
        />
        {error && (
          <p role="alert" className="mkt-alert">
            {error}
          </p>
        )}
        <div>
          <Button type="submit" loading={busy}>
            {t("cloud.connect.submit")}
          </Button>
        </div>
      </form>
    </Card>
  );
}

/** Where the form cannot work: another user's view, or a server its supervisor does not run. */
export function ConnectSteps({ admin }: { admin: boolean }) {
  const { t } = useI18n();
  return (
    <Card header={<strong>{t("cloud.status.setup.title")}</strong>}>
      {!admin && <p>{t("cloud.status.setup.admin")}</p>}
      <ol className="mkt-cloud-setup">
        <li>
          {t("cloud.status.setup.step1")} <CloudHomesLink />
        </li>
        <li>{t("cloud.status.setup.step2")}</li>
        <li>{t("cloud.status.setup.step3")}</li>
      </ol>
    </Card>
  );
}

/** A connected home's next step: each person links their own cloud account. */
export function LinkAccountCard() {
  const { t } = useI18n();
  return (
    <Card header={<strong>{t("cloud.account.title")}</strong>}>
      <p>{t("cloud.account.desc")}</p>
      <Link className="mkt-link-btn" to="/account">
        {t("cloud.account.open")}
      </Link>
    </Card>
  );
}
