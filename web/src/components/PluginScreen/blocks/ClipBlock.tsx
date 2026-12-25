// The clip_player block (story 62.04): Maktaba's clip player (ClipPlayer.tsx) for the clip
// its action answers, {url, start, end, expires_at} with a signed URL on this home. The
// clip is asked again when its arguments change (another item selected); a URL that is
// not this home's own path is not played.
import { useEffect, useState, type MutableRefObject } from "react";
import type { Clip } from "../../../lib/reviewApi";
import { screensApi } from "../api";
import { bindArgs } from "../bind";
import { useScreen } from "../context";
import type { ClipPlayerBlock } from "../types";
import { ClipPlayer, type ClipControls } from "./ClipPlayer";

/** An action's answer as a clip: a path on this home, never another site's URL. */
export function clipOf(result: unknown): Clip | null {
  if (!result || typeof result !== "object") return null;
  const r = result as Record<string, unknown>;
  const url = r.url;
  if (typeof url !== "string" || !url.startsWith("/") || url.startsWith("//")) return null;
  return {
    url,
    start: typeof r.start === "number" ? r.start : 0,
    end: typeof r.end === "number" ? r.end : 0,
    expires_at: typeof r.expires_at === "string" ? r.expires_at : "",
  };
}

export function ClipBlock({
  block,
  controls,
  onError,
}: {
  block: ClipPlayerBlock;
  controls: MutableRefObject<ClipControls | null>;
  onError: (e: unknown) => void;
}) {
  const { plugin, bind } = useScreen();
  const args = bindArgs(block.clip.args, bind);
  // every argument the screen names must be there (an item is selected)
  const ready = Object.keys(block.clip.args ?? {}).every((k) => k in args);
  const key = ready ? JSON.stringify(args) : null;
  const [clip, setClip] = useState<Clip | null>(null);
  useEffect(() => {
    setClip(null);
    if (key === null) return;
    let gone = false;
    screensApi.action(plugin, block.clip.action, JSON.parse(key) as Record<string, unknown>).then(
      (a) => !gone && setClip(clipOf(a.result)),
      (e: unknown) => {
        if (gone) return;
        setClip(null);
        onError(e);
      }
    );
    return () => {
      gone = true;
    };
  }, [plugin, block.clip.action, key]);
  return (
    <div data-block={block.id} className="mkt-pscreen-clip">
      <ClipPlayer
        clip={clip}
        controls={controls}
        rates={block.rates}
        loop={block.loop === true}
        nudgeMs={block.nudge_ms ?? 0}
        autoplay={block.autoplay === true}
      />
    </div>
  );
}
