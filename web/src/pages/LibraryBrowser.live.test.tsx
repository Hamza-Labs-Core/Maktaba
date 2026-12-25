// A library's pages follow the library by themselves (lib/libraryChanges):
// new videos show without a reload, never while the viewer is down the list or
// selecting, and a failed read leaves what is shown.
import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { act, fireEvent, screen } from "@testing-library/react";
import { renderPage, memberUser } from "../test/pageHarness";

const { get, feed } = vi.hoisted(() => {
  const subs = new Map<string, Set<{ fn: (e: unknown) => void; back?: () => void }>>();
  return {
    get: vi.fn(),
    feed: {
      subs,
      subscribe: (ch: string, fn: (e: unknown) => void, back?: () => void) => {
        const one = { fn, back };
        if (!subs.has(ch)) subs.set(ch, new Set());
        subs.get(ch)!.add(one);
        return () => void subs.get(ch)!.delete(one);
      },
      count: (ch: string) => subs.get(ch)?.size ?? 0,
    },
  };
});
vi.mock("../lib/api", async () => {
  const actual = await vi.importActual<typeof import("../lib/api")>("../lib/api");
  return { ...actual, api: { ...actual.api, get } };
});
vi.mock("../lib/ws", () => ({ subscribe: feed.subscribe }));

import { ToastProvider } from "@ds/components/Toast/Toast";
import { REFRESH_EVERY_MS } from "../lib/libraryChanges";
import { LibraryBrowser } from "./LibraryBrowser";
import { LibraryPage } from "./Library/LibraryPage";

const LIB = "11111111-1111-4111-8111-111111111111";
const CH = `library/${LIB}`;
const video = (id: string) => ({ id, title: `Video ${id}`, filename: `${id}.mp4`, state: "ready" });

let list: () => Promise<unknown>;
let hub: () => Promise<unknown>;
const shows = (...ids: string[]) => {
  list = () => Promise.resolve({ items: ids.map(video), next: null });
};
const reads = (prefix: string) =>
  get.mock.calls.filter((c) => (c[0] as string).startsWith(prefix)).length;

const settle = (ms = 0) => act(() => vi.advanceTimersByTimeAsync(ms));
const emit = async (type = "library.changed") => {
  act(() => [...(feed.subs.get(CH) ?? [])].forEach((s) => s.fn({ type, at: "" })));
  await settle();
};
const scrollTo = async (y: number) => {
  Object.defineProperty(window, "scrollY", { configurable: true, value: y });
  fireEvent.scroll(document);
  await settle();
};
const hide = async (hidden: boolean) => {
  Object.defineProperty(document, "hidden", { configurable: true, value: hidden });
  fireEvent(document, new Event("visibilitychange"));
  await settle();
};

async function renderGrid() {
  const page = renderPage(
    <ToastProvider>
      <LibraryBrowser />
    </ToastProvider>,
    { path: `/library/${LIB}`, route: "/library/:libraryId", user: memberUser }
  );
  await settle();
  return page;
}

describe("a library's page follows its library", () => {
  beforeEach(() => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    feed.subs.clear();
    get.mockReset();
    shows("v1");
    hub = () => Promise.reject(new Error("no hub"));
    get.mockImplementation((url: string) => {
      if (url.startsWith("/api/videos?")) return list();
      if (url === `/api/libraries/${LIB}/hub`) return hub();
      return Promise.reject(new Error(`unmocked GET ${url}`));
    });
  });
  afterEach(() => {
    vi.useRealTimers();
    Object.defineProperty(window, "scrollY", { configurable: true, value: 0 });
    delete (document as unknown as Record<string, unknown>).hidden;
  });

  it("shows a new video, and reads at most once per REFRESH_EVERY_MS", async () => {
    await renderGrid();
    expect(screen.getByText("Video v1")).toBeInTheDocument();
    shows("v2", "v1");
    await emit("something.else");
    expect(reads("/api/videos?")).toBe(1);
    await emit();
    expect(screen.getByText("Video v2")).toBeInTheDocument();
    shows("v3", "v2", "v1");
    await emit();
    await emit();
    expect(reads("/api/videos?")).toBe(2);
    await settle(REFRESH_EVERY_MS);
    expect(screen.getByText("Video v3")).toBeInTheDocument();
    expect(reads("/api/videos?")).toBe(3);
    await settle(3 * REFRESH_EVERY_MS);
    expect(reads("/api/videos?")).toBe(3);
  });

  it("waits while the viewer is down the list, until back at the top", async () => {
    await renderGrid();
    shows("v2", "v1");
    await scrollTo(900);
    await emit();
    await settle(2 * REFRESH_EVERY_MS);
    expect(reads("/api/videos?")).toBe(1);
    await scrollTo(0);
    expect(screen.getByText("Video v2")).toBeInTheDocument();
  });

  it("an answer that comes once the viewer went down waits too", async () => {
    await renderGrid();
    let answer: (v: unknown) => void = () => {};
    list = () => new Promise((resolve) => (answer = resolve));
    await emit();
    await scrollTo(900);
    await act(async () => answer({ items: [video("v2"), video("v1")], next: null }));
    expect(screen.queryByText("Video v2")).toBeNull();
    shows("v2", "v1");
    await scrollTo(0);
    await settle(REFRESH_EVERY_MS);
    expect(screen.getByText("Video v2")).toBeInTheDocument();
  });

  it("waits while cards are selected, and keeps the selection", async () => {
    await renderGrid();
    shows("v2", "v1");
    fireEvent.click(screen.getByRole("button", { name: "Select" }));
    fireEvent.click(screen.getByRole("checkbox", { name: "Select Video v1" }));
    await emit();
    expect(reads("/api/videos?")).toBe(1);
    expect(screen.getByRole("checkbox", { name: "Select Video v1" })).toBeChecked();
    fireEvent.click(screen.getByRole("button", { name: "Done" }));
    await settle();
    expect(screen.getByText("Video v2")).toBeInTheDocument();
  });

  it("a failed read leaves the list as it is", async () => {
    await renderGrid();
    list = () => Promise.reject(new Error("down"));
    await emit();
    expect(reads("/api/videos?")).toBe(2);
    expect(screen.getByText("Video v1")).toBeInTheDocument();
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it("holds the feed only in a visible tab, and reads again on return or when it is back", async () => {
    const page = await renderGrid();
    expect(feed.count(CH)).toBe(1);
    await hide(true);
    expect(feed.count(CH)).toBe(0);
    shows("v2", "v1");
    await hide(false);
    expect(feed.count(CH)).toBe(1);
    expect(screen.getByText("Video v2")).toBeInTheDocument();
    shows("v3");
    await settle(REFRESH_EVERY_MS);
    act(() => [...feed.subs.get(CH)!].forEach((s) => s.back?.()));
    await settle();
    expect(screen.getByText("Video v3")).toBeInTheDocument();
    page.unmount();
    expect(feed.count(CH)).toBe(0);
  });

  it("a read begun before the change and answered after it does not bring the old list back", async () => {
    const page = await renderGrid();
    page.unmount();
    // back on the list: kept, and read again (the answer is slow)
    let old: (v: unknown) => void = () => {};
    list = () => new Promise((resolve) => (old = resolve));
    await renderGrid();
    expect(screen.getByText("Video v1")).toBeInTheDocument();
    shows("v2", "v1");
    await emit();
    expect(screen.getByText("Video v2")).toBeInTheDocument();
    await act(async () => old({ items: [video("v1")], next: null }));
    expect(screen.getByText("Video v2")).toBeInTheDocument();
  });

  it("the library's own page follows it: the count and the rows", async () => {
    const rows = {
      continue_watching: [],
      on_deck: [],
      recently_watched: [],
      most_watched: [],
      series: [],
      years: [],
    };
    const answer = (...ids: string[]) => ({
      library: { id: LIB, name: "Lib", videos: ids.length },
      rows: { ...rows, recently_added: ids.map(video) },
    });
    hub = () => Promise.resolve(answer("v1"));
    renderPage(
      <ToastProvider>
        <LibraryPage />
      </ToastProvider>,
      { path: `/library/${LIB}`, route: "/library/:libraryId", user: memberUser }
    );
    await settle();
    expect(screen.getByText("Video v1")).toBeInTheDocument();
    hub = () => Promise.resolve(answer("v2", "v1"));
    await emit();
    expect(screen.getByText("Video v2")).toBeInTheDocument();
    hub = () => Promise.reject(new Error("down"));
    await settle(REFRESH_EVERY_MS);
    await emit();
    expect(screen.getByText("Video v2")).toBeInTheDocument();
  });
});
