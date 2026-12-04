// /review/similar — Find Similar Everywhere & Bulk Apply (Epic 61, story 61.03).
import { useState } from "react";
import { Link, useSearchParams } from "react-router-dom";
import { useToast } from "@ds/components/Toast/Toast";
import { useIsAdmin } from "../../components/queue/useIsAdmin";
import { ApiError, type Problem } from "../../lib/api";
import { useI18n } from "../../lib/i18n";
import { reviewApi, type CorrectionRule, type SimilarMatch } from "../../lib/reviewApi";
import "../../styles/review.css";

interface ApplySimilarProblem extends Problem {
  batch_id?: string;
  applied?: number;
  skipped_stale?: number;
  failed?: number;
  rule_failed?: boolean;
}

const ALL_MODES = ["exact", "folded", "fuzzy", "word_flags"] as const;
const RULE_SCOPES: ReadonlyArray<CorrectionRule["scope"]> = [
  "library",
  "speaker",
  "channel",
  "global",
];

export function ReviewSimilar() {
  const { t } = useI18n();
  const isAdmin = useIsAdmin();
  const toast = useToast();
  const [params] = useSearchParams();
  const [query, setQuery] = useState(params.get("q") ?? "");
  const [replacement, setReplacement] = useState(params.get("to") ?? "");
  const [modes, setModes] = useState<string[]>([...ALL_MODES]);
  const [items, setItems] = useState<SimilarMatch[] | null>(null);
  const [nextCursor, setNextCursor] = useState<string | null>(null);
  const [selected, setSelected] = useState<Record<string, boolean>>({});
  const [saveRule, setSaveRule] = useState(false);
  const [ruleScope, setRuleScope] = useState<CorrectionRule["scope"]>("library");
  const [ruleScopeId, setRuleScopeId] = useState("");
  const [ruleMatchMode, setRuleMatchMode] = useState<CorrectionRule["match_mode"]>("exact");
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

  const search = async (cursor?: string) => {
    if (!query.trim()) return;
    setBusy(true);
    setError(null);
    try {
      const res = await reviewApi.searchSimilar({
        query: query.trim(),
        language: "ar",
        match_modes: modes,
        cursor,
      });
      setItems((prev) => (cursor && prev ? [...prev, ...res.items] : res.items));
      setNextCursor(res.next_cursor ?? null);
      setSelected((prev) => {
        const next: Record<string, boolean> = cursor ? { ...prev } : {};
        // Leave fuzzy (edit-distance 1) matches unchecked by default so different Arabic words
        // (e.g. علمه / عمله) are never rewritten without explicit reviewer confirmation.
        for (const it of res.items) next[keyOf(it)] = it.match_kind !== "fuzzy";
        return next;
      });
      if (!cursor && res.items.length > 0 && !ruleScopeId) {
        setRuleScopeId(res.items[0].library_id);
      }
    } catch {
      setError(t("review.loadFailed"));
    } finally {
      setBusy(false);
    }
  };

  const undoBatch = async (batchId: string) => {
    try {
      const res = await reviewApi.undoBatch(batchId);
      const skippedCount = res.skipped?.length ?? 0;
      if (skippedCount > 0) {
        toast.show({
          id: "similar-undo",
          tone: "warn",
          message: t("review.similar.undonePartial", {
            undone: res.undone,
            skipped: skippedCount,
          }),
        });
      } else {
        toast.show({ id: "similar-undo", tone: "info", message: t("review.undone") });
      }
    } catch {
      toast.show({ id: "similar-undo", tone: "warn", message: t("review.undoFailed") });
    }
  };

  const showBatchToast = (batchId: string, tone: "success" | "warn", text: string) => {
    toast.show({
      id: `similar-${batchId}`,
      tone,
      message: (
        <span className="mkt-review-toast">
          <span>{text}</span>
          <button type="button" onClick={() => void undoBatch(batchId)}>
            {t("review.undo")}
          </button>
        </span>
      ),
    });
  };

  const apply = async () => {
    if (!items || !replacement.trim()) return;
    const chosen = items.filter((it) => selected[keyOf(it)]);
    if (!chosen.length) return;
    setBusy(true);
    setError(null);
    try {
      const effectiveScopeId =
        ruleScope === "global" ? undefined : ruleScopeId.trim() || chosen[0]?.library_id;
      const effectiveMatchMode: CorrectionRule["match_mode"] =
        ruleAction === "auto_apply" ? "exact" : ruleMatchMode;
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
              scope: ruleScope,
              scope_id: effectiveScopeId,
              language: "ar",
              wrong: query.trim(),
              right_text: replacement.trim(),
              match_mode: effectiveMatchMode,
              action: ruleAction,
            }
          : undefined,
      });
      showBatchToast(res.batch_id, "success", t("review.similar.applied", { count: res.applied }));
      setItems((prev) => (prev ? prev.filter((it) => !selected[keyOf(it)]) : prev));
    } catch (err) {
      const problem = err instanceof ApiError ? (err.problem as ApplySimilarProblem) : undefined;
      if (problem?.batch_id && typeof problem.applied === "number" && problem.applied > 0) {
        const failedCount = typeof problem.failed === "number" ? problem.failed : 0;
        const msg =
          problem.rule_failed && failedCount === 0
            ? t("review.similar.ruleFailed", { applied: problem.applied })
            : t("review.similar.partialFailed", {
                applied: problem.applied,
                failed: failedCount,
              });
        setError(msg);
        showBatchToast(problem.batch_id, "warn", msg);
        if (problem.rule_failed && failedCount === 0) {
          setItems((prev) => (prev ? prev.filter((it) => !selected[keyOf(it)]) : prev));
        }
      } else {
        setError(t("review.actionFailed"));
      }
    } finally {
      setBusy(false);
    }
  };

  const toggleMode = (m: string) =>
    setModes((prev) => (prev.includes(m) ? prev.filter((x) => x !== m) : [...prev, m]));

  const onActionChange = (next: CorrectionRule["action"]) => {
    setRuleAction(next);
    if (next === "auto_apply") setRuleMatchMode("exact");
  };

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
              <>
                <select
                  aria-label={t("review.rules.scope")}
                  value={ruleScope}
                  onChange={(e) => {
                    const next = e.target.value as CorrectionRule["scope"];
                    setRuleScope(next);
                    if (next === "library" && items.length > 0 && !ruleScopeId) {
                      setRuleScopeId(items[0].library_id);
                    }
                  }}
                >
                  {RULE_SCOPES.map((s) => (
                    <option key={s} value={s}>
                      {t(`review.rules.scope.${s}`)}
                    </option>
                  ))}
                </select>
                {ruleScope !== "global" && (
                  <input
                    aria-label={t("review.rules.scopeId")}
                    placeholder={t("review.rules.scopeId")}
                    value={ruleScopeId}
                    onChange={(e) => setRuleScopeId(e.target.value)}
                  />
                )}
                <select
                  aria-label={t("review.similar.modes")}
                  value={ruleMatchMode}
                  onChange={(e) => setRuleMatchMode(e.target.value as CorrectionRule["match_mode"])}
                >
                  <option value="exact">{t("review.similar.mode.exact")}</option>
                  <option value="folded" disabled={ruleAction === "auto_apply"}>
                    {t("review.similar.mode.folded")}
                  </option>
                </select>
                <select
                  aria-label={t("review.rules.actionLabel")}
                  value={ruleAction}
                  onChange={(e) => onActionChange(e.target.value as CorrectionRule["action"])}
                >
                  <option value="suggest">{t("review.rules.action.suggest")}</option>
                  <option value="auto_apply">{t("review.rules.action.auto_apply")}</option>
                </select>
              </>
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
          {nextCursor && (
            <button type="button" disabled={busy} onClick={() => void search(nextCursor)}>
              {t("review.similar.loadMore")}
            </button>
          )}
        </>
      )}
    </main>
  );
}
