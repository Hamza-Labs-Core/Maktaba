// Maktaba Cloud's brand pieces: maktaba.tv's wordmark lockup, the language switch, the footer and
// the icons, drawn from the website's own sources (web/packages/website: the app icon is
// static/icon.svg, the faces design/fonts.css, the colours design/site-tokens.css, all imported,
// not copied). The icon never mirrors; an icon that means a direction does (.mkc-dir-icon).
import type { ReactNode } from "react";
import { Link } from "react-router-dom";
import iconUrl from "../../../packages/website/static/icon.svg";
import { useI18n, type Locale } from "../shared/i18n";

/** maktaba.tv's address for a page in the visitor's language (`/ar/…` for Arabic). */
export function siteUrl(locale: Locale, path = "/"): string {
  return `https://maktaba.tv${locale === "ar" ? "/ar" : ""}${path}`;
}

const svgProps = {
  width: 20,
  height: 20,
  viewBox: "0 0 24 24",
  fill: "none",
  stroke: "currentColor",
  strokeWidth: 1.75,
  strokeLinecap: "round" as const,
  strokeLinejoin: "round" as const,
  "aria-hidden": true,
  focusable: false,
};

/** The website's icons (scripts/shell.mjs ICONS), same strokes. */
export function GlobeIcon() {
  return (
    <svg {...svgProps}>
      <circle cx="12" cy="12" r="8.5" />
      <path d="M3.5 12h17M12 3.5c2.6 2.6 3.6 5.6 3.6 8.5s-1 5.9-3.6 8.5c-2.6-2.6-3.6-5.6-3.6-8.5s1-5.9 3.6-8.5z" />
    </svg>
  );
}

/** "Onwards": points the way the line reads, so it mirrors in Arabic. */
export function OnwardIcon() {
  return (
    <svg {...svgProps} className="mkc-dir-icon" data-mirror="">
      <path d="M5 12h14M13 6l6 6-6 6" />
    </svg>
  );
}

/** Leaves for maktaba.tv: mirrors in Arabic like the website's. */
export function OutIcon() {
  return (
    <svg {...svgProps} width={16} height={16} className="mkc-dir-icon" data-mirror="">
      <path d="M14 5h5v5M19 5l-8 8M18 14v4a1 1 0 0 1-1 1H6a1 1 0 0 1-1-1V7a1 1 0 0 1 1-1h4" />
    </svg>
  );
}

/** The app icon, as the website and the native apps draw it. */
export function MarkIcon({ size }: { size: number }) {
  return (
    <img
      className="mkc-mark-icon"
      src={iconUrl}
      width={size}
      height={size}
      alt=""
      data-nomirror=""
    />
  );
}

/**
 * The header's lockup: the icon and Maktaba in the display face, linking to maktaba.tv, then a
 * brass rule and Cloud, linking to this app's own front page.
 */
export function Wordmark() {
  const { t, locale } = useI18n();
  return (
    <div className="mkc-wordmark">
      <a className="mkc-wordmark__site" href={siteUrl(locale)} aria-label={t("brand.siteLink")}>
        <MarkIcon size={32} />
        <span className="mkc-wordmark__name">{t("brand.name")}</span>
      </a>
      <span className="mkc-wordmark__rule" aria-hidden="true" />
      <Link className="mkc-wordmark__cloud" to="/" aria-label={t("brand.cloudHome")}>
        {t("brand.cloud")}
      </Link>
    </div>
  );
}

/** The language switch: the other language's name, in that language, with the globe. */
export function LanguageSwitch() {
  const { t, locale, setLocale } = useI18n();
  const next = locale === "ar" ? "en" : "ar";
  return (
    <button
      type="button"
      className="mkc-lang"
      lang={next}
      dir={next === "ar" ? "rtl" : "ltr"}
      onClick={() => setLocale(next)}
    >
      <GlobeIcon />
      <span>{t("shell.switchLanguage")}</span>
    </button>
  );
}

/** A footer link: to maktaba.tv (with the leaving icon) or the support address. */
function ExternalLink({ href, children }: { href: string; children: ReactNode }) {
  return (
    <a href={href}>
      {children}
      {href.startsWith("https:") && (
        <>
          {" "}
          <OutIcon />
        </>
      )}
    </a>
  );
}

/** The footer: what Maktaba Cloud is, maktaba.tv's help and legal pages, and the language. */
export function SiteFooter() {
  const { t, locale } = useI18n();
  const groups: [string, [string, string][]][] = [
    [
      t("footer.get"),
      [
        [t("footer.download"), siteUrl(locale, "/download/")],
        [t("footer.site"), siteUrl(locale)],
      ],
    ],
    [
      t("footer.helpGroup"),
      [
        [t("footer.help"), siteUrl(locale, "/help/")],
        [t("footer.messages"), siteUrl(locale, "/problems/")],
        [t("footer.support"), "mailto:support@maktaba.tv"],
      ],
    ],
    [
      t("footer.legal"),
      [
        [t("footer.privacy"), siteUrl(locale, "/legal/privacy/")],
        [t("footer.terms"), siteUrl(locale, "/legal/terms/")],
      ],
    ],
  ];
  return (
    <footer className="mkc-footer">
      <nav className="mkc-frame mkc-footer__cols" aria-label={t("footer.nav")}>
        <div className="mkc-footer__about">
          <span className="mkc-footer__mark">
            <MarkIcon size={24} />
            <span>{t("shell.brand")}</span>
          </span>
          <p>{t("footer.about")}</p>
        </div>
        {/* a group's title is not a heading: the page's own headings stay the only ones */}
        {groups.map(([title, links], i) => (
          <div key={title}>
            <p className="mkc-footer__title" id={`mkc-footer-${i}`}>
              {title}
            </p>
            <ul aria-labelledby={`mkc-footer-${i}`}>
              {links.map(([text, href]) => (
                <li key={href}>
                  <ExternalLink href={href}>{text}</ExternalLink>
                </li>
              ))}
            </ul>
          </div>
        ))}
      </nav>
      <div className="mkc-frame">
        <div className="mkc-footer__base">
          <p>
            <span dir="ltr">{t("footer.copyright")}</span>
          </p>
          <LanguageSwitch />
        </div>
      </div>
    </footer>
  );
}
