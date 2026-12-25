// / for a signed-out visitor: what Maktaba Cloud is, with Create an account and Sign in, and the
// way to get Maktaba itself on maktaba.tv. Text and the website's brand only: no images, so the
// route stays as light as the forms around it. A signed-in person goes to their homes (App.tsx).
import { useEffect } from "react";
import { Link } from "react-router-dom";
import { useI18n } from "../shared/i18n";
import { OnwardIcon, siteUrl } from "../brand/Brand";

const FEATURES = ["anywhere", "relay", "tv", "plans"] as const;
const STEPS = [1, 2, 3] as const;

/** The website's kicker star (scripts/home.mjs), same strokes. */
function Star() {
  return (
    <svg
      width="14"
      height="14"
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth={1.75}
      strokeLinecap="round"
      aria-hidden="true"
      focusable="false"
    >
      <path d="M12 3v18M3 12h18M5.6 5.6l12.8 12.8M18.4 5.6L5.6 18.4" />
    </svg>
  );
}

/** The website's arch as a single line (scripts/home.mjs ARCH_LINE): symmetric, so it never
 * mirrors. Drawn beside the hero's text from 1024 px, with the lamp's glow behind it. */
function ArchLine() {
  return (
    <svg
      className="mkc-arch"
      data-nomirror=""
      viewBox="0 0 360 400"
      fill="none"
      stroke="currentColor"
      strokeWidth={1.5}
      aria-hidden="true"
      focusable="false"
    >
      <path
        vectorEffect="non-scaling-stroke"
        d="M24 400V214C24 150 76 118 128 92C158 77 176 52 180 22C184 52 202 77 232 92C284 118 336 150 336 214V400"
      />
      <path
        vectorEffect="non-scaling-stroke"
        opacity="0.45"
        d="M42 400V220C42 164 90 136 138 112C164 99 177 80 180 60C183 80 196 99 222 112C270 136 318 164 318 220V400"
      />
    </svg>
  );
}

export function Landing() {
  const { t, locale } = useI18n();

  useEffect(() => {
    const before = document.title;
    document.title = t("landing.title");
    return () => {
      document.title = before;
    };
  }, [t]);

  return (
    <div className="mkc-landing">
      <section className="mkc-hero" aria-labelledby="mkc-hero-title">
        <div className="mkc-frame mkc-hero__grid">
          <div>
            <p className="mkc-kicker">
              <Star />
              {t("landing.kicker")}
            </p>
            <h1 id="mkc-hero-title" className="mkc-display">
              {t("landing.headline")}
            </h1>
            <p className="mkc-lead">{t("landing.lead")}</p>
            <div className="mkc-actions">
              <Link className="mkc-cta" to="/register">
                {t("landing.register")}
              </Link>
              <Link className="mkc-cta mkc-cta--quiet" to="/sign-in">
                {t("landing.signIn")}
              </Link>
            </div>
            <p className="mkc-fine">
              {t("landing.noHome")}{" "}
              <a href={siteUrl(locale, "/download/")}>
                {t("landing.download")} <OnwardIcon />
              </a>
            </p>
          </div>
          <ArchLine />
        </div>
      </section>

      <section className="mkc-band" aria-labelledby="mkc-features-title">
        <div className="mkc-frame">
          <h2 id="mkc-features-title" className="mkc-display-2">
            {t("landing.features")}
          </h2>
          <ul className="mkc-features-grid">
            {FEATURES.map((f) => (
              <li key={f} className="mkc-feature">
                <h3>{t(`landing.${f}.title`)}</h3>
                <p>{t(`landing.${f}.body`)}</p>
              </li>
            ))}
          </ul>
        </div>
      </section>

      <section className="mkc-band mkc-band--plain" aria-labelledby="mkc-steps-title">
        <div className="mkc-frame">
          <h2 id="mkc-steps-title" className="mkc-display-2">
            {t("landing.steps")}
          </h2>
          <ol className="mkc-steps">
            {STEPS.map((n) => (
              <li key={n}>
                <h3>{t(`landing.step${n}.title`)}</h3>
                <p>{t(`landing.step${n}.body`)}</p>
              </li>
            ))}
          </ol>
          <p className="mkc-stays">{t("landing.stays")}</p>
          <div className="mkc-actions mkc-actions--center">
            <Link className="mkc-cta" to="/register">
              {t("landing.register")}
            </Link>
          </div>
        </div>
      </section>
    </div>
  );
}
