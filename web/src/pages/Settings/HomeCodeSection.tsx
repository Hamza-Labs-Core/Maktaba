// Connect an app, and Settings → This home: this home's code (Epic 35 story 35.17). An app
// adding the home shows the code of the certificate it received and asks the person to
// compare it with this one before it trusts the home; a person installing the CA in a
// browser downloads it here.
//
//   GET /api/cluster/ca.json   { sha256, code, url }  (public; 404 on a home without a CA)
import { useEffect, useState } from "react";
import { api } from "../../lib/api";
import { useI18n } from "../../lib/i18n";

interface CAInfo {
  sha256: string;
  code: string;
  url: string;
}

export function HomeCodeSection() {
  const { t } = useI18n();
  const [info, setInfo] = useState<CAInfo | null>(null);

  useEffect(() => {
    let alive = true;
    api
      .get<CAInfo>("/api/cluster/ca.json")
      .then((i) => alive && i?.code && setInfo(i))
      .catch(() => undefined); // a home without a CA: nothing to compare
    return () => {
      alive = false;
    };
  }, []);

  if (!info) return null;
  return (
    <section className="mkt-settings__home-code" data-testid="home-code-section">
      <h2>{t("settings.homeCode.title")}</h2>
      <p>
        <strong
          dir="ltr"
          data-testid="home-code"
          style={{ fontFamily: "monospace", fontSize: "1.25em" }}
        >
          {info.code}
        </strong>
      </p>
      <p className="mkt-muted">{t("settings.homeCode.help")}</p>
      <p>
        <a href={info.url} download="maktaba-home-ca.crt">
          {t("settings.homeCode.download")}
        </a>
      </p>
    </section>
  );
}
