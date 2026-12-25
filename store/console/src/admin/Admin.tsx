// The store's admin pages (54.15 §7, 54.16 §3) at plugins.maktaba.tv/admin: the shell (the
// site's header and footer, a section nav: a sidebar on a wide screen, a menu on a phone) and the
// section for the path. A reviewer sees the queue and the reports; a store admin sees every
// section. The nav is not the guard: every /v1/admin route checks the role on the server.
import { type ReactNode, useCallback, useEffect, useMemo, useState } from "react";
import { LangButton, SiteFooter, SiteHeader } from "../Shell";
import { api } from "../api";
import type { Lang } from "../i18n";
import { AdminCtx, type AdminShell, type Staff, LoadError, errorTextFor } from "./kit";
import { GuidePage } from "./GuideUI";
import { PasskeyDialog, PasskeyStatus, usePasskey } from "./passkey";
import { Queue, SubmissionView } from "./Review";
import { Accounts, Audit, PublisherSection, Reports, Revocations } from "./Sections";
import { at } from "./words";

interface Section {
  path: string;
  key: string;
  adminOnly: boolean;
  icon: ReactNode;
}

const icon = (d: string) => (
  <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.75" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" focusable="false">
    <path d={d} />
  </svg>
);

export const SECTIONS: Section[] = [
  { path: "/admin", key: "nav.queue", adminOnly: false, icon: icon("M4 6h16M4 12h16M4 18h10M18 16l2 2 3-4") },
  { path: "/admin/reports", key: "nav.reports", adminOnly: false, icon: icon("M5 21V4h11l-1.5 4L16 12H5") },
  { path: "/admin/revocations", key: "nav.revocations", adminOnly: true, icon: icon("M12 3a9 9 0 1 0 0 18 9 9 0 0 0 0-18zM5.6 5.6l12.8 12.8") },
  { path: "/admin/accounts", key: "nav.accounts", adminOnly: true, icon: icon("M16 20v-1a4 4 0 0 0-4-4H7a4 4 0 0 0-4 4v1M9.5 11a3.5 3.5 0 1 0 0-7 3.5 3.5 0 0 0 0 7zM21 20v-1a4 4 0 0 0-3-3.9M16 4.1a3.5 3.5 0 0 1 0 6.8") },
  { path: "/admin/publisher", key: "nav.publisher", adminOnly: true, icon: icon("M12 3l8 4v5c0 4.5-3.4 8.3-8 9-4.6-.7-8-4.5-8-9V7l8-4zM9 12l2 2 4-4") },
  { path: "/admin/audit", key: "nav.audit", adminOnly: true, icon: icon("M8 3h8l4 4v14H4V3h4zM8 11h8M8 15h8M8 7h4") },
  { path: "/admin/guide", key: "nav.guide", adminOnly: false, icon: icon("M4 5a2 2 0 0 1 2-2h13v16H6a2 2 0 0 0-2 2V5zM4 19a2 2 0 0 1 2-2h13M9 7h6M9 11h4") },
];

export function sectionFor(path: string): Section {
  if (path.startsWith("/admin/submissions/")) return SECTIONS[0]!;
  return SECTIONS.find((s) => s.path !== "/admin" && path.startsWith(s.path)) ?? SECTIONS[0]!;
}

function initialLangFor(given?: Lang): Lang {
  if (given) return given;
  try {
    const s = localStorage.getItem("mks:lang");
    if (s === "ar" || s === "en") return s;
  } catch {
    /* no storage */
  }
  return navigator.language?.startsWith("ar") ? "ar" : "en";
}

export function Admin({ initialLang, path: initialPath }: { initialLang?: Lang; path?: string }) {
  const [lang, setLang] = useState<Lang>(() => initialLangFor(initialLang));
  const [theme, setTheme] = useState<"light" | "dark" | "">("");
  const [path, setPath] = useState(initialPath ?? location.pathname);
  const [me, setMe] = useState<Staff | null>(null);
  const [meError, setMeError] = useState<unknown>(null);
  const [flash, setFlash] = useState("");
  const [menuOpen, setMenuOpen] = useState(false);
  const [counts, setCounts] = useState<AdminShell["counts"]>({ queue: null, reports: null });
  const pk = usePasskey(me?.passkey_until);

  const loadMe = useCallback(() => {
    setMeError(null);
    api<Staff>("GET", "/v1/me").then(setMe, setMeError);
  }, []);
  useEffect(loadMe, [loadMe]);

  const refreshCounts = useCallback(() => {
    void api<{ items: unknown[] }>("GET", "/v1/admin/queue").then(
      (r) => setCounts((c) => ({ ...c, queue: r.items.length })),
      () => undefined,
    );
    void api<{ reports: unknown[] }>("GET", "/v1/admin/reports").then(
      (r) => setCounts((c) => ({ ...c, reports: r.reports.length })),
      () => undefined,
    );
  }, []);
  useEffect(() => {
    if (me) refreshCounts();
  }, [me, refreshCounts]);

  useEffect(() => {
    document.documentElement.lang = lang;
    document.documentElement.dir = lang === "ar" ? "rtl" : "ltr";
    try {
      localStorage.setItem("mks:lang", lang);
    } catch {
      /* no storage */
    }
  }, [lang]);
  useEffect(() => {
    if (theme) document.documentElement.dataset.theme = theme;
    else delete document.documentElement.dataset.theme;
  }, [theme]);
  useEffect(() => {
    const pop = () => setPath(location.pathname);
    addEventListener("popstate", pop);
    return () => removeEventListener("popstate", pop);
  }, []);

  const isAdmin = !!me?.roles.includes("store_admin");
  const section = sectionFor(path);
  const sub = /^\/admin\/submissions\/([\w-]+)/.exec(path)?.[1];

  const shell = useMemo<AdminShell | null>(
    () =>
      me && {
        lang,
        t: (k, p) => at(lang, k, p),
        me,
        isAdmin,
        go: (p, f) => {
          history.pushState(null, "", p);
          setPath(p);
          setFlash(f ?? "");
          setMenuOpen(false);
          scrollTo?.({ top: 0 });
          // the new section's title takes the focus, so a screen reader starts there
          setTimeout(() => document.getElementById("admin-h1")?.focus(), 0);
        },
        flash,
        setFlash,
        errorText: (e) => errorTextFor(lang, e),
        counts,
        refreshCounts,
      },
    [lang, me, isAdmin, flash, counts, refreshCounts],
  );

  const t = (k: string, p?: Record<string, string | number>) => at(lang, k, p);
  const visible = SECTIONS.filter((s) => isAdmin || !s.adminOnly);
  const title = t(isAdmin ? "admin.title" : "admin.review_title");

  useEffect(() => {
    document.title = `${t(section.key)} · ${title} · Maktaba Plugins`;
  });

  const page = !shell ? null : section.adminOnly && !isAdmin ? (
    <p className="admin-state" role="alert">
      {t("admin.not_allowed")}
    </p>
  ) : sub ? (
    <SubmissionView key={sub} id={sub} />
  ) : section.path === "/admin/reports" ? (
    <Reports />
  ) : section.path === "/admin/revocations" ? (
    <Revocations />
  ) : section.path === "/admin/accounts" ? (
    <Accounts />
  ) : section.path === "/admin/publisher" ? (
    <PublisherSection />
  ) : section.path === "/admin/audit" ? (
    <Audit />
  ) : section.path === "/admin/guide" ? (
    <GuidePage />
  ) : (
    <Queue />
  );

  const count = (s: Section) => (s.key === "nav.queue" ? counts.queue : s.key === "nav.reports" ? counts.reports : null);

  return (
    <>
      <SiteHeader
        lang={lang}
        navLabel={t("app.name")}
        nav={
          // the same links as the rest of the console: staff move between the store, their own
          // developer portal and this page without retyping an address
          <ul>
            <li>
              <a href={lang === "ar" ? "/ar" : "/"}>{t("nav.plugins")}</a>
            </li>
            {me ? (
              <>
                <li>
                  <a href="/developers">{t("nav.developers")}</a>
                </li>
                <li>
                  <a href="/account">{t("nav.account")}</a>
                </li>
                <li>
                  <a href="/admin" aria-current="page">
                    {t(me.roles.includes("store_admin") ? "nav.admin" : "nav.review")}
                  </a>
                </li>
              </>
            ) : null}
          </ul>
        }
      >
        <LangButton lang={lang} label={t("lang.switch")} onClick={() => setLang(lang === "en" ? "ar" : "en")} />
        <button type="button" className="theme" aria-label={t("theme.toggle")} onClick={() => setTheme(theme === "dark" ? "light" : "dark")}>
          ◐
        </button>
      </SiteHeader>
      <main id="main" className="frame admin-page">
        {meError ? (
          <LoadErrorBare lang={lang} error={meError} retry={loadMe} />
        ) : !shell ? (
          <p className="admin-state" role="status">
            {t("admin.loading")}
          </p>
        ) : (
          <AdminCtx.Provider value={shell}>
            <div className="admin-layout">
              <div className="admin-side">
                <div className="admin-side-head">
                  <p className="admin-kicker">{title}</p>
                  <button
                    type="button"
                    className="menu-toggle"
                    aria-expanded={menuOpen}
                    aria-controls="admin-nav"
                    onClick={() => setMenuOpen(!menuOpen)}
                  >
                    <span>{t(section.key)}</span>
                    <span aria-hidden="true" className="caret">
                      ▾
                    </span>
                    <span className="visually-hidden"> · {t("admin.menu")}</span>
                  </button>
                </div>
                <PasskeyStatus win={pk.win} justConfirmed={pk.justConfirmed} clearJust={pk.clearJust} />
                <nav id="admin-nav" className={menuOpen ? "admin-nav open" : "admin-nav"} aria-label={t("admin.sections")}>
                  <ul>
                    {visible.map((s) => {
                      const n = count(s);
                      return (
                        <li key={s.path}>
                          <a
                            href={s.path}
                            aria-current={s === section ? "page" : undefined}
                            onClick={(e) => {
                              e.preventDefault();
                              shell.go(s.path);
                            }}
                          >
                            {s.icon}
                            <span className="label">{t(s.key)}</span>
                            {n ? (
                              <span className="count" aria-label={t("nav.count", { n })}>
                                {n}
                              </span>
                            ) : null}
                          </a>
                        </li>
                      );
                    })}
                  </ul>
                  <p className="who small muted">
                    {t("admin.signed_in_as", { name: me!.display_name || me!.email })}
                    <br />
                    {me!.roles
                      .filter((r) => r.startsWith("store_"))
                      .map((r) => t(`role.${r}`))
                      .join(t("list.sep"))}
                  </p>
                  <p>
                    <a className="staff-link" href="/developers">
                      {t("admin.open_portal")}
                      <span aria-hidden="true"> {lang === "ar" ? "←" : "→"}</span>
                    </a>
                  </p>
                </nav>
              </div>
              <div className="admin-main">{page}</div>
            </div>
            {pk.ask && <PasskeyDialog ask={pk.ask} run={(o) => void pk.run(o)} cancel={pk.cancel} />}
          </AdminCtx.Provider>
        )}
      </main>
      <SiteFooter lang={lang} />
    </>
  );
}

function LoadErrorBare({ lang, error, retry }: { lang: Lang; error: unknown; retry: () => void }) {
  return (
    <AdminCtx.Provider
      value={{
        lang,
        t: (k, p) => at(lang, k, p),
        me: { id: "", display_name: "", email: "", roles: [] },
        isAdmin: false,
        go: () => undefined,
        flash: "",
        setFlash: () => undefined,
        errorText: (e) => errorTextFor(lang, e),
        counts: { queue: null, reports: null },
        refreshCounts: () => undefined,
      }}
    >
      <LoadError error={error} retry={retry} />
    </AdminCtx.Provider>
  );
}

