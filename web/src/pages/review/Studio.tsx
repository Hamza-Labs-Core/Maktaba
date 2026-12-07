// /review/studio, /review/studio/:videoId, /review/eval/:setId — Listen-and-Correct Studio
// (Epic 61, story 61.02): player-synced segment audio + RTL Arabic editing + durable undoable
// verification for building the held-out eval set and correcting full lecture segments.
import { useCallback, useEffect, useRef, useState } from "react";
import { Link, useParams } from "react-router-dom";
import { useToast } from "@ds/components/Toast/Toast";
import { useIsAdmin } from "../../components/queue/useIsAdmin";
import { api, ApiError } from "../../lib/api";
import { useI18n } from "../../lib/i18n";
import { reviewApi, type Clip, type EvalItem, type EvalSet } from "../../lib/reviewApi";
import { useWindowKeydown } from "../../lib/useWindowKeydown";
import { ClipPlayer, type ClipControls } from "../../components/PluginScreen/blocks/ClipPlayer";
import { studioKeyAction } from "./studioKeys";
import "../../styles/review.css";

interface VideoSegment {
  id: number;
  seq: number;
  start_sec: number;
  end_sec: number;
  text: string;
  raw?: string;
}

interface StudioItem {
  key: string;
  evalItemId?: string;
  videoId: string;
  videoTitle: string;
  seq: number;
  startSec: number;
  endSec: number;
  language: string;
  direction: "rtl" | "ltr";
  originalText: string;
  currentText: string;
  before: string;
  after: string;
  status: "pending" | "verified" | "skipped";
}

function evalToStudio(it: EvalItem): StudioItem {
  return {
    key: it.id,
    evalItemId: it.id,
    videoId: it.video_id,
    videoTitle: it.video_title,
    seq: it.segment_seq,
    startSec: it.start_sec,
    endSec: it.end_sec,
    language: it.language || "ar",
    direction: it.direction,
    originalText: it.original_text,
    currentText: it.ref_text ?? it.current_text,
    before: it.before,
    after: it.after,
    status: it.status,
  };
}

export function ReviewStudio() {
  const { t } = useI18n();
  const isAdmin = useIsAdmin();
  const toast = useToast();
  const { setId, videoId } = useParams<{ setId?: string; videoId?: string }>();
  const [sets, setSets] = useState<EvalSet[] | null>(null);
  const [items, setItems] = useState<StudioItem[] | null>(null);
  const [index, setIndex] = useState(0);
  const [text, setText] = useState("");
  const [clip, setClip] = useState<Clip | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<"forbidden" | "load" | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const undoStack = useRef<
    Array<
      | { kind: "eval"; setId: string; itemId: string; label: string }
      | { kind: "edit"; editId: string; label: string }
    >
  >([]);
  const field = useRef<HTMLTextAreaElement | null>(null);
  const player = useRef<ClipControls | null>(null);

  const load = useCallback(async () => {
    try {
      setError(null);
      if (setId) {
        const res = await reviewApi.evalItems(setId, { limit: 500 });
        const mapped = res.items.map(evalToStudio);
        setItems(mapped);
        const firstPending = mapped.findIndex((x) => x.status === "pending");
        setIndex(firstPending >= 0 ? firstPending : 0);
      } else if (videoId) {
        const res = await api.get<{ items: VideoSegment[]; language?: string }>(
          `/api/videos/${encodeURIComponent(videoId)}/segments`
        );
        const segs = res.items ?? [];
        const lang = res.language || "ar";
        const dir: "rtl" | "ltr" = lang.startsWith("ar") ? "rtl" : "ltr";
        setItems(
          segs.map((s, i) => ({
            key: `${videoId}:${s.seq}`,
            videoId,
            videoTitle: videoId,
            seq: s.seq,
            startSec: s.start_sec,
            endSec: s.end_sec,
            language: lang,
            direction: dir,
            originalText: s.raw ?? s.text,
            currentText: s.raw ?? s.text,
            before: i > 0 ? (segs[i - 1].raw ?? segs[i - 1].text) : "",
            after: i + 1 < segs.length ? (segs[i + 1].raw ?? segs[i + 1].text) : "",
            status: "pending",
          }))
        );
        setIndex(0);
      } else {
        const res = await reviewApi.evalSets();
        setSets(res.items);
      }
    } catch (e) {
      setError(
        e instanceof ApiError && (e.status === 403 || e.status === 401) ? "forbidden" : "load"
      );
    }
  }, [setId, videoId]);

  useEffect(() => {
    if (isAdmin) void load();
  }, [isAdmin, load]);

  const current = items && items[index] ? items[index] : null;

  useEffect(() => {
    let gone = false;
    setClip(null);
    setNotice(null);
    if (!current) return;
    setText(current.currentText);
    void reviewApi
      .segmentClip(current.videoId, current.seq)
      .then((c) => !gone && setClip(c))
      .catch(() => !gone && setClip(null));
    return () => {
      gone = true;
    };
  }, [current?.key]);

  const undo = useCallback(async () => {
    const last = undoStack.current.pop();
    if (!last) return;
    try {
      if (last.kind === "eval") {
        await reviewApi.undoEvalItem(last.setId, last.itemId);
      } else {
        await reviewApi.undoEdit(last.editId);
      }
      toast.show({ id: "studio-undo", tone: "info", message: t("review.undone") });
      await load();
    } catch {
      toast.show({ id: "studio-undo", tone: "warn", message: t("review.undoFailed") });
    }
  }, [load, t, toast]);

  const submit = useCallback(
    async (action: "verify" | "skip") => {
      if (!current || busy) return;
      setBusy(true);
      setNotice(null);
      try {
        const trimmed = text.trim();
        let editId: string | null = null;
        let savedText = current.currentText;
        if (setId && current.evalItemId) {
          const res = await reviewApi.verifyEvalItem(setId, current.evalItemId, {
            action,
            text: action === "verify" ? trimmed : undefined,
            before: current.currentText,
          });
          editId = res.edit_id;
          savedText = res.text;
        } else if (action === "verify" && trimmed && trimmed !== current.currentText) {
          const res = await reviewApi.fixWord(current.videoId, {
            segment_seq: current.seq,
            char_start: 0,
            char_len: Array.from(current.currentText).length,
            before: current.currentText,
            text: trimmed,
            action: "correct",
            language: current.language,
          });
          editId = res.edit_id;
          savedText = res.text;
        }
        if (setId && current.evalItemId) {
          const label = t("review.studio.saved");
          undoStack.current.push({ kind: "eval", setId, itemId: current.evalItemId, label });
          toast.show({
            id: `studio-${current.key}`,
            tone: "success",
            message: (
              <span className="mkt-review-toast">
                <span>{label}</span>
                <button type="button" onClick={() => void undo()}>
                  {t("review.undo")}
                </button>
              </span>
            ),
          });
        } else if (editId) {
          const label = t("review.studio.saved");
          undoStack.current.push({ kind: "edit", editId, label });
          toast.show({
            id: `studio-${current.key}`,
            tone: "success",
            message: (
              <span className="mkt-review-toast">
                <span>{label}</span>
                <button type="button" onClick={() => void undo()}>
                  {t("review.undo")}
                </button>
              </span>
            ),
          });
        }
        setItems((prev) =>
          prev
            ? prev.map((it, i) =>
                i === index
                  ? {
                      ...it,
                      currentText: savedText,
                      status: action === "skip" ? "skipped" : "verified",
                    }
                  : it
              )
            : prev
        );
        setIndex((i) => Math.min(i + 1, Math.max(0, (items?.length ?? 1) - 1)));
      } catch (e) {
        if (e instanceof ApiError && e.status === 409) {
          setNotice(t("review.stale"));
          void load();
        } else {
          setNotice(t("review.actionFailed"));
        }
      } finally {
        setBusy(false);
      }
    },
    [current, busy, text, setId, index, items?.length, t, toast, undo, load]
  );

  useWindowKeydown((e: KeyboardEvent) => {
    if (!current) return;
    const inField = document.activeElement === field.current;
    const act = studioKeyAction(e, inField);
    if (!act) return;
    e.preventDefault();
    e.stopPropagation();
    switch (act.kind) {
      case "next":
        setIndex((i) => Math.min(i + 1, Math.max(0, (items?.length ?? 1) - 1)));
        break;
      case "prev":
        setIndex((i) => Math.max(0, i - 1));
        break;
      case "play":
        player.current?.toggle(act.rate);
        break;
      case "replay":
        player.current?.replay();
        break;
      case "loop":
        player.current?.toggleLoop?.();
        break;
      case "nudge":
        player.current?.nudge?.(act.delta);
        break;
      case "edit":
        field.current?.focus();
        break;
      case "verify":
        void submit("verify");
        break;
      case "skip":
        void submit("skip");
        break;
      case "undo":
        void undo();
        break;
      case "leave":
        field.current?.blur();
        break;
    }
  }, true);

  if (!isAdmin || error === "forbidden")
    return (
      <main className="mkt-review" aria-labelledby="studio-title">
        <h1 id="studio-title">{t("review.studio.title")}</h1>
        <p role="alert">{t("review.adminsOnly")}</p>
      </main>
    );

  // Landing view: list eval sets
  if (!setId && !videoId) {
    return (
      <main className="mkt-review" aria-labelledby="studio-title">
        <header className="mkt-review-head">
          <h1 id="studio-title">{t("review.studio.title")}</h1>
          <nav className="mkt-review-links">
            <Link to="/review">{t("review.title")}</Link>
          </nav>
        </header>
        {error === "load" && <p role="alert">{t("review.loadFailed")}</p>}
        {sets && sets.length === 0 && <p>{t("review.studio.emptySets")}</p>}
        {sets && sets.length > 0 && (
          <ul className="mkt-review-sets">
            {sets.map((s) => (
              <li key={s.id}>
                <Link to={`/review/eval/${s.id}`}>
                  <strong>{s.name}</strong> ({s.language} · {s.verified_items}/{s.total_items} ·{" "}
                  {(s.verified_sec / 60).toFixed(1)}m / {(s.total_sec / 60).toFixed(1)}m)
                </Link>
              </li>
            ))}
          </ul>
        )}
      </main>
    );
  }

  const verifiedCount = (items ?? []).filter((x) => x.status === "verified").length;

  return (
    <main className="mkt-review" aria-labelledby="studio-title">
      <header className="mkt-review-head">
        <h1 id="studio-title">{t("review.studio.title")}</h1>
        <nav className="mkt-review-links">
          <Link to="/review">{t("review.title")}</Link>
          <Link to="/review/studio">{t("review.studio.allSets")}</Link>
        </nav>
      </header>
      {error === "load" && <p role="alert">{t("review.loadFailed")}</p>}
      {items && items.length === 0 && <p>{t("review.studio.emptyItems")}</p>}
      {items && items.length > 0 && current && (
        <>
          <p className="mkt-review-progress" role="status">
            {t("review.studio.progress", {
              done: verifiedCount,
              total: items.length,
              current: index + 1,
            })}
          </p>
          {notice && <p role="status">{notice}</p>}
          <ClipPlayer clip={clip} controls={player} studio />
          {current.before && (
            <p className="mkt-review-ctx" dir={current.direction}>
              {current.before}
            </p>
          )}
          <label className="mkt-review-edit">
            {t("review.studio.segmentLabel")}
            <textarea
              ref={field}
              dir={current.direction}
              lang={current.language}
              rows={3}
              value={text}
              disabled={busy}
              onChange={(e) => setText(e.target.value)}
            />
          </label>
          {current.after && (
            <p className="mkt-review-ctx" dir={current.direction}>
              {current.after}
            </p>
          )}
          <div className="mkt-review-actions">
            <button type="button" disabled={busy} onClick={() => void submit("verify")}>
              {t("review.studio.verify")}
            </button>
            <button type="button" disabled={busy} onClick={() => void submit("skip")}>
              {t("review.skip")}
            </button>
            <button
              type="button"
              disabled={busy || index === 0}
              onClick={() => setIndex((i) => Math.max(0, i - 1))}
            >
              {t("review.studio.prev")}
            </button>
            <button
              type="button"
              disabled={busy || index >= items.length - 1}
              onClick={() => setIndex((i) => Math.min(items.length - 1, i + 1))}
            >
              {t("review.studio.next")}
            </button>
          </div>
        </>
      )}
    </main>
  );
}
