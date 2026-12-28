// The subtitle font this browser draws Arabic subtitles in (localStorage; a blocked storage
// keeps the usual one). "marks" is Maktaba Tashkeel, which adds the vowel marks by itself. It
// guesses them, so it is off until a person picks it, and the Quran's cues keep the usual font
// (styles/app.css). It is used only when they can: the home sets them apart (the session's
// quran_marked), and the browser styles them apart (Firefox has no ::cue(.class)), or a Samsung
// or LG launcher draws them and knows how.
import { useCallback, useState } from "react";
import { inLauncher, launcherTakes } from "../bigscreen/input/bridge";

export const SUBTITLE_FONTS = ["standard", "marks"] as const;
export type SubtitleFont = (typeof SUBTITLE_FONTS)[number];
const KEY = "mkt:subtitle-font";

export function readSubtitleFont(): SubtitleFont {
  try {
    return localStorage.getItem(KEY) === "marks" ? "marks" : "standard";
  } catch {
    return "standard";
  }
}

export function useSubtitleFont() {
  const [font, setFont] = useState<SubtitleFont>(readSubtitleFont);
  const change = useCallback((next: SubtitleFont) => {
    setFont(next);
    try {
      localStorage.setItem(KEY, next);
    } catch {
      /* ignored: it lasts as long as the page */
    }
  }, []);
  return [font, change] as const;
}

/** Whether this browser can give the cues of one class a font of their own. */
export function stylesCueClasses(): boolean {
  try {
    return CSS.supports("selector(::cue(.quran))");
  } catch {
    return false;
  }
}

/**
 * Whether the Quran's cues can be left out in this session: its streaming service marks them,
 * and this browser styles them apart. A file played directly may carry subtitles of its own,
 * which nobody marked (Safari shows them).
 */
export function marksAllowed(session: { mode: string; quran_marked?: boolean }): boolean {
  if (session.quran_marked !== true) return false;
  // a TV launcher draws only the files asked for with their marks, in direct play too
  if (launcherDraws()) return launcherTakes("subtitleFont");
  return session.mode !== "direct" && stylesCueClasses();
}

/** Whether the Samsung or LG launcher plays the video and draws its subtitles. */
function launcherDraws(): boolean {
  return inLauncher() && launcherTakes("play");
}

/** Whether subtitles can be drawn in the font of the marks here, in some session. */
export function canDrawMarks(): boolean {
  return launcherDraws() ? launcherTakes("subtitleFont") : stylesCueClasses();
}

/** A subtitle file's address, asking for the Quran's cues to be marked. */
export function markedTrack(url: string): string {
  const [rest, fragment] = url.split(/#(.*)/s) as [string, string?];
  const [path, query] = rest.split(/\?(.*)/s) as [string, string?];
  const params = new URLSearchParams(query);
  params.set("quran", "1");
  return `${path}?${params}${fragment === undefined ? "" : `#${fragment}`}`;
}

/** The <video>'s class while the font of the marks is picked and allowed. */
export const MARKS_CLASS = "mkt-player__video--marks";

/** The <video>'s classes: with the font of the marks when it was picked and is allowed. */
export function subtitleClass(font: SubtitleFont, allowed: boolean): string {
  return font === "marks" && allowed ? `mkt-player__video ${MARKS_CLASS}` : "mkt-player__video";
}
