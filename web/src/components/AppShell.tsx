// The signed-in shell: skip-link, the header (shell/Header), the side menu (shell/Sidebar)
// or the phone's tab bar (shell/TabBar, up to 640 px), and the page with its breadcrumb.
// What the menus list is nav/entries.ts; what they show now is nav/ShellNav.tsx. Lives
// inside <RequireAuth> so it never renders without a user. Stories 11.7 (responsive), 11.10
// (update toast), 11.11 (skip-link + landmarks), 11.15 (Watch and Manage).
import { Suspense, useEffect } from "react";
import { Outlet, useLocation, useNavigationType } from "react-router-dom";
import { useToast } from "@ds/components/Toast/Toast";
import { useI18n } from "../lib/i18n";
import { applyServiceWorkerUpdate, type SwUpdateDetail } from "../lib/pwa";
import { ShellNavProvider } from "../nav/ShellNav";
import { CrashReportsQuestion } from "./CrashReportsSetting";
import { MacPermissionsReminder } from "./MacPermissions/MacPermissionsReminder";
import { OfflineBanner } from "./OfflineBanner";
import { RouteErrorBoundary } from "./RouteErrorBoundary";
import { TelemetryPrompt } from "./TelemetryPrompt";
import { UpdateBanner } from "./UpdateBanner";
import { Breadcrumb } from "./shell/Breadcrumb";
import { Header } from "./shell/Header";
import { DotNotes } from "./shell/NavBits";
import { Sidebar } from "./shell/Sidebar";
import { TabBar } from "./shell/TabBar";

// A new page opens at its top; Back / Forward (POP) leave the browser's own
// restoration alone, so returning to a long list keeps its place.
function useScrollTopOnNavigate(): void {
  const { pathname } = useLocation();
  const type = useNavigationType();
  useEffect(() => {
    if (type === "POP") return;
    window.scrollTo(0, 0);
    document.getElementById("mkt-main")?.scrollTo?.(0, 0);
  }, [pathname, type]);
}

// A new version of the app is ready: say so, with the button that loads it.
function useUpdateToast(): void {
  const toast = useToast();
  const { t } = useI18n();
  useEffect(() => {
    const onUpdate = (e: Event) => {
      const reg = (e as CustomEvent<SwUpdateDetail>).detail?.registration;
      toast.show({
        id: "sw-update",
        tone: "info",
        durationMs: 0,
        message: (
          <span className="mkt-sw-update">
            <span>{t("pwa.updateAvailable")}</span>
            <button
              type="button"
              className="mkt-btn mkt-btn--ghost"
              onClick={() => {
                if (reg) applyServiceWorkerUpdate(reg);
                else window.location.reload();
              }}
            >
              {t("pwa.reload")}
            </button>
          </span>
        ),
      });
    };
    window.addEventListener("mkt:sw-update", onUpdate);
    return () => window.removeEventListener("mkt:sw-update", onUpdate);
  }, [toast, t]);
}

export function AppShell() {
  useScrollTopOnNavigate();
  useUpdateToast();
  const { pathname } = useLocation();
  const { t } = useI18n();
  return (
    <ShellNavProvider>
      <div className="mkt-shell">
        <a href="#mkt-main" className="mkt-skip-link">
          {t("nav.skipToContent")}
        </a>
        <Header />
        <div className="mkt-shell__body">
          <Sidebar />
          <main className="mkt-shell__main" role="main" id="mkt-main" tabIndex={-1}>
            {/* the mobile app's own update (story 28.5): nothing outside the Capacitor app */}
            <UpdateBanner />
            {/* the Mac server app: what macOS still keeps from the server */}
            <MacPermissionsReminder />
            {/* story 16.5: the opt-in question, and the collection once opted in */}
            <TelemetryPrompt />
            {/* this device has no network: say so (pages that failed retry once it is back) */}
            <OfflineBanner />
            {/* story 53.14: crash reports to the home, asked once */}
            <CrashReportsQuestion />
            <Breadcrumb />
            <RouteErrorBoundary resetKey={pathname}>
              {/* the server pages load on first visit (serverRoutes.tsx) */}
              <Suspense fallback={null}>
                <Outlet />
              </Suspense>
            </RouteErrorBoundary>
          </main>
        </div>
        <DotNotes />
        <TabBar />
      </div>
    </ShellNavProvider>
  );
}
