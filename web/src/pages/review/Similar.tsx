// /review/similar — Find Similar Everywhere & Bulk Apply (Epic 61, story 61.03).
import { useState } from "react";
import { Link, useSearchParams } from "react-router-dom";
import { useToast } from "@ds/components/Toast/Toast";
import { useIsAdmin } from "../../components/queue/useIsAdmin";
import { useI18n } from "../../lib/i18n";
import { reviewApi, type CorrectionRule, type SimilarMatch } from "../../lib/reviewApi";
import "../../styles/review.css";

const ALL_MODES = ["exact", "folded", "fuzzy", "word_flags"] as const;

export function ReviewSimilar() {
  const { t } = useI18n();
  const isAdmin = useIsAdmin();
  const toast = useToast();
  const [params] = useSearchParams();
  const [query, setQuery] = useState(params.get("q") ?? "");
  const [replacement, setReplacement] = useState(params.get("to") ?? "");
  const [modes, setModes] = useState<string[]>([...ALL_MODES]);
  const [items, setItems] = useState<SimilarMatch[] | null>(null);
  const [selected, setSelected] = useState<Record<string, boolean>>({});
  const [saveRule, setSaveRule] = useState(false);
  const [ruleAction, setRuleAction] = useState<CorrectionRule["action"]>("suggest");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  if (!isAdmin)
    return (
      <main className="mkt-review" aria-labelledby="similar-title">
        <h1 id="similar-title">{t("review.similar.title")}</h1>
        <p role="alert">{t("review.adminsOnly")}</p>
      </main>
    );

  const keyOf = (m: SimilarMatch) => `${m.transcript_id}:${m.segment_seq}:${m.char_start}`;

  const search = async () => {
    if (!query.trim()) return;
    setBusy(true);
    setError(null);
    try {
      const res = await reviewApi.searchSimilar({
        query: query.trim(),
        language: "ar",
        match_modes: modes,
      });
      setItems(res.items);
      const next: Record<string, boolean> = {};
      for (const it of res.items) next[keyOf(it)] = true;
      setSelected(next);
    } catch {
      setError(t("review.loadFailed"));
    } finally {
      setBusy(false);
    }
  };

  const apply = async () => {
    if (!items || !replacement.trim()) return;
    const chosen = items.filter((it) => selected[keyOf(it)]);
    if (!chosen.length) return;
    setBusy(true);
    setError(null);
    try {
      const res = await reviewApi.applySimilar({
        replacement: replacement.trim(),
        items: chosen.map((it) => ({
          transcript_id: it.transcript_id,
          segment_seq: it.segment_seq,
          char_start: it.char_start,
          char_len: it.char_len,
          before: it.matched_text,
          flag_id: it.flag_id,
        })),
        create_rule: saveRule
          ? {
              scope: "global",
              language: "ar",
              wrong: query.trim(),
              right_text: replacement.trim(),
              match_mode: "folded",
              action: ruleAction,
            }
          : undefined,
      });
      toast.show({
        id: `similar-${res.batch_id}`,
        tone: "success",
        message: (
          <span className="mkt-review-toast">
            <span>{t("review.similar.applied", { count: res.applied })}</span>
            <button
              type="button"
              onClick={() =>
                void reviewApi
                  .undoBatch(res.batch_id)
                  .then(() =>
                    toast.show({ id: "similar-undo", tone: "info", message: t("review.undone") })
                  )
              }
            >
              {t("review.undo")}
            </button>
          </span>
        ),
      });
      setItems((prev) => (prev ? prev.filter((it) => !selected[keyOf(it)]) : prev));
    } catch {
      setError(t("review.actionFailed"));
    } finally {
      setBusy(false);
    }
  };

  const toggleMode = (m: string) =>
    setModes((prev) => (prev.includes(m) ? prev.filter((x) => x !== m) : [...prev, m]));

  return (
    <main className="mkt-review" aria-labelledby="similar-title">
      <header className="mkt-review-head">
        <h1 id="similar-title">{t("review.similar.title")}</h1>
        <nav className="mkt-review-links">
          <Link to="/review">{t("review.title")}</Link>
          <Link to="/review/rules">{t("review.rules.title")}</Link>
        </nav>
      </header>
      <div className="mkt-review-filters">
        <label>
          {t("review.similar.query")}
          <input
            dir="auto"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            onKeyDown={(e) => e.key === "Enter" && void search()}
          />
        </label>
        <label>
          {t("review.similar.replacement")}
          <input dir="auto" value={replacement} onChange={(e) => setReplacement(e.target.value)} />
        </label>
        <button type="button" disabled={busy || !query.trim()} onClick={() => void search()}>
          {t("review.similar.search")}
        </button>
      </div>
      <div className="mkt-review-filters" role="group" aria-label={t("review.similar.modes")}>
        {ALL_MODES.map((m) => (
          <label key={m}>
            <input type="checkbox" checked={modes.includes(m)} onChange={() => toggleMode(m)} />
            {t(`review.similar.mode.${m}`)}
          </label>
        ))}
      </div>
      {error && <p role="alert">{error}</p>}
      {items && items.length === 0 && <p>{t("review.similar.empty")}</p>}
      {items && items.length > 0 && (
        <>
          <div className="mkt-review-actions">
            <label>
              <input
                type="checkbox"
                checked={saveRule}
                onChange={(e) => setSaveRule(e.target.checked)}
              />
              {t("review.similar.saveRule")}
            </label>
            {saveRule && (
              <select
                value={ruleAction}
                onChange={(e) => setRuleAction(e.target.value as CorrectionRule["action"])}
              >
                <option value="suggest">{t("review.rules.action.suggest")}</option>
                <option value="auto_apply">{t("review.rules.action.auto_apply")}</option>
              </select>
            )}
            <button
              type="button"
              disabled={busy || !replacement.trim()}
              onClick={() => void apply()}
            >
              {t("review.similar.apply")}
            </button>
          </div>
          <ul className="mkt-review-similar-list">
            {items.map((it) => {
              const k = keyOf(it);
              return (
                <li key={k}>
                  <label>
                    <input
                      type="checkbox"
                      checked={!!selected[k]}
                      onChange={(e) => setSelected((s) => ({ ...s, [k]: e.target.checked }))}
                    />
                    <strong dir={it.direction}>{it.matched_text}</strong> ({it.match_kind}) —{" "}
                    <span>{it.video_title}</span>
                  </label>
                  <p dir={it.direction}>{it.context}</p>
                  {it.clip_url && <audio controls preload="none" src={it.clip_url} />}
                </li>
              );
            })}
          </ul>
        </>
      )}
    </main>
  );
}
