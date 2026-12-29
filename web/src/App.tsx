// Root component for the Maktaba web app.
//
// Provider order (outer→inner): i18n → theme-sync → toasts → node guard → auth → flags →
// capabilities (story 51.11) → router → shortcuts → shell. ThemeProvider from the Epic-17 design
// system stamps <html data-theme>; ThemeSync keeps it tracking the
// "system" OS preference live (Story 11.8).
import { BrowserRouter, Outlet, Route, Routes, useLocation } from "react-router-dom";
import { lazy, Suspense, useEffect, useState, type ReactNode } from "react";
import { ToastProvider } from "@ds/components/Toast/Toast";
import { AppShell } from "./components/AppShell";
import { MoreMenu } from "./components/shell/MoreMenu";
import { DesktopBridge } from "./components/DesktopBridge";
import { DesktopFrame } from "./components/DesktopFrame";
import { DesktopGate } from "./components/DesktopGate";
import { NodeGuard } from "./components/NodeGuard";
import { RouteErrorBoundary } from "./components/RouteErrorBoundary";
import { I18nProvider } from "./lib/i18n";
import { AuthProvider, RequireAuth } from "./lib/auth";
import { FlagsProvider } from "./lib/flags";
import { CapabilitiesProvider } from "./lib/capabilities";
import { FeatureRoute } from "./components/FeatureRoute";
import { ShortcutProvider } from "./lib/keyboard/shortcuts";
import { applyResolvedTheme, readMode, watchSystemTheme } from "./lib/theme";
import { LibraryBrowser } from "./pages/LibraryBrowser";
import { Home } from "./pages/Home";
import { Libraries } from "./pages/Library/Libraries";
import { PinnedLibraries } from "./pages/Library/PinnedLibraries";
import { LibraryPage } from "./pages/Library/LibraryPage";
import { SeriesBrowser } from "./pages/Library/SeriesBrowser";
import { Playlists } from "./pages/Playlists/Playlists";
import { PlaylistPage } from "./pages/Playlists/PlaylistPage";
import { CollectionsRedirect } from "./pages/Collections/Collections";
import { AutoCollectionPage } from "./pages/Collections/AutoCollectionPage";
import { CollectionPage } from "./pages/Collections/CollectionPage";
import { SeriesDetail } from "./pages/Library/SeriesDetail";
import { VideoDetail } from "./pages/VideoDetail";
import { VideoPlayer } from "./pages/VideoPlayer";
import { Search } from "./pages/Search";
import { SearchVideo } from "./pages/SearchVideo";
import { ConnectedDevices } from "./pages/Profile/ConnectedDevices";
import { Sessions } from "./pages/Profile/Sessions";
import { APITokens } from "./pages/Profile/APITokens";
import { WatchHistory } from "./pages/Profile/WatchHistory";
import { ReportProblem } from "./pages/Profile/ReportProblem";
import { MyReports } from "./pages/Profile/MyReports";
import { Account } from "./pages/Profile/Account";
import { ConnectApp } from "./pages/Profile/ConnectApp";
import { Preferences } from "./pages/Profile/Preferences";
import { Guide } from "./pages/LiveTV/Guide";
import { Player } from "./pages/LiveTV/Player";
import { Login } from "./pages/Login";
import { Register } from "./pages/Auth/Register";
import { CloudSignIn } from "./pages/Auth/CloudSignIn";
import { ROUTER_BASENAME } from "./lib/basePath";
import { NotFound } from "./pages/NotFound";
import { Pair } from "./pages/Pair";
import { HelpIndex, HelpTopic } from "./help/Help";
import { IS_REMOTE, SERVER_PAGES } from "./lib/edition";
import { PluginScreenOrNotFound, serverRoutes } from "./serverRoutes";
import { RemoteHome } from "./pages/RemoteHome";
import { ParentalProvider } from "./lib/parental";
import { Family } from "./pages/Parental/Family";
import { ChildPage } from "./pages/Parental/Child";
import { ActivityPage } from "./pages/Parental/Activity";
import { RequestsPage } from "./pages/Parental/Requests";
import { ParentPinPage } from "./pages/Parental/ParentPin";
import { TimeRulesPage } from "./pages/Parental/TimeRules";
import { TierReview } from "./pages/Parental/TierReview";
import { logRouteChanged, routePattern } from "./lib/errorLog";

// Epic 46: big-screen mode, its own full-screen frame and chunk
const BigScreen = lazy(() => import("./bigscreen/BigScreen"));

// ThemeSync re-applies the resolved theme whenever the OS preference
// flips while the user is in "system" mode (Story 11.8 live-toggle AC).
function ThemeSync({ children }: { children: ReactNode }) {
  const [, force] = useState(0);
  useEffect(() => {
    applyResolvedTheme(readMode());
    return watchSystemTheme(() => force((n) => n + 1));
  }, []);
  return <>{children}</>;
}

// Each route change is a line in the log ring (Epic 53 story 53.01), by the
// route's pattern (/videos/:id), never the URL.
function RouteLog() {
  const { pathname } = useLocation();
  useEffect(() => {
    logRouteChanged(routePattern(pathname));
  }, [pathname]);
  return null;
}

// The sign-in pages sit outside AppShell, so they get their own error
// boundary: a crash there shows an error instead of blanking the app, and
// moving to another route clears it.
function PublicPages() {
  const { pathname } = useLocation();
  return (
    <RouteErrorBoundary resetKey={pathname}>
      <Outlet />
    </RouteErrorBoundary>
  );
}

export function App() {
  return (
    <I18nProvider>
      {/* Epic 13 story 13.10: the desktop app's own window frame (a title bar for the pages
          without the app's header; the header draws it otherwise). Outside the boundary: a
          crashed page keeps a window that can be moved and closed. */}
      <DesktopFrame />
      {/* the last net: a crash outside any page (the shell, a provider) shows
          an error with Try again instead of a blank window */}
      <RouteErrorBoundary resetKey="app">
        <ThemeSync>
          <ToastProvider>
            {/* Epic 36: Maktaba.app's first-run setup / server starting screens */}
            <DesktopGate>
              {/* Epic 35: a paused node shows the paused page instead of the app */}
              <NodeGuard>
                <AuthProvider>
                  <FlagsProvider>
                    <CapabilitiesProvider>
                      <ParentalProvider>
                        <BrowserRouter basename={ROUTER_BASENAME}>
                          <DesktopBridge />
                          <RouteLog />
                          <ShortcutProvider>
                            <Routes>
                              <Route element={<PublicPages />}>
                                <Route path="/login" element={<Login />} />
                                <Route path="/register" element={<Register />} />
                                {/* Maktaba Cloud opens a connected home here, signed in (42.9) */}
                                <Route path="/cloud-sign-in" element={<CloudSignIn />} />
                                <Route
                                  path="/big/*"
                                  element={
                                    <RequireAuth>
                                      <Suspense fallback={null}>
                                        <BigScreen />
                                      </Suspense>
                                    </RequireAuth>
                                  }
                                />
                              </Route>
                              <Route
                                element={
                                  <RequireAuth>
                                    <AppShell />
                                  </RequireAuth>
                                }
                              >
                                <Route path="/" element={IS_REMOTE ? <RemoteHome /> : <Home />} />
                                <Route path="/library" element={<Libraries />} />
                                <Route path="/library/pinned" element={<PinnedLibraries />} />
                                <Route path="/library/:libraryId" element={<LibraryPage />} />
                                <Route
                                  path="/library/:libraryId/collections"
                                  element={<CollectionsRedirect />}
                                />
                                <Route
                                  path="/library/:libraryId/collections/:kind/:groupId"
                                  element={<AutoCollectionPage />}
                                />
                                <Route
                                  path="/collections/:collectionId"
                                  element={<CollectionPage />}
                                />
                                <Route path="/videos" element={<LibraryBrowser />} />
                                <Route path="/series" element={<SeriesBrowser />} />
                                <Route path="/playlists" element={<Playlists />} />
                                <Route path="/playlists/:playlistId" element={<PlaylistPage />} />
                                <Route path="/series/:id" element={<SeriesDetail />} />
                                <Route path="/videos/:videoId" element={<VideoDetail />} />
                                <Route path="/videos/:videoId/watch" element={<VideoPlayer />} />
                                <Route path="/search" element={<Search />} />
                                <Route path="/search/video/:videoId" element={<SearchVideo />} />
                                <Route
                                  path="/guide"
                                  element={
                                    <FeatureRoute id="live_tv">
                                      <Guide />
                                    </FeatureRoute>
                                  }
                                />
                                <Route
                                  path="/live/:number"
                                  element={
                                    <FeatureRoute id="live_tv">
                                      <Player />
                                    </FeatureRoute>
                                  }
                                />
                                <Route path="/more" element={<MoreMenu />} />
                                <Route path="/help" element={<HelpIndex />} />
                                <Route path="/help/:topic" element={<HelpTopic />} />
                                <Route path="/account" element={<Account />} />
                                <Route path="/account/devices" element={<ConnectedDevices />} />
                                <Route path="/account/connect" element={<ConnectApp />} />
                                <Route path="/account/sessions" element={<Sessions />} />
                                <Route path="/account/tokens" element={<APITokens />} />
                                <Route path="/account/history" element={<WatchHistory />} />
                                <Route path="/account/report" element={<ReportProblem />} />
                                <Route path="/account/reports" element={<MyReports />} />
                                <Route path="/account/preferences/*" element={<Preferences />} />
                                <Route path="/pair" element={<Pair />} />
                                {/* Epic 57: family settings (admins, guardians) and the
                                  review of detected ratings; the home refuses anyone else */}
                                <Route path="/family" element={<Family />} />
                                <Route path="/family/requests" element={<RequestsPage />} />
                                <Route path="/family/pin" element={<ParentPinPage />} />
                                <Route path="/family/:userId" element={<ChildPage />} />
                                <Route path="/family/:userId/activity" element={<ActivityPage />} />
                                <Route path="/family/:userId/time" element={<TimeRulesPage />} />
                                <Route path="/parental/review" element={<TierReview />} />
                                {SERVER_PAGES && serverRoutes()}
                                {/* Epic 62 story 62.04: a plugin's screen, else the 404 */}
                                <Route
                                  path="*"
                                  element={SERVER_PAGES ? <PluginScreenOrNotFound /> : <NotFound />}
                                />
                              </Route>
                            </Routes>
                          </ShortcutProvider>
                        </BrowserRouter>
                      </ParentalProvider>
                    </CapabilitiesProvider>
                  </FlagsProvider>
                </AuthProvider>
              </NodeGuard>
            </DesktopGate>
          </ToastProvider>
        </ThemeSync>
      </RouteErrorBoundary>
    </I18nProvider>
  );
}
