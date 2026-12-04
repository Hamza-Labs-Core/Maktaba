// /review/rules — Learned correction rules manager (Epic 61, story 61.03).
import { useCallback, useEffect, useState } from "react";
import { Link } from "react-router-dom";
import { useIsAdmin } from "../../components/queue/useIsAdmin";
import { useI18n } from "../../lib/i18n";
import { reviewApi, type CorrectionRule } from "../../lib/reviewApi";
import "../../styles/review.css";

export function ReviewRules() {
  const { t } = useI18n();
  const isAdmin = useIsAdmin();
  const [rules, setRules] = useState<CorrectionRule[] | null>(null);
  const [wrong, setWrong] = useState("");
  const [rightText, setRightText] = useState("");
  const [matchMode, setMatchMode] = useState<CorrectionRule["match_mode"]>("folded");
  const [action, setAction] = useState<CorrectionRule["action"]>("suggest");
  const [error, setError] = useState<string | null>(null);

  const load = useCallback(async () => {
    try {
      const res = await reviewApi.rules();
      setRules(res.items);
      setError(null);
    } catch {
      setError(t("review.loadFailed"));
    }
  }, [t]);

  useEffect(() => {
    if (isAdmin) void load();
  }, [isAdmin, load]);

  if (!isAdmin)
    return (
      <main className="mkt-review" aria-labelledby="rules-title">
        <h1 id="rules-title">{t("review.rules.title")}</h1>
        <p role="alert">{t("review.adminsOnly")}</p>
      </main>
    );

  const add = async () => {
    if (!wrong.trim() || !rightText.trim()) return;
    try {
      await reviewApi.createRule({
        scope: "global",
        language: "ar",
        wrong: wrong.trim(),
        right_text: rightText.trim(),
        match_mode: matchMode,
        action,
      });
      setWrong("");
      setRightText("");
      await load();
    } catch {
      setError(t("review.actionFailed"));
    }
  };

  return (
    <main className="mkt-review" aria-labelledby="rules-title">
      <header className="mkt-review-head">
        <h1 id="rules-title">{t("review.rules.title")}</h1>
        <nav className="mkt-review-links">
          <Link to="/review">{t("review.title")}</Link>
          <Link to="/review/similar">{t("review.similar.title")}</Link>
        </nav>
      </header>
      <div className="mkt-review-filters">
        <label>
          {t("review.rules.wrong")}
          <input dir="auto" value={wrong} onChange={(e) => setWrong(e.target.value)} />
        </label>
        <label>
          {t("review.rules.right")}
          <input dir="auto" value={rightText} onChange={(e) => setRightText(e.target.value)} />
        </label>
        <select
          value={matchMode}
          onChange={(e) => setMatchMode(e.target.value as CorrectionRule["match_mode"])}
        >
          <option value="folded">{t("review.similar.mode.folded")}</option>
          <option value="exact">{t("review.similar.mode.exact")}</option>
        </select>
        <select
          value={action}
          onChange={(e) => setAction(e.target.value as CorrectionRule["action"])}
        >
          <option value="suggest">{t("review.rules.action.suggest")}</option>
          <option value="auto_apply">{t("review.rules.action.auto_apply")}</option>
        </select>
        <button
          type="button"
          disabled={!wrong.trim() || !rightText.trim()}
          onClick={() => void add()}
        >
          {t("review.rules.add")}
        </button>
      </div>
      {error && <p role="alert">{error}</p>}
      {rules && rules.length === 0 && <p>{t("review.rules.empty")}</p>}
      {rules && rules.length > 0 && (
        <table>
          <thead>
            <tr>
              <th>{t("review.rules.wrong")}</th>
              <th>{t("review.rules.right")}</th>
              <th>{t("review.rules.scope")}</th>
              <th>{t("review.rules.actionLabel")}</th>
              <th>{t("review.rules.hits")}</th>
              <th />
            </tr>
          </thead>
          <tbody>
            {rules.map((r) => (
              <tr key={r.id}>
                <td dir="auto">{r.wrong}</td>
                <td dir="auto">{r.right_text}</td>
                <td>{r.scope}</td>
                <td>{t(`review.rules.action.${r.action}`)}</td>
                <td>{r.hits}</td>
                <td>
                  <button
                    type="button"
                    onClick={() =>
                      void reviewApi.updateRule(r.id, { enabled: !r.enabled }).then(load)
                    }
                  >
                    {t(r.enabled ? "review.rules.disable" : "review.rules.enable")}
                  </button>
                  <button type="button" onClick={() => void reviewApi.deleteRule(r.id).then(load)}>
                    {t("review.rules.delete")}
                  </button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </main>
  );
}
