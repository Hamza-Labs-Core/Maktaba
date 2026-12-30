// Story 11.6 — Settings, as story 11.15 left it: what is the server's own and has no Manage
// entry of its own.
//
//   This home   — the home's name (admins) and its code, which the apps ask people to compare
//   Usage data  — what this server shares with Maktaba (admins; stories 16.5, 53.16)
//   Advanced    — Experiments: beta cohorts the user may join (16.6); the mobile app's own updates
//   About       — what the app is: version and build, the home, the plan, links, credits;
//                 updates in one line (the Updates page has the rest)
//
// Every other /settings/* address still opens:
//   - Models, Rules, Components, Plugins, Storage, This machine and Subscription are entries
//     of the Manage menu, so for an admin each is a page of its own, without the tabs. Anyone
//     else has no Manage menu: they keep Models, Rules and Subscription (to read) as tabs here;
//   - Sessions, Appearance and a person's own Privacy are account pages (Profile/Sessions,
//     Profile/Preferences): their old addresses go there.
import type { ReactNode } from "react";
import { Link, Navigate, NavLink, Outlet, Route, Routes } from "react-router-dom";
import { useAuth } from "../lib/auth";
import { useI18n } from "../lib/i18n";
import { ModelsSection } from "./Settings/ModelsSection";
import { RulesSection } from "./Settings/RulesSection";
import { ComponentsSection } from "./Settings/ComponentsSection";
import { LanguagePacks } from "./Settings/LanguagePacks";
import { PluginsSection } from "./Settings/PluginsSection";
import { AppUpdateSettings } from "./Settings/AppUpdateSettings";
import { AboutPanel } from "./Settings/AboutPanel";
import { HomeNameSettings } from "./Settings/HomeNameSettings";
import { HomeCodeSection } from "../components/HomeCodeSection";
import { ExperimentsSection } from "./Settings/ExperimentsSection";
import { ServerUsageData } from "./Settings/ServerUsageData";
import { ReportsToMaktaba } from "./Settings/ReportsToMaktaba";
import { SubscriptionSettings } from "./Settings/SubscriptionSettings";
import { StorageSettings } from "./Settings/StorageSettings";
import { ThisMachineSection } from "./Settings/ThisMachineSection";
import { OwnPage } from "./Settings/PanelTitle";
import { PREFERENCES_PATH } from "./Profile/Preferences";
import { updateAvailable, useUpdateStatus } from "../lib/updates";
import { TitleRow } from "../help/HelpLink";

export function Settings() {
  const { user } = useAuth();
  const admin = !!user?.is_admin;
  // an admin's Manage entries: a page each. Anyone else reads them as tabs.
  const own = (
    <>
      <Route path="models" element={<ModelsSection />} />
      <Route path="rules" element={<RulesSection />} />
      <Route path="subscription" element={<Subscription own={admin} />} />
    </>
  );
  return (
    <Routes>
      <Route element={<OwnPageFrame />}>
        {admin && own}
        <Route path="components" element={<ComponentsSection />} />
        <Route path="components/languages" element={<LanguagePacks />} />
        <Route path="plugins/*" element={<PluginsSection />} />
        <Route path="storage" element={<StorageSettings />} />
        <Route path="machine" element={<ThisMachineSection />} />
      </Route>
      <Route element={<Tabs admin={admin} />}>
        <Route index element={<HomeTab admin={admin} />} />
        {admin && <Route path="privacy" element={<UsageTab />} />}
        {!admin && own}
        <Route path="advanced" element={<AdvancedTab />} />
        <Route path="about" element={<AboutPanel />} />
      </Route>
      <Route path="sessions" element={<Navigate to="/account/sessions" replace />} />
      <Route path="appearance" element={<Navigate to={PREFERENCES_PATH} replace />} />
      <Route path="privacy" element={<Navigate to={`${PREFERENCES_PATH}/privacy`} replace />} />
      {/* an unknown tab (/settings/nope) opens the first one instead of an empty panel */}
      <Route path="*" element={<Navigate to="/settings" replace />} />
    </Routes>
  );
}

/** A panel with its own Manage entry: its title is the page's (Settings/PanelTitle). */
function OwnPageFrame() {
  return (
    <section className="mkt-page mkt-settings">
      <OwnPage.Provider value={true}>
        <Outlet />
      </OwnPage.Provider>
    </section>
  );
}

function Tabs({ admin }: { admin: boolean }) {
  const { t } = useI18n();
  const hasUpdate = updateAvailable(useUpdateStatus());
  // NavLink marks the open tab with aria-current="page". The links are absolute: this page
  // renders under the /settings/* splat route, where React Router 7 resolves a relative
  // link against the whole URL.
  const tab = (to: string, key: string) => (
    <NavLink to={to}>{t(`settings.section.${key}`)}</NavLink>
  );
  return (
    <section className="mkt-page mkt-settings">
      <TitleRow>
        <h1>{t("nav.settings")}</h1>
      </TitleRow>
      <nav className="mkt-settings__nav" aria-label={t("nav.settings")}>
        <NavLink to="/settings" end>
          {t("settings.section.home")}
        </NavLink>
        {admin && tab("/settings/privacy", "usage")}
        {!admin && tab("/settings/models", "models")}
        {!admin && tab("/settings/rules", "rules")}
        {tab("/settings/advanced", "advanced")}
        {!admin && tab("/settings/subscription", "subscription")}
        <NavLink
          to="/settings/about"
          className="mkt-settings__navlink"
          aria-describedby={hasUpdate ? "mkt-settings-update-badge" : undefined}
        >
          {t("settings.section.about")}
          {hasUpdate && (
            <span className="mkt-update-dot" aria-hidden="true" data-testid="update-badge" />
          )}
        </NavLink>
        {hasUpdate && (
          <span id="mkt-settings-update-badge" hidden>
            {t("update.badge")}
          </span>
        )}
      </nav>
      <Outlet />
    </section>
  );
}

// The home's name is the admins'; everyone sees the home's code (story 35.17), which the
// apps ask them to compare. The API refuses anyone else on the name whatever the page shows.
function HomeTab({ admin }: { admin: boolean }) {
  const { t } = useI18n();
  return (
    <div className="mkt-settings__panel">
      {admin && <HomeNameSettings />}
      <HomeCodeSection />
      <p className="mkt-muted">
        {t("settings.home.own")}{" "}
        <Link to={PREFERENCES_PATH} className="mkt-link-btn">
          {t("nav.preferences")}
        </Link>
      </p>
    </div>
  );
}

function UsageTab() {
  return (
    <div className="mkt-settings__panel">
      <ServerUsageData />
      <ReportsToMaktaba />
    </div>
  );
}

// its own headings start at the plan, so the page's title is added here
function Subscription({ own }: { own: boolean }): ReactNode {
  const { t } = useI18n();
  return (
    <>
      {own && (
        <TitleRow>
          <h1>{t("nav.billing")}</h1>
        </TitleRow>
      )}
      <SubscriptionSettings />
    </>
  );
}

// Advanced: the beta cohorts, and how often this app looks for a new version of itself
// (the sideloaded mobile app only).
function AdvancedTab() {
  return (
    <div className="mkt-settings__panel">
      <ExperimentsSection />
      <AppUpdateSettings />
    </div>
  );
}
