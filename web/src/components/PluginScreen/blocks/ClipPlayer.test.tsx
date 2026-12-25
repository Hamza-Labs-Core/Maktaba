// Story 62.04 (moved from pages/review with the clip_player block): the rates a screen
// names, loop, and the nudges, a group that runs left to right in Arabic too.
import { fireEvent, render, screen } from "@testing-library/react";
import { createRef, type MutableRefObject } from "react";
import { afterEach, describe, expect, it } from "vitest";
import { I18nProvider } from "../../../lib/i18n";
import { ClipPlayer, type ClipControls } from "./ClipPlayer";

const clip = { url: "/stream/c", start: 1, end: 3, expires_at: "" };

function show(props: Partial<Parameters<typeof ClipPlayer>[0]> = {}, lang: "en" | "ar" = "en") {
  localStorage.setItem("mkt:locale", lang);
  const controls = createRef<ClipControls>() as MutableRefObject<ClipControls | null>;
  const view = render(
    <I18nProvider>
      <ClipPlayer clip={clip} controls={controls} autoplay={false} {...props} />
    </I18nProvider>
  );
  return { ...view, controls };
}

afterEach(() => localStorage.clear());

describe("ClipPlayer", () => {
  it("offers the queue's 1× and 0.75× by default", () => {
    show();
    expect(screen.getAllByRole("button")).toHaveLength(3);
    expect(screen.queryByRole("group")).toBeNull();
  });
  it("offers a screen's rates, loop and nudges, the nudges left to right in Arabic", () => {
    const { controls, container } = show(
      { rates: [0.75, 1, 1.25], loop: true, nudgeMs: 500 },
      "ar"
    );
    const group = screen.getByRole("group");
    expect(group.getAttribute("dir")).toBe("ltr");
    const audio = container.querySelector("audio")!;
    audio.currentTime = 2;
    fireEvent.click(group.querySelectorAll("button")[1]!);
    expect(audio.currentTime).toBeCloseTo(2.5);
    controls.current!.nudge!(-5);
    expect(audio.currentTime).toBe(0);
    const loop = container.querySelector("button[aria-pressed]")!;
    expect(loop.getAttribute("aria-pressed")).toBe("false");
    fireEvent.click(loop);
    expect(container.querySelector("button[aria-pressed]")!.getAttribute("aria-pressed")).toBe(
      "true"
    );
  });
  it("says when there is no clip", () => {
    show({ clip: null });
    expect(screen.queryByRole("button")).toBeNull();
  });
});
