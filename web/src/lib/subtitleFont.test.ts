import { afterEach, describe, expect, it, vi } from "vitest";
import {
  resetBridgeForTest,
  setLauncherHelloForTest,
  type LauncherHello,
} from "../bigscreen/input/bridge";
import { canDrawMarks, markedTrack, marksAllowed } from "./subtitleFont";

describe("in a TV launcher", () => {
  const launcher = (messages: string[]) => {
    Object.defineProperty(window, "parent", { value: {}, configurable: true });
    setLauncherHelloForTest({ messages } as LauncherHello, "null");
  };
  afterEach(() => {
    Object.defineProperty(window, "parent", { value: window, configurable: true });
    resetBridgeForTest();
    vi.unstubAllGlobals();
  });

  it("follows what the launcher takes, in direct play too, and the home's word", () => {
    // the TV's browser could style the cues; the launcher draws them
    vi.stubGlobal("CSS", { supports: () => true });
    launcher(["play", "subtitle"]);
    expect(canDrawMarks()).toBe(false);
    expect(marksAllowed({ mode: "transcode", quran_marked: true })).toBe(false);
    launcher(["play", "subtitle", "subtitleFont"]);
    expect(canDrawMarks()).toBe(true);
    expect(marksAllowed({ mode: "direct", quran_marked: true })).toBe(true);
    expect(marksAllowed({ mode: "transcode", quran_marked: false })).toBe(false);
    expect(marksAllowed({ mode: "transcode" })).toBe(false);
  });

  it("is the browser's to draw outside one", () => {
    vi.stubGlobal("CSS", { supports: () => true });
    expect(canDrawMarks()).toBe(true);
    expect(marksAllowed({ mode: "transcode", quran_marked: true })).toBe(true);
    expect(marksAllowed({ mode: "direct", quran_marked: true })).toBe(false);
  });
});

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
