// Fix everywhere (Epic 62 story 62.04, README §5.3 and §8.2): the `fix` button's dialog.
// It takes the line's changed span (asking which when there are several), previews the
// fix with the plugin's `fix.preview` (matches and videos per library, "at least" when the
// count stopped early, three example lines with their clips), offers the two matching
// modes with what each does for future transcripts, the switch "Also fix future
// transcripts", and for an admin the libraries (this one, all, some) and the scope of the
// future rule; it starts the run with `fix.start`. A future fix from an exact run is
// applied automatically; from a folded run it is only suggested in review, because an
// automatic rule needs exact matching.
import { Modal } from "@ds/components/Modal/Modal";
import { useEffect, useId, useState } from "react";
import { bidiIsolate, useI18n } from "../../lib/i18n";
import { pluralKey } from "../../lib/plural";
import { screensApi, screenErrorText, isPluginOff, type ActionAnswer } from "./api";
import { field } from "./bind";
import { clipOf } from "./blocks/ClipBlock";
import { useLibraryOptions } from "./blocks/pickers";
import type { ChangedSpan } from "./types";

export const FIX_PREVIEW = "fix.preview";
export const FIX_START = "fix.start";

export type MatchMode = "exact" | "folded";
type Which = "this" | "all" | "some";

export interface LibraryCount {
  library_id: string;
  matches: number;
  videos: number;
  complete: boolean;
}

export interface Example {
  text: string;
  title: string;
  dir: "rtl" | "ltr" | "auto";
  clip: string | null;
}

export interface Preview {
  perLibrary: LibraryCount[];
  examples: Example[];
}

const num = (v: unknown) => (typeof v === "number" && Number.isFinite(v) ? v : 0);

/** fix.preview's answer, read defensively: {per_library: [...], examples: [...]} */
export function readPreview(result: unknown): Preview {
  const per = field(result, ["per_library"]);
  const ex = field(result, ["examples"]);
  return {
    perLibrary: (Array.isArray(per) ? per : [])
      .map((p) => ({
        library_id: String(field(p, ["library_id"]) ?? ""),
        matches: num(field(p, ["matches"])),
        videos: num(field(p, ["videos"])),
        complete: field(p, ["complete"]) !== false,
      }))
      .filter((p) => p.library_id !== ""),
    examples: (Array.isArray(ex) ? ex : []).slice(0, 3).map((e) => {
      const d = field(e, ["direction"]);
      const clip =
        clipOf(field(e, ["clip"]))?.url ??
        clipOf({ url: field(e, ["clip_url"]) })?.url ??
        clipOf(e)?.url ??
        null;
      const text = field(e, ["text"]) ?? field(e, ["context"]);
      const title = field(e, ["video_title"]);
      return {
        text: typeof text === "string" ? text : "",
        title: typeof title === "string" ? title : "",
        dir: d === "rtl" || d === "ltr" ? d : "auto",
        clip,
      };
    }),
  };
}

export function FixDialog({
  plugin,
  spans,
  library,
  admin,
  onClose,
  onStarted,
  onOff,
}: {
  plugin: string;
  spans: ChangedSpan[];
  /** the line's library: a reviewer's only choice, an admin's "this one" */
  library: string | null;
  admin: boolean;
  onClose: () => void;
  onStarted: (answer: ActionAnswer, label: string) => void;
  /** the plugin was turned off meanwhile */
  onOff: () => void;
}) {
  const { t, n, locale } = useI18n();
  const id = useId();
  const libs = useLibraryOptions(admin);
  const [which, setWhich] = useState(0);
  const [mode, setMode] = useState<MatchMode>("exact");
  const [scope, setScope] = useState<Which>(library ? "this" : "all");
  const [some, setSome] = useState<string[]>(library ? [library] : []);
  const [future, setFuture] = useState(false);
  const [ruleScope, setRuleScope] = useState<"library" | "global">("library");
  const [preview, setPreview] = useState<Preview | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [starting, setStarting] = useState(false);

  const span = spans[Math.min(which, spans.length - 1)];
  const chosen: string[] | undefined = !admin
    ? library
      ? [library]
      : []
    : scope === "this"
      ? library
        ? [library]
        : []
      : scope === "some"
        ? some
        : undefined; // all

  const previewKey = span ? JSON.stringify([span.before, span.after, mode, chosen ?? null]) : null;

  useEffect(() => {
    if (!previewKey || !span) return;
    if (chosen && chosen.length === 0) {
      setPreview({ perLibrary: [], examples: [] });
      return;
    }
    let gone = false;
    setLoading(true);
    setError(null);
    const timer = setTimeout(() => {
      screensApi
        .action(plugin, FIX_PREVIEW, {
          before: span.before,
          after: span.after,
          match_mode: mode,
          ...(chosen ? { libraries: chosen } : {}),
        })
        .then(
          (a) => {
            if (gone) return;
            setPreview(readPreview(a.result));
            setLoading(false);
          },
          (e: unknown) => {
            if (gone) return;
            setLoading(false);
            if (isPluginOff(e)) onOff();
            else setError(screenErrorText(e, t, admin));
          }
        );
    }, 250);
    return () => {
      gone = true;
      clearTimeout(timer);
    };
  }, [plugin, previewKey]);

  if (!span) return null;
  const nameOf = (lib: string) => libs.find((l) => l.id === lib)?.name ?? lib;
  const total = (preview?.perLibrary ?? []).reduce((s, p) => s + p.matches, 0);
  const targets = chosen ?? (preview?.perLibrary ?? []).map((p) => p.library_id);
  const canStart = !starting && !loading && targets.length > 0 && total > 0;

  const countLine = (p: LibraryCount) => {
    const matches = t(pluralKey(locale, "pluginScreen.fix.matches", p.matches), {
      count: n(p.matches),
    });
    const videos = t(pluralKey(locale, "pluginScreen.fix.videos", p.videos), {
      count: n(p.videos),
    });
    return t(p.complete ? "pluginScreen.fix.count" : "pluginScreen.fix.countAtLeast", {
      matches,
      videos,
    });
  };

  const start = async () => {
    setStarting(true);
    setError(null);
    try {
      const a = await screensApi.action(plugin, FIX_START, {
        before: span.before,
        after: span.after,
        match_mode: mode,
        libraries: targets,
        future: { on: future, scope: admin && future ? ruleScope : "library" },
      });
      onStarted(
        a,
        t("pluginScreen.fix.started", {
          before: bidiIsolate(span.before),
          after: bidiIsolate(span.after),
        })
      );
    } catch (e) {
      if (isPluginOff(e)) onOff();
      else setError(screenErrorText(e, t, admin));
    } finally {
      setStarting(false);
    }
  };

  return (
    <Modal
      open
      onClose={onClose}
      title={t("pluginScreen.fix.title")}
      className="mkt-pscreen-fix"
      footer={
        <>
          <button type="button" className="mkt-btn" onClick={onClose}>
            {t("common.cancel")}
          </button>
          <button
            type="button"
            className="mkt-btn mkt-btn--primary"
            disabled={!canStart}
            onClick={() => void start()}
          >
            {starting ? t("pluginScreen.fix.starting") : t("pluginScreen.fix.start")}
          </button>
        </>
      }
    >
      {spans.length > 1 ? (
        <fieldset className="mkt-pscreen-fix__group">
          <legend>{t("pluginScreen.fix.which")}</legend>
          {spans.map((s, i) => (
            <label key={i}>
              <input
                type="radio"
                name={`${id}-span`}
                checked={i === which}
                onChange={() => setWhich(i)}
              />
              {t("pluginScreen.line.change", {
                before: bidiIsolate(s.before),
                after: bidiIsolate(s.after),
              })}
            </label>
          ))}
        </fieldset>
      ) : (
        <p className="mkt-pscreen-fix__change">
          {t("pluginScreen.line.change", {
            before: bidiIsolate(span.before),
            after: bidiIsolate(span.after),
          })}
        </p>
      )}

      <fieldset className="mkt-pscreen-fix__group">
        <legend>{t("pluginScreen.fix.mode")}</legend>
        {(["exact", "folded"] as const).map((m) => (
          <label key={m}>
            <input
              type="radio"
              name={`${id}-mode`}
              checked={mode === m}
              onChange={() => setMode(m)}
              aria-describedby={`${id}-mode-${m}`}
            />
            {t(`pluginScreen.fix.mode.${m}`)}
            <small id={`${id}-mode-${m}`}>{t(`pluginScreen.fix.mode.${m}.what`)}</small>
          </label>
        ))}
      </fieldset>

      {admin && (
        <fieldset className="mkt-pscreen-fix__group">
          <legend>{t("pluginScreen.fix.libraries")}</legend>
          {(library ? (["this", "all", "some"] as const) : (["all", "some"] as const)).map((w) => (
            <label key={w}>
              <input
                type="radio"
                name={`${id}-libs`}
                checked={scope === w}
                onChange={() => setScope(w)}
              />
              {w === "this"
                ? t("pluginScreen.fix.libraries.this", { name: bidiIsolate(nameOf(library!)) })
                : t(`pluginScreen.fix.libraries.${w}`)}
            </label>
          ))}
          {scope === "some" && (
            <div className="mkt-pscreen-fix__some">
              {libs.map((l) => (
                <label key={l.id}>
                  <input
                    type="checkbox"
                    checked={some.includes(l.id)}
                    onChange={(e) =>
                      setSome((s) =>
                        e.target.checked ? [...s, l.id] : s.filter((x) => x !== l.id)
                      )
                    }
                  />
                  <bdi>{l.name}</bdi>
                </label>
              ))}
            </div>
          )}
        </fieldset>
      )}

      <section className="mkt-pscreen-fix__preview" aria-live="polite" aria-busy={loading}>
        <h3>{t("pluginScreen.fix.preview")}</h3>
        {loading && <p>{t("pluginScreen.fix.counting")}</p>}
        {error && <p role="alert">{error}</p>}
        {!loading && preview && (
          <>
            {preview.perLibrary.length === 0 || total === 0 ? (
              <p>{t("pluginScreen.fix.noMatches")}</p>
            ) : (
              <ul>
                {preview.perLibrary.map((p) => (
                  <li key={p.library_id}>
                    <bdi>{nameOf(p.library_id)}</bdi>: {countLine(p)}
                  </li>
                ))}
              </ul>
            )}
            {preview.examples.length > 0 && (
              <>
                <h4>{t("pluginScreen.fix.examples")}</h4>
                <ol className="mkt-pscreen-fix__examples">
                  {preview.examples.map((e, i) => (
                    <li key={i}>
                      <bdi dir={e.dir}>{e.text}</bdi>
                      {e.title && (
                        <small>
                          {" "}
                          <bdi dir="auto">{e.title}</bdi>
                        </small>
                      )}
                      {e.clip && (
                        <audio
                          controls
                          preload="none"
                          src={e.clip}
                          aria-label={t("pluginScreen.fix.exampleClip", { n: n(i + 1) })}
                        />
                      )}
                    </li>
                  ))}
                </ol>
              </>
            )}
          </>
        )}
      </section>

      <label className="mkt-pscreen-switch">
        <input
          type="checkbox"
          role="switch"
          checked={future}
          onChange={(e) => setFuture(e.target.checked)}
          aria-describedby={`${id}-future`}
        />
        {t("pluginScreen.fix.future")}
      </label>
      <p id={`${id}-future`} className="mkt-pscreen-fix__future">
        {t(`pluginScreen.fix.future.${mode}`)}
      </p>
      {admin && future && (
        <fieldset className="mkt-pscreen-fix__group">
          <legend>{t("pluginScreen.fix.ruleScope")}</legend>
          {(["library", "global"] as const).map((s) => (
            <label key={s}>
              <input
                type="radio"
                name={`${id}-rule`}
                checked={ruleScope === s}
                onChange={() => setRuleScope(s)}
              />
              {t(`pluginScreen.scope.${s}`)}
            </label>
          ))}
        </fieldset>
      )}
    </Modal>
  );
}
