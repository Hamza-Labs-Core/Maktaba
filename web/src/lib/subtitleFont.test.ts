import { describe, expect, it } from "vitest";
import { markedTrack } from "./subtitleFont";

describe("markedTrack", () => {
  it.each([
    ["/s/a/subs/sidecar/ar.vtt", "/s/a/subs/sidecar/ar.vtt?quran=1"],
    ["/s/ar.vtt?sig=a.b_c-d&quran=0", "/s/ar.vtt?sig=a.b_c-d&quran=1"],
    ["/s/ar.vtt#one", "/s/ar.vtt?quran=1#one"],
    ["https://home/s/ar.vtt?sig=token#one", "https://home/s/ar.vtt?sig=token&quran=1#one"],
  ])("%s asks for the marks", (url, want) => {
    expect(markedTrack(url)).toBe(want);
  });
});
