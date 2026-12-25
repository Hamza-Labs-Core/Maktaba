// Maktaba Cloud web app: providers, the shell and the routes.
import type { ReactNode } from "react";
import { BrowserRouter, Link, Navigate, NavLink, Outlet, Route, Routes } from "react-router-dom";
import { useLocation } from "react-router-dom";
import { Button } from "@ds/components/Button/Button";
import { ToastProvider } from "@ds/components/Toast/Toast";
import { I18nProvider, useI18n } from "./shared/i18n";
import { SessionProvider, useSession } from "./shared/session";
import { Loading, Page } from "./shared/ui";
import { LanguageSwitch, SiteFooter, Wordmark } from "./brand/Brand";
import { Landing } from "./pages/Landing";
import { MESSAGES } from "./catalogs";
import { forgetSavedHomes } from "./savedHomes";
import { StatusStrip } from "./StatusStrip";
import { SignIn } from "./pages/SignIn";
import { ForgotPassword, Register, ResetPassword, SignedIn, VerifyEmail } from "./pages/AuthFlows";
import { Account } from "./pages/Account";
import { Billing } from "./pages/Billing";
import { LinkHome } from "./pages/LinkHome";
import { Homes } from "./pages/Homes";
import { Broadcast } from "./pages/Broadcast";
import { ApproveTv } from "./pages/ApproveTv";
import { BroadcastAnalytics } from "./pages/BroadcastAnalytics";
import { useBroadcastOn } from "./providers";

export function Providers({ children }: { children: ReactNode }) {
  return (
    <I18nProvider messages={MESSAGES}>
      <ToastProvider>
        {/* story 50.13: the saved home list goes with the session */}
        <SessionProvider onSignOut={forgetSavedHomes}>{children}</SessionProvider>
      </ToastProvider>
    </I18nProvider>
  );
}

/** Every page's shell (maktaba.tv's, web/packages/website/scripts/shell.mjs): the skip link, the
 * header with the wordmark, the nav and the language switch, the status strip, the page and the
 * footer. */
function Shell() {
  const { t } = useI18n();
  const { status, signOut } = useSession();
  const signedIn = status === "signed_in";
  const broadcastOn = useBroadcastOn();
  return (
    <div className="mkc-shell">
      <a className="mkc-skip" href="#main">
        {t("shell.skip")}
      </a>
      <header className="mkc-shell__header mkc-topbar">
        <div className="mkc-frame mkc-topbar__bar">
          <Wordmark />
          {signedIn && (
            <nav className="mkc-shell__nav" aria-label={t("shell.nav")}>
              <NavLink to="/homes" className="mkc-shell__link">
                {t("nav.homes")}
              </NavLink>
              <NavLink to="/account" className="mkc-shell__link">
                {t("nav.account")}
              </NavLink>
              <NavLink to="/billing" className="mkc-shell__link">
                {t("nav.billing")}
              </NavLink>
              {/* broadcasting is off by default (broadcast.enabled): no link to its pages */}
              {broadcastOn && (
                <NavLink to="/broadcast" className="mkc-shell__link">
                  {t("nav.broadcast")}
                </NavLink>
              )}
            </nav>
          )}
          <div className="mkc-topbar__end">
            <LanguageSwitch />
            {signedIn && (
              <Button variant="secondary" size="sm" onClick={() => void signOut()}>
                {t("shell.signOut")}
              </Button>
            )}
            {status === "signed_out" && <SignedOutActions />}
          </div>
        </div>
      </header>
      <StatusStrip />
      <main id="main" className="mkc-shell__main" tabIndex={-1}>
        <Outlet />
      </main>
      {/* not while the session is being asked for: the page that follows would push it down */}
      {status !== "loading" && <SiteFooter />}
    </div>
  );
}

/** Sign in and Create account in the header, except on the page that is already that form. */
function SignedOutActions() {
  const { t } = useI18n();
  const { pathname } = useLocation();
  return (
    <>
      {pathname !== "/sign-in" && (
        <Link to="/sign-in" className="mkc-topbar__link">
          {t("shell.signIn")}
        </Link>
      )}
      {pathname !== "/register" && (
        <Link to="/register" className="mkc-cta mkc-cta--small">
          {t("shell.register")}
        </Link>
      )}
    </>
  );
}

function RequireAuth() {
  const { status } = useSession();
  const location = useLocation();
  if (status === "loading") return <Loading />;
  if (status === "signed_out") {
    return <Navigate to="/sign-in" replace state={{ from: location.pathname + location.search }} />;
  }
  return <Outlet />;
}

/** Sign-in and register are for signed-out visitors. */
function SignedOutOnly() {
  const { status } = useSession();
  if (status === "loading") return <Loading />;
  if (status === "signed_in") return <Navigate to="/account" replace />;
  return <Outlet />;
}

/** The broadcasting pages exist only while the cloud has broadcasting on: otherwise a 404. */
function RequireBroadcast() {
  const on = useBroadcastOn();
  if (on === null) return <Loading />;
  if (!on) return <NotFound />;
  return <Outlet />;
}

/** /: the front page for a signed-out visitor, their homes for a signed-in one. */
function Home() {
  const { status } = useSession();
  if (status === "loading") return <Loading />;
  if (status === "signed_in") return <Navigate to="/homes" replace />;
  return <Landing />;
}

function NotFound() {
  const { t } = useI18n();
  return (
    <Page title={t("common.notFound")}>
      <p>
        <Link to="/">{t("shell.brand")}</Link>
      </p>
    </Page>
  );
}

export function AppRoutes() {
  return (
    <Routes>
      <Route element={<Shell />}>
        <Route index element={<Home />} />
        <Route element={<SignedOutOnly />}>
          <Route path="sign-in" element={<SignIn />} />
          <Route path="register" element={<Register />} />
        </Route>
        <Route path="verify-email" element={<VerifyEmail />} />
        <Route path="forgot-password" element={<ForgotPassword />} />
        <Route path="reset-password" element={<ResetPassword />} />
        <Route path="signed-in" element={<SignedIn />} />
        <Route element={<RequireAuth />}>
          <Route path="account" element={<Account />} />
          <Route path="billing" element={<Billing />} />
          {/* a linked home's player and remote, served by the cloud (42.9) */}
          <Route path="homes" element={<Homes />} />
          <Route element={<RequireBroadcast />}>
            {/* who may watch each home's channels: invites and access (50.26) */}
            <Route path="broadcast" element={<Broadcast />} />
            <Route path="homes/:id/viewers" element={<BroadcastAnalytics />} />
          </Route>
          {/* a home's Account page sends a person here to link their cloud account (42.7) */}
          <Route path="link-home" element={<LinkHome />} />
          {/* a TV's Maktaba Cloud code, from the QR's maktaba.tv/tv?c= (story 58.03) */}
          <Route path="tv" element={<ApproveTv />} />
        </Route>
        {/* story 50.32: the operator console is not in this app (admin.maktaba.tv), so a
            bookmarked /admin is this 404 like any unknown path */}
        <Route path="*" element={<NotFound />} />
      </Route>
    </Routes>
  );
}

export function App() {
  return (
    <Providers>
      <BrowserRouter>
        <AppRoutes />
      </BrowserRouter>
    </Providers>
  );
}
