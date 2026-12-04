// The audio around the word (Epic 52, story 52.11): plays as the word opens, at 1× or
// 0.75×, replays from its start. A clip that cannot load says so; the actions still work.
import { useEffect, useImperativeHandle, useRef, useState, type MutableRefObject } from "react";
import { useI18n } from "../../lib/i18n";
import type { Clip } from "../../lib/reviewApi";

export interface ClipControls {
  toggle: (rate: number) => void;
  replay: () => void;
  toggleLoop?: () => void;
  nudge?: (deltaSec: number) => void;
}

export function ClipPlayer({
  clip,
  controls,
  studio,
}: {
  clip: Clip | null;
  controls: MutableRefObject<ClipControls | null>;
  studio?: boolean;
}) {
  const { t } = useI18n();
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
    void a.play?.()?.catch?.(() => undefined);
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
      setLoop((v) => !v);
    },
    nudge: (deltaSec: number) => {
      const a = audio.current;
      if (!a) return;
      a.currentTime = Math.max(0, (a.currentTime || 0) + deltaSec);
    },
  }));

  if (!clip || failed) return <p className="mkt-review-noaudio">{t("review.noAudio")}</p>;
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
      <button type="button" onClick={() => controls.current?.toggle(0.75)}>
        {t("review.slow")}
      </button>
      {studio && (
        <button type="button" onClick={() => controls.current?.toggle(1.25)}>
          {t("review.studio.fast")}
        </button>
      )}
      <button type="button" onClick={() => controls.current?.replay()}>
        {t("review.replay")}
      </button>
      {studio && (
        <>
          <button
            type="button"
            aria-pressed={loop}
            onClick={() => controls.current?.toggleLoop?.()}
          >
            {t("review.studio.loop")}
          </button>
          <button type="button" onClick={() => controls.current?.nudge?.(-0.5)}>
            -0.5s
          </button>
          <button type="button" onClick={() => controls.current?.nudge?.(0.5)}>
            +0.5s
          </button>
        </>
      )}
    </div>
  );
}
