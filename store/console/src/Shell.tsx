// maktaba.tv's shell around the console and the review pages (as web/shell.ts draws it around
// the listing pages): the skip link, the header with the wordmark (to maktaba.tv), the page's
// own nav and buttons, and the footer. The look is /brand/brand.css (brand/build.ts).
import type { ReactNode } from "react";
import { type Lang, translate } from "./i18n";

const TV = "https://maktaba.tv";
const tv = (lang: Lang, p: string) => `${TV}${lang === "ar" ? "/ar" : ""}${p}`;

export function Wordmark({ lang, size = 32 }: { lang: Lang; size?: 28 | 32 }) {
  return (
    <span className={size === 28 ? "wordmark wm-28" : "wordmark"}>
      <img src="/brand/icon.svg" width={size} height={size} alt="" />
      <span className="wm-name">{translate(lang, "shell.name")}</span>
      <span className="wm-rule" />
      <span className="wm-store">{translate(lang, "shell.store")}</span>
    </span>
  );
}

export function SiteHeader({ lang, nav, navLabel, children }: { lang: Lang; nav?: ReactNode; navLabel: string; children?: ReactNode }) {
  return (
    <>
      <a className="skip" href="#main">
        {translate(lang, "shell.skip")}
      </a>
      <header className="site-header">
        <div className="frame bar">
          <a className="mark" href={tv(lang, "/")} aria-label={translate(lang, "shell.home")}>
            <Wordmark lang={lang} />
          </a>
          {nav && (
            <nav className="nav" aria-label={navLabel}>
              {nav}
            </nav>
          )}
          {children}
        </div>
      </header>
    </>
  );
}

const GLOBE = (
  <svg
    width="20"
    height="20"
    viewBox="0 0 24 24"
    fill="none"
    stroke="currentColor"
    strokeWidth="1.75"
    strokeLinecap="round"
    strokeLinejoin="round"
    aria-hidden="true"
    focusable="false"
  >
    <circle cx="12" cy="12" r="8.5" />
    <path d="M3.5 12h17M12 3.5c2.6 2.6 3.6 5.6 3.6 8.5s-1 5.9-3.6 8.5c-2.6-2.6-3.6-5.6-3.6-8.5s1-5.9 3.6-8.5z" />
  </svg>
);

/** The language switch as the site draws it, a button here: the console changes language in place. */
export function LangButton({ lang, label, onClick }: { lang: Lang; label: string; onClick: () => void }) {
  const other = lang === "en" ? "ar" : "en";
  return (
    <button type="button" className="lang-switch" onClick={onClick} lang={other} dir={other === "ar" ? "rtl" : "ltr"}>
      {GLOBE}
      <span>{label}</span>
    </button>
  );
}

export function SiteFooter({ lang }: { lang: Lang }) {
  const t = (k: string) => translate(lang, k);
  const links: [string, string][] = [
    [t("footer.plugins"), lang === "ar" ? "/ar" : "/"],
    [t("footer.help"), tv(lang, "/help/")],
    [t("footer.download"), tv(lang, "/download/")],
    [t("footer.developers"), `https://maktaba.dev${lang === "ar" ? "/ar" : ""}/plugins/`],
    [t("footer.privacy"), tv(lang, "/legal/privacy/")],
    [t("footer.terms"), tv(lang, "/legal/terms/")],
  ];
  return (
    <footer className="site-footer">
      <nav className="frame cols" aria-label={t("shell.footer")}>
        <div className="about">
          <a className="mark" href={tv(lang, "/")} aria-label={t("shell.home")}>
            <Wordmark lang={lang} size={28} />
          </a>
          <p>{t("shell.about")}</p>
        </div>
        <div>
          <ul>
            {links.slice(0, 3).map(([text, href]) => (
              <li key={href}>
                <a href={href}>{text}</a>
              </li>
            ))}
          </ul>
        </div>
        <div>
          <ul>
            {links.slice(3).map(([text, href]) => (
              <li key={href}>
                <a href={href}>{text}</a>
              </li>
            ))}
          </ul>
        </div>
      </nav>
      <div className="frame">
        <div className="base">
          <p>
            <span dir="ltr">© 2026 Hamza Labs</span>
          </p>
        </div>
      </div>
    </footer>
  );
}
