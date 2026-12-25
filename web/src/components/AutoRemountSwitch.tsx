// The automatic reconnect's switch (PUT /api/cluster/storage/auto-remount, admin only on
// the server), on System health and in the folder picker.
import { useState } from "react";
import { clusterApi } from "../lib/clusterApi";
import { useI18n } from "../lib/i18n";
import { problemMessage } from "../lib/libraryAdminApi";

export function AutoRemountSwitch({ on: initial }: { on: boolean }) {
  const { t } = useI18n();
  const [on, setOn] = useState(initial);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  return (
    <div>
      <label>
        <input
          type="checkbox"
          checked={on}
          disabled={busy}
          onChange={(e) => {
            setBusy(true);
            setError("");
            clusterApi
              .setAutoRemount(e.target.checked)
              .then((r) => setOn(r.on))
              .catch((err: unknown) => setError(problemMessage(err, t("common.error"))))
              .finally(() => setBusy(false));
          }}
        />{" "}
        {t("health.storage.auto")}
      </label>
      {error && (
        <p role="alert" className="mkt-error">
          {error}
        </p>
      )}
    </div>
  );
}
