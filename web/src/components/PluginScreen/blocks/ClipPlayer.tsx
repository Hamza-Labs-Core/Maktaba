// The audio around a word or a line (Epic 52 story 52.11; moved here from pages/review for
// the clip_player block, Epic 62 story 62.04): plays as the item opens, at 1× or another of
// its rates, replays from its start, loops, and nudges by a step. A clip that cannot load
// says so; the actions still work. The time controls run left to right in either
// direction of the page (back, then forward), as time does.
import { useEffect, useImperativeHandle, useRef, useState, type MutableRefObject } from "react";
import { useI18n } from "../../../lib/i18n";
import type { Clip } from "../../../lib/reviewApi";

export interface ClipControls {
  toggle: (rate: number) => void;
  replay: () => void;
  toggleLoop?: () => void;
  nudge?: (deltaSec: number) => void;
}

/** The Studio's player: 0.75×, 1× and 1.25×, loop and half-second nudges. */
const STUDIO = { rates: [0.75, 1, 1.25], loop: true, nudgeMs: 500 };
/** The review queue's: 1× and 0.75×. */
const QUEUE = { rates: [1, 0.75], loop: false, nudgeMs: 0 };

export function ClipPlayer({
  clip,
  controls,
  studio,
  rates,
  loop: canLoop,
  nudgeMs,
  autoplay = true,
}: {
  clip: Clip | null;
  controls: MutableRefObject<ClipControls | null>;
  /** the Studio's controls (rates, loop and nudges) */
  studio?: boolean;
  /** the rates offered (a screen's clip_player); 1× is the play button */
  rates?: number[];
  loop?: boolean;
  nudgeMs?: number;
  autoplay?: boolean;
}) {
  const { t, n } = useI18n();
  const preset = studio ? STUDIO : QUEUE;
  const offered = rates && rates.length > 0 ? rates : preset.rates;
  const loopOffered = canLoop ?? preset.loop;
  const step = (nudgeMs ?? preset.nudgeMs) / 1000;
  const audio = useRef<HTMLAudioElement | null>(null);
  const [failed, setFailed] = useState(false);
  const [rate, setRate] = useState(1);
  const [loop, setLoop] = useState(false);

  useEffect(() => {
    setFailed(false);
    const a = audio.current;
    if (!a || !clip) return;
    a.playbackRate = rate;
    a.loop = loop;
    if (autoplay) void a.play?.()?.catch?.(() => undefined);
  }, [clip?.url]);

  useEffect(() => {
    const a = audio.current;
    if (a) a.loop = loop;
  }, [loop]);

  useImperativeHandle(controls, () => ({
    toggle: (r: number) => {
      const a = audio.current;
      if (!a) return;
      a.playbackRate = r;
      setRate(r);
      if (a.paused) void a.play?.()?.catch?.(() => undefined);
      else a.pause();
    },
    replay: () => {
      const a = audio.current;
      if (!a) return;
      a.currentTime = 0;
      void a.play?.()?.catch?.(() => undefined);
    },
    toggleLoop: () => {
      if (loopOffered) setLoop((v) => !v);
    },
    nudge: (deltaSec: number) => {
      const a = audio.current;
      if (!a) return;
      a.currentTime = Math.max(0, (a.currentTime || 0) + deltaSec);
    },
  }));

  if (!clip || failed) return <p className="mkt-review-noaudio">{t("review.noAudio")}</p>;
  const rateLabel = (r: number) =>
    r === 0.75
      ? t("review.slow")
      : r === 1.25
        ? t("review.studio.fast")
        : t("pluginScreen.clip.rate", { rate: n(r) });
  return (
    <div className="mkt-review-player">
      <audio
        ref={audio}
        src={clip.url}
        preload="auto"
        loop={loop}
        onError={() => setFailed(true)}
        data-testid="review-audio"
      />
      <button type="button" onClick={() => controls.current?.toggle(1)}>
        {t("review.play")}
      </button>
      {offered
        .filter((r) => r !== 1)
        .map((r) => (
          <button key={r} type="button" onClick={() => controls.current?.toggle(r)}>
            {rateLabel(r)}
          </button>
        ))}
      <button type="button" onClick={() => controls.current?.replay()}>
        {t("review.replay")}
      </button>
      {loopOffered && (
        <button type="button" aria-pressed={loop} onClick={() => controls.current?.toggleLoop?.()}>
          {t("review.studio.loop")}
        </button>
      )}
      {step > 0 && (
        <span
          className="mkt-review-nudge"
          dir="ltr"
          role="group"
          aria-label={t("pluginScreen.clip.nudge")}
        >
          <button
            type="button"
            aria-label={t("pluginScreen.clip.back", { sec: n(step) })}
            onClick={() => controls.current?.nudge?.(-step)}
          >
            −{step}s
          </button>
          <button
            type="button"
            aria-label={t("pluginScreen.clip.forward", { sec: n(step) })}
            onClick={() => controls.current?.nudge?.(step)}
          >
            +{step}s
          </button>
        </span>
      )}
    </div>
  );
}
