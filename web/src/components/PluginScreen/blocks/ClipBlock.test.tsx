// Story 62.04: the clip_player block asks the plugin for the clip once an item is selected,
// and plays a path on this home only.
import { screen, waitFor } from "@testing-library/react";
import { createRef, type MutableRefObject } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { renderBlock, scopeOf } from "../../../test/screenBlock";
import { EVERY_BLOCK, fakeHome, Refusal } from "../../../test/fixtures/pluginScreen";
import type { ClipPlayerBlock } from "../types";
import { ClipBlock, clipOf } from "./ClipBlock";
import type { ClipControls } from "./ClipPlayer";

const block = EVERY_BLOCK.blocks.find((b) => b.id === "clip") as ClipPlayerBlock;
const controls = () => createRef<ClipControls>() as MutableRefObject<ClipControls | null>;

afterEach(() => {
  vi.restoreAllMocks();
  localStorage.clear();
});

describe("clipOf", () => {
  it("takes a path on this home only", () => {
    expect(clipOf({ url: "/stream/c", start: 1, end: 2 })).toMatchObject({
      url: "/stream/c",
      start: 1,
      end: 2,
    });
    expect(clipOf({ url: "//evil.example/c" })).toBeNull();
    expect(clipOf({ url: "https://evil.example/c" })).toBeNull();
    expect(clipOf("x")).toBeNull();
  });
});

describe("ClipBlock", () => {
  it("waits for a selection, then reads the clip", async () => {
    const home = fakeHome();
    vi.spyOn(globalThis, "fetch").mockImplementation(home.fetchMock);
    const { container, unmount } = renderBlock(
      <ClipBlock block={block} controls={controls()} onError={() => {}} />
    );
    expect(home.actions()).toHaveLength(0);
    unmount();
    renderBlock(<ClipBlock block={block} controls={controls()} onError={() => {}} />, {
      scope: scopeOf({ bind: { sel: { q: { id: "f1" } } } }),
    });
    await waitFor(() =>
      expect(document.querySelector("audio")?.getAttribute("src")).toBe("/stream/clip?flag=f1")
    );
    expect(home.actions()[0]).toEqual({ name: "flags.clip", args: { flag: "f1" } });
    expect(container).toBeTruthy();
  });
  it("hands a refusal to the screen", async () => {
    const onError = vi.fn();
    vi.spyOn(globalThis, "fetch").mockImplementation(
      fakeHome({
        action: () => {
          throw new Refusal(409, "plugin_off");
        },
      }).fetchMock
    );
    renderBlock(<ClipBlock block={block} controls={controls()} onError={onError} />, {
      scope: scopeOf({ bind: { sel: { q: { id: "f1" } } } }),
    });
    await waitFor(() => expect(onError).toHaveBeenCalled());
    expect(screen.queryByRole("button")).toBeNull();
  });
});
