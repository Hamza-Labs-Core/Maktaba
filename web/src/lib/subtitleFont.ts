// The subtitle font this browser draws Arabic subtitles in (localStorage; a blocked storage
// keeps the usual one). "marks" is Maktaba Tashkeel, which adds the vowel marks by itself. It
// guesses them, so it is off until a person picks it, and the Quran's cues keep the usual font
// (styles/app.css). It is used only when they can: the home sets them apart (the session's
// quran_marked), and the browser styles them apart (Firefox has no ::cue(.class)).
import { useCallback, useState } from "react";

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

/** The <video>'s classes: with the font of the marks when it was picked and the Quran can be left out. */
export function subtitleClass(font: SubtitleFont, quranMarked: boolean | undefined): string {
  return font === "marks" && quranMarked === true && stylesCueClasses()
    ? "mkt-player__video mkt-player__video--marks"
    : "mkt-player__video";
}
