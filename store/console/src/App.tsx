// The console's shell: language (English / Arabic, RTL), theme (light / dark), the signed-in
// account, the navigation and the page for the path.
import { createContext, useCallback, useContext, useEffect, useMemo, useState } from "react";
import { ApiError, api } from "./api";
import { type Key, type Lang, hasWord, translate } from "./i18n";
import { Portal } from "./portal/Portal";
import { SignIn, SignUp, Verify } from "./pages/Auth";
import { LangButton, SiteFooter, SiteHeader } from "./Shell";

export interface Me {
  id: string;
  email: string;
  email_verified: boolean;
  display_name: string;
  locale: Lang;
  roles: string[];
  factors: { id: string; kind: "totp" | "passkey"; name: string; added: string; last_used: string | null }[];
  sessions: { id: string; created: string; last_seen: string; device: string; current: boolean }[];
  /** until when the last confirmation of a factor counts (5 minutes) */
  reauth_until?: string;
}

interface Shell {
  lang: Lang;
  t: (k: Key | string, p?: Record<string, string | number>) => string;
  me: Me | null;
  reload: () => Promise<void>;
  /** to another page of the console; flash is a line the next page shows once (an action's outcome) */
  go: (path: string, flash?: string) => void;
  path: string;
  flash: string;
  setFlash: (s: string) => void;
  errorText: (e: unknown) => string;
}

const Ctx = createContext<Shell | null>(null);
export const useShell = () => useContext(Ctx)!;

function initialLang(): Lang {
  try {
    const s = localStorage.getItem("mks:lang");
    if (s === "ar" || s === "en") return s;
  } catch {
    /* no storage */
  }
  return navigator.language?.startsWith("ar") ? "ar" : "en";
}

export function App({ path: initialPath }: { path?: string }) {
  const [lang, setLang] = useState<Lang>(initialLang);
  const [theme, setTheme] = useState<"light" | "dark" | "">("");
  const [path, setPath] = useState(initialPath ?? location.pathname);
  const [me, setMe] = useState<Me | null>(null);
  const [loaded, setLoaded] = useState(false);
  const [flash, setFlash] = useState("");

  const reload = useCallback(async () => {
    try {
      setMe(await api<Me>("GET", "/v1/me"));
    } catch {
      setMe(null);
    }
    setLoaded(true);
  }, []);
  useEffect(() => {
    void reload();
  }, [reload]);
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

  const shell = useMemo<Shell>(
    () => ({
      lang,
      t: (k, p) => translate(lang, k, p),
      me,
      reload,
      go: (p, f) => {
        history.pushState(null, "", p);
        setPath(new URL(p, location.origin).pathname);
        setFlash(f ?? "");
        try {
          scrollTo({ top: 0 });
        } catch {
          /* no layout (tests) */
        }
        // the new page's title takes the focus, so a screen reader starts there
        setTimeout(() => document.getElementById("portal-h1")?.focus(), 0);
      },
      path,
      flash,
      setFlash,
      errorText: (e) => {
        if (e instanceof DOMException && (e.name === "NotAllowedError" || e.name === "AbortError")) return translate(lang, "error.passkey_cancelled");
        return translate(lang, e instanceof ApiError && hasWord(`error.${e.code}`) ? `error.${e.code}` : "error.generic");
      },
    }),
    [lang, me, reload, path, flash],
  );

  // signed out: sign in, sign up and the email's check, each a card in the middle; signed in:
  // the portal (the developer's sections and the account's), its own section nav
  const signedOutPage = path.startsWith("/verify") ? <Verify /> : path.startsWith("/signup") ? <SignUp /> : !me ? <SignIn /> : null;
  const narrow = !!signedOutPage;
  const page = signedOutPage ?? <Portal path={path} />;

  const nav = (p: string, k: Key) => (
    <li>
      <a
        href={p}
        aria-current={path.startsWith(p) ? "page" : undefined}
        onClick={(e) => {
          e.preventDefault();
          shell.go(p);
        }}
      >
        {shell.t(k)}
      </a>
    </li>
  );

  return (
    <Ctx.Provider value={shell}>
      <SiteHeader
        lang={lang}
        navLabel={shell.t("app.name")}
        nav={
          <ul>
            <li>
              <a href={lang === "ar" ? "/ar" : "/"}>{shell.t("nav.plugins")}</a>
            </li>
            {me ? (
              <>
                {nav("/developers", "nav.developers")}
                {nav("/account", "nav.account")}
                {/* staff: the review queue and store admin, a page of its own (/admin) */}
                {me.roles.includes("store_admin") || me.roles.includes("store_reviewer") ? (
                  <li>
                    <a href="/admin">{shell.t(me.roles.includes("store_admin") ? "nav.admin" : "nav.review")}</a>
                  </li>
                ) : null}
              </>
            ) : (
              <>
                {nav("/signin", "nav.signin")}
                {nav("/signup", "nav.signup")}
              </>
            )}
          </ul>
        }
      >
        <LangButton lang={lang} label={shell.t("lang.switch")} onClick={() => setLang(lang === "en" ? "ar" : "en")} />
        <button
          type="button"
          className="theme"
          aria-label={shell.t("theme.toggle")}
          onClick={() => setTheme(theme === "dark" ? "light" : "dark")}
        >
          ◐
        </button>
      </SiteHeader>
      <main id="main" className={narrow ? "frame console-page narrow" : "frame admin-page portal"}>
        {loaded ? page : null}
      </main>
      <SiteFooter lang={lang} />
    </Ctx.Provider>
  );
}
