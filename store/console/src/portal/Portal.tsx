// The developer portal and the account (plugins.maktaba.tv, signed in): a section nav like the
// admin console's (a sidebar on a wide screen, a menu on a phone) and the section for the path.
// The nav is not the guard: every /v1 route checks the account and the owner on the server.
import { type ReactNode, useEffect, useState } from "react";
import { api } from "../api";
import { useShell } from "../App";
import { Link } from "../pages/Link";
import { Agreement } from "./Agreement";
import { DevCtx, type DevData, LoadError, Loading, setupOf, useLoad } from "./kit";
import { Keys } from "./Keys";
import { Overview } from "./Overview";
import { Plugins } from "./Plugins";
import { Prefixes } from "./Prefixes";
import { Homes, Security } from "./Security";
import { Submission } from "./Submission";
import { Submissions } from "./Submissions";
import { Submit } from "./Submit";

interface Section {
  path: string;
  key: string;
  group: "dev" | "account";
  icon: ReactNode;
  /** needs the developer's data (a section of the account does not) */
  dev: boolean;
}

const icon = (d: string) => (
  <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.75" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" focusable="false">
    <path d={d} />
  </svg>
);

export const SECTIONS: Section[] = [
  { path: "/developers", key: "portal.nav.overview", group: "dev", dev: true, icon: icon("M4 13h6V4H4zM14 20h6v-9h-6zM14 4v4h6V4zM4 20h6v-3H4z") },
  { path: "/developers/plugins", key: "portal.nav.plugins", group: "dev", dev: true, icon: icon("M12 3l8 4.5v9L12 21l-8-4.5v-9L12 3zM4 7.5l8 4.5 8-4.5M12 12v9") },
  { path: "/developers/submissions", key: "portal.nav.submissions", group: "dev", dev: true, icon: icon("M4 6h16M4 12h16M4 18h10M18 16l2 2 3-4") },
  { path: "/developers/submit", key: "portal.nav.submit", group: "dev", dev: true, icon: icon("M12 16V4M7 9l5-5 5 5M5 20h14") },
  { path: "/developers/keys", key: "portal.nav.keys", group: "dev", dev: true, icon: icon("M14.5 9.5a4 4 0 1 0-1.2 2.9L20 19l-2 2-1.5-1.5L15 21l-2-2 1.5-1.5-1.2-1.2M7.5 9.5h.01") },
  { path: "/developers/prefixes", key: "portal.nav.prefixes", group: "dev", dev: true, icon: icon("M12 3a9 9 0 1 0 0 18 9 9 0 0 0 0-18zM3 12h18M12 3c2.5 2.6 3.6 5.7 3.6 9s-1.1 6.4-3.6 9c-2.5-2.6-3.6-5.7-3.6-9S9.5 5.6 12 3z") },
  { path: "/developers/agreement", key: "portal.nav.agreement", group: "dev", dev: true, icon: icon("M8 3h8l4 4v14H4V3h4zM8 12h8M8 16h5M9 8l1.5 1.5L13 7") },
  { path: "/account", key: "portal.nav.security", group: "account", dev: false, icon: icon("M12 3l8 4v5c0 4.5-3.4 8.3-8 9-4.6-.7-8-4.5-8-9V7l8-4zM9 12l2 2 4-4") },
  { path: "/account/homes", key: "portal.nav.homes", group: "account", dev: false, icon: icon("M4 11l8-7 8 7v9h-5v-6H9v6H4z") },
  { path: "/link", key: "portal.nav.link", group: "account", dev: false, icon: icon("M10 14a4 4 0 0 0 5.7 0l3-3a4 4 0 0 0-5.7-5.7l-1 1M14 10a4 4 0 0 0-5.7 0l-3 3a4 4 0 0 0 5.7 5.7l1-1") },
];

export function sectionFor(path: string): Section {
  const p = path.replace(/\/+$/, "") || "/";
  return (
    [...SECTIONS].sort((a, b) => b.path.length - a.path.length).find((s) => p === s.path || p.startsWith(`${s.path}/`)) ??
    (p.startsWith("/developers") ? SECTIONS[0]! : SECTIONS.find((s) => s.path === "/account")!)
  );
}

export function Portal({ path }: { path: string }) {
  const s = useShell();
  const me = s.me!;
  const dev = useLoad<DevData>("/v1/developers/me");
  const [menuOpen, setMenuOpen] = useState(false);
  const section = sectionFor(path);
  const sub = /^\/developers\/submissions\/([\w-]+)/.exec(path)?.[1];
  const staff = me.roles.includes("store_admin") || me.roles.includes("store_reviewer");
  const asked = dev.data?.submissions.filter((x) => x.status === "asked").length ?? 0;
  const setup = setupOf(dev.data, me.factors.length, me.roles);

  useEffect(() => setMenuOpen(false), [path]);
  useEffect(() => {
    document.title = `${s.t(section.key)} · ${s.t(section.group === "dev" ? "portal.title" : "portal.account_title")} · Maktaba Plugins`;
  });

  const page = (() => {
    if (section.path === "/account") return <Security />;
    if (section.path === "/account/homes") return <Homes />;
    if (section.path === "/link") return <Link />;
    // the developer's sections read /v1/developers/me first
    if (dev.loading && !dev.data) return <Loading />;
    if (dev.error && !dev.data) return <LoadError error={dev.error} retry={() => void dev.reload()} />;
    if (sub) return <Submission key={sub} id={sub} />;
    switch (section.path) {
      case "/developers/plugins":
        return <Plugins />;
      case "/developers/submissions":
        return <Submissions />;
      case "/developers/submit":
        return <Submit />;
      case "/developers/keys":
        return <Keys />;
      case "/developers/prefixes":
        return <Prefixes />;
      case "/developers/agreement":
        return <Agreement />;
      default:
        return <Overview />;
    }
  })();

  const group = (g: Section["group"], label: string) => (
    <>
      <p className="nav-group">{label}</p>
      <ul>
        {SECTIONS.filter((x) => x.group === g).map((x) => {
          const n = x.path === "/developers/submissions" ? asked : 0;
          const todo = x.path === "/developers" && dev.data && !setup.ready;
          return (
            <li key={x.path}>
              <a
                href={x.path}
                aria-current={x === section ? "page" : undefined}
                onClick={(e) => {
                  if (e.metaKey || e.ctrlKey || e.shiftKey) return;
                  e.preventDefault();
                  s.go(x.path);
                }}
              >
                {x.icon}
                <span className="label">{s.t(x.key)}</span>
                {n ? (
                  <span className="count" aria-label={s.t("portal.nav.asked", { n })}>
                    {n}
                  </span>
                ) : todo ? (
                  <span className="todo-dot" role="img" aria-label={s.t("portal.nav.setup_todo")} />
                ) : null}
              </a>
            </li>
          );
        })}
      </ul>
    </>
  );

  const signOut = async () => {
    try {
      await api("POST", "/v1/sessions/end", {});
    } finally {
      await s.reload();
      s.go("/signin");
    }
  };

  return (
    <DevCtx.Provider value={dev}>
      <div className="admin-layout">
        <div className="admin-side">
          <div className="admin-side-head">
            <p className="admin-kicker">{s.t(section.group === "dev" ? "portal.title" : "portal.account_title")}</p>
            <button type="button" className="menu-toggle" aria-expanded={menuOpen} aria-controls="portal-nav" onClick={() => setMenuOpen(!menuOpen)}>
              <span>{s.t(section.key)}</span>
              <span aria-hidden="true" className="caret">
                ▾
              </span>
              <span className="visually-hidden"> · {s.t("portal.menu")}</span>
            </button>
          </div>
          <nav id="portal-nav" className={menuOpen ? "admin-nav open" : "admin-nav"} aria-label={s.t("portal.sections")}>
            {group("dev", s.t("portal.title"))}
            {group("account", s.t("portal.account_title"))}
            <div className="portal-who small">
              <p className="strong">
                <bdi>{me.display_name || me.email}</bdi>
              </p>
              <p className="muted">
                <bdi dir="ltr">{me.email}</bdi>
              </p>
              {staff && (
                <p>
                  <a className="staff-link" href="/admin">
                    {s.t(me.roles.includes("store_admin") ? "account.open_admin" : "portal.open_review")}
                    <span aria-hidden="true"> {s.lang === "ar" ? "←" : "→"}</span>
                  </a>
                </p>
              )}
              <button type="button" className="quiet signout" onClick={() => void signOut()}>
                {s.t("nav.signout")}
              </button>
            </div>
          </nav>
        </div>
        <div className="admin-main">{page}</div>
      </div>
    </DevCtx.Provider>
  );
}
