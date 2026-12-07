// Auth context wiring (Story 10.2 cookie flow).
//
// Login posts to /api/auth/login WITHOUT the `X-Maktaba-Client: native`
// header so the API sets cookies and returns `{user}`. Logout posts to
// /api/auth/logout (which clears the cookie and revokes the session
// row). The session-restore path on app load probes /api/auth/me; that
// endpoint is owned by Story 10.1 AC-3 — until it lands the SPA
// optimistically assumes "unknown" and lets handlers 401 redirect.
//
// Epic 37: on a node that cannot reach its home, /api/auth/me is answered by
// the node from its own copy of the home's database, so a reload keeps the
// user in, and a sign-in is checked there too: a session valid on that
// machine only (session "node"). Once the home is back, a change asks for a
// sign-in with the home (SIGNIN_REQUIRED_EVENT): the user is signed out here
// and the sign-in page says why. A sign-out with the home away is the node's
// own (it ends the session there and tells the home when it is back); one it
// cannot make (503 home_unreachable), or that the home did not answer in time
// (504 home_timeout), keeps the user signed in and throws, so the caller can
// say so (lib/api `isHomeUnreachable`, `isHomeTimeout`).
import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useState,
  type ReactNode,
} from "react";
import { Navigate, useLocation } from "react-router-dom";
import {
  api,
  ApiError,
  bearerAuth,
  isHomeTimeout,
  isHomeUnreachable,
  SIGNIN_REQUIRED_EVENT,
} from "./api";
import { useI18n } from "./i18n";
import { purgeApiCacheOnLogout } from "./sw";
import { subscribe as subscribeServer } from "./ws";
import { forgetAnswers } from "./pageCache";
import { ChangePasswordRequired } from "../pages/Auth/ChangePasswordRequired";

export interface User {
  id: string;
  username: string;
  is_admin: boolean;
  /** An admin reset the password to a temporary one: it must be changed first. */
  must_change_password?: boolean;
  /** "node": signed in on this machine only, while its home was away. */
  session?: "home" | "node";
  /**
   * Signed in through Maktaba Cloud (Epic 42.7), with the link's scope: "play" watches
   * only. Absent for a sign-in on the home. The home enforces it on every route.
   */
  cloud_scope?: "play" | "manage";
  /**
   * What this session may use beside is_admin (Epic 62 story 62.03): "review" corrects
   * transcripts in the libraries the user may change. Every right for an admin; none through
   * Maktaba Cloud. Read from /api/auth/me, again on `user.rights` from /ws/home.
   */
  rights?: string[];
}

/** Whether the signed-in user holds a right (an admin holds every right). */
export function hasRight(user: User | null | undefined, right: string): boolean {
  return !!user && (user.is_admin || (user.rights ?? []).includes(right));
}

export interface AuthState {
  user: User | null;
  loading: boolean;
  login: (username: string, password: string) => Promise<void>;
  register: (username: string, email: string, password: string) => Promise<void>;
  /** Throws (and keeps the user) when this machine cannot reach its home. */
  logout: () => Promise<void>;
  /**
   * Throws (and keeps the user) when this machine cannot reach its home. "here": this
   * machine ended only its own sessions of the user (they signed in on it only while its
   * home was away, so the home would not take it from it); the others stay. "unchecked":
   * this machine's ended, and the home was told, but whether it takes it (whether the
   * user signed in through this machine) could not be checked.
   */
  logoutAll: () => Promise<"everywhere" | "here" | "unchecked">;
  /** Probe the session again (the home is back: a session may hold). */
  refresh: () => Promise<void>;
  /** The required password change is done: lift the gate. */
  passwordChanged: () => void;
  /** A sign-in made while the home was away ended at a change: sign in with the home. */
  signInAgain?: boolean;
}

// Exported so page tests can sign a user in without the /api/auth/me probe
// (see src/test/pageHarness.tsx).
export const AuthContext = createContext<AuthState | undefined>(undefined);

/** The user from a login / register answer; an answer without one is an error. */
function signedIn(
  res:
    | { user?: User; session?: User["session"]; cloud_scope?: User["cloud_scope"] }
    | null
    | undefined
): User {
  if (!res?.user) throw new Error("the server's answer has no user");
  const u = res.session ? { ...res.user, session: res.session } : res.user;
  return res.cloud_scope ? { ...u, cloud_scope: res.cloud_scope } : u;
}

/** How often a signed-in admin's recovery pass is renewed (it lasts 7 days). */
export const RECOVERY_PASS_EVERY_MS = 12 * 60 * 60 * 1000;

export function AuthProvider({ children }: { children: ReactNode }) {
  const [user, setUser] = useState<User | null>(null);
  const [loading, setLoading] = useState(true);
  const [signInAgain, setSignInAgain] = useState(false);

  const probe = useCallback(async (live: () => boolean) => {
    // Probe the server for an existing session. Endpoint is best-effort:
    // a 401 means "no session", not an error.
    try {
      const me = await api.get<{
        user?: User;
        session?: User["session"];
        cloud_scope?: User["cloud_scope"];
      }>("/api/auth/me");
      if (live()) setUser(me?.user ? signedIn(me) : null);
    } catch (e) {
      if (!(e instanceof ApiError) || e.status !== 401) {
        // log; we still treat as logged-out so the SPA can boot.
        console.warn("auth: /me probe failed", e);
      }
      if (live()) setUser(null);
    } finally {
      if (live()) setLoading(false);
    }
  }, []);

  useEffect(() => {
    let cancelled = false;
    void probe(() => !cancelled);
    return () => {
      cancelled = true;
    };
  }, [probe]);

  // the pages' kept answers are this user's alone: drop them on a sign-out
  // or another user
  const userId = user?.id ?? null;
  useEffect(() => forgetAnswers(), [userId]);

  // Epic 53 story 53.04: an admin keeps a recovery pass (a cookie scoped to /recovery)
  // so the recovery console opens while the API or the database is down. Asked for at
  // sign-in and every 12 hours; a viewer never asks.
  const isAdmin = !!user?.is_admin;
  useEffect(() => {
    if (!isAdmin) return;
    // best effort: a failure (an older home, the API restarting) changes nothing
    const ask = () =>
      void Promise.resolve()
        .then(() => api.post("/api/auth/recovery-pass", {}))
        .catch(() => {});
    ask();
    const t = window.setInterval(ask, RECOVERY_PASS_EVERY_MS);
    return () => window.clearInterval(t);
  }, [isAdmin, userId]);

  // Epic 62 story 62.03: an admin granted or took a right (`user.rights` on /ws/home, which
  // carries nothing): read the session again, so what the right opens shows or goes. An
  // admin holds every right, so their session never changes by it.
  useEffect(() => {
    if (!userId || isAdmin) return;
    return subscribeServer("home", (ev) => {
      if (ev.type === "user.rights") void probe(() => true);
    });
  }, [userId, isAdmin, probe]);

  useEffect(() => {
    const ended = () => {
      setSignInAgain(true);
      setUser(null);
    };
    window.addEventListener(SIGNIN_REQUIRED_EVENT, ended);
    return () => window.removeEventListener(SIGNIN_REQUIRED_EVENT, ended);
  }, []);

  const value = useMemo<AuthState>(
    () => ({
      user,
      loading,
      async login(username, password) {
        const res = await api.post<{ user?: User; session?: User["session"] }>("/api/auth/login", {
          username,
          password,
        });
        setUser(signedIn(res));
        setSignInAgain(false);
      },
      async register(username, email, password) {
        // The server signs the new user in (web cookie flow) and returns
        // {user}, mirroring login — so the SPA is authenticated on return.
        const res = await api.post<{ user?: User }>("/api/auth/register", {
          username,
          email,
          password,
        });
        setUser(signedIn(res));
      },
      async logout() {
        // a TV in its launcher signs out its bearer sign-in (Epic 58 story 58.09)
        const bearer = bearerAuth();
        try {
          const body = bearer?.logoutBody();
          await (body ? api.post("/api/auth/logout", body) : api.post("/api/auth/logout"));
        } catch (e) {
          // refused, or not answered in time: the session (and its HttpOnly
          // cookie) may hold, so the user stays signed in and is told
          if (isHomeUnreachable(e) || isHomeTimeout(e)) throw e;
          // Even if the server call fails, drop our local state — the
          // cookie is HttpOnly and will get cleared by the next 401.
          console.warn("auth: logout call failed", e);
        }
        bearer?.clear();
        // Scrub any cached authenticated API responses so the next
        // user on a shared browser cannot be served this user's data.
        await purgeApiCacheOnLogout();
        setUser(null);
      },
      async logoutAll() {
        let scope: "everywhere" | "here" | "unchecked" = "everywhere";
        try {
          const ans = await api.post<{ signed_out?: string; code?: string } | undefined>(
            "/api/auth/logout-all"
          );
          if (ans?.signed_out === "here")
            scope = ans.code === "signed_out_home_unchecked" ? "unchecked" : "here";
        } catch (e) {
          if (isHomeUnreachable(e) || isHomeTimeout(e)) throw e;
          console.warn("auth: logout-all call failed", e);
        }
        bearerAuth()?.clear();
        await purgeApiCacheOnLogout();
        setUser(null);
        return scope;
      },
      async refresh() {
        await probe(() => true);
      },
      passwordChanged() {
        setUser((u) => (u ? { ...u, must_change_password: false } : u));
      },
      signInAgain,
    }),
    [user, loading, probe, signInAgain]
  );

  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>;
}

export function useAuth(): AuthState {
  const ctx = useContext(AuthContext);
  if (!ctx) {
    throw new Error("useAuth must be used inside <AuthProvider>");
  }
  return ctx;
}

/** useAuth for components that may render outside an AuthProvider (null there). */
export function useOptionalAuth(): AuthState | null {
  return useContext(AuthContext) ?? null;
}

export function RequireAuth({ children }: { children: ReactNode }) {
  const { user, loading } = useAuth();
  const { t } = useI18n();
  const location = useLocation();
  if (loading)
    return (
      <div className="mkt-loading" role="status">
        {t("common.loading")}
      </div>
    );
  // Keep the query too, so /search?q=x comes back to the same search.
  if (!user)
    return <Navigate to="/login" replace state={{ from: location.pathname + location.search }} />;
  // After an admin reset the server refuses everything but the password
  // change, so the app shows only that form until it is done.
  if (user.must_change_password) return <ChangePasswordRequired />;
  return <>{children}</>;
}
