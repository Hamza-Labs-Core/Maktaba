// Where plugin screens open (Epic 62 story 62.04, README §5.5). Two ways in, both under the
// SERVER_PAGES guard (lazily loaded, serverRoutes.tsx):
//
//   - ScreenOrCore wraps a core page whose path a plugin may replace (screen-routes.json's
//     replaces_core): the screen when the home has plugin screens on and lists one at that
//     path for this person, else the core page (the overlap release);
//   - PluginScreenOrNotFound is the catch-all: a plugin screen at a path no core route has,
//     else the app's 404. A path of a plugin that is off shows "{name} is off." to an admin
//     (who is shown such screens) and the 404 to anyone else (who is not).
import { useEffect, useState, type ReactNode } from "react";
import { useLocation, useParams } from "react-router-dom";
import { useAuth } from "../../lib/auth";
import { useI18n } from "../../lib/i18n";
import { NotFound } from "../../pages/NotFound";
import { PluginScreen } from "./PluginScreen";
import { ScreenOffPage } from "./ScreenOffPage";
import { screenAt, screenForPattern, usePluginScreens } from "./screens";

export function ScreenOrCore({ path, children }: { path: string; children: ReactNode }) {
  const entries = usePluginScreens();
  const params = useParams();
  const entry = screenForPattern(entries, path);
  if (!entry || entry.state !== "on") return <>{children}</>;
  return (
    <PluginScreen
      key={`${entry.plugin}/${entry.id}`}
      plugin={entry.plugin}
      screen={entry.id}
      params={params}
      name={entry.name}
    />
  );
}

/** How long an unknown path waits for the screens list before it is the 404. */
export const PATIENCE_MS = 500;

export function PluginScreenOrNotFound() {
  const entries = usePluginScreens();
  const { pathname } = useLocation();
  const { user } = useAuth();
  const { t } = useI18n();
  // a moment for the home to say which screens there are, then the 404 (a screen that
  // turns up later still opens: the list is a store this follows)
  const [patient, setPatient] = useState(true);
  useEffect(() => {
    const id = setTimeout(() => setPatient(false), PATIENCE_MS);
    return () => clearTimeout(id);
  }, []);
  if (entries === null && !patient) return <NotFound />;
  if (entries === null)
    return (
      <section className="mkt-page" aria-busy="true">
        <p role="status">{t("pluginScreen.loading")}</p>
      </section>
    );
  const found = screenAt(entries, pathname);
  if (!found) return <NotFound />;
  if (found.entry.state !== "on")
    return user?.is_admin ? (
      <ScreenOffPage
        name={found.entry.name || found.entry.plugin}
        admin
        plugin={found.entry.plugin}
      />
    ) : (
      <NotFound />
    );
  return (
    <PluginScreen
      key={`${found.entry.plugin}/${found.entry.id}`}
      plugin={found.entry.plugin}
      screen={found.entry.id}
      params={found.params}
      name={found.entry.name}
    />
  );
}
