// Story 62.04: the screens this person may open: none in a player, signed out or without
// plugin screens; the list once per sign-in, language and rights; paths matched and filled.
import { act, renderHook, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { CapabilitiesClient, CapabilitiesProvider } from "../../lib/capabilities";
import { I18nProvider } from "../../lib/i18n";
import { TestAuth, memberUser } from "../../test/pageHarness";
import { ENTRY } from "../../test/fixtures/pluginScreen";
import { pluginsApi } from "../../lib/pluginsApi";
import {
  navEntries,
  pathOf,
  resetScreens,
  screenAt,
  screenForPattern,
  usePluginScreens,
  withQuery,
} from "./screens";
import type { ScreenEntry } from "./types";

const studio: ScreenEntry = {
  ...ENTRY,
  id: "studio",
  path: "/review/studio/:videoId",
  nav: undefined,
};
const off: ScreenEntry = {
  ...ENTRY,
  id: "rules",
  path: "/review/rules",
  state: "off",
  nav: { ...ENTRY.nav!, order: 1 },
};
const tv: ScreenEntry = { ...ENTRY, id: "tv", path: "/tv-only", apps: ["tv"] };

afterEach(() => {
  vi.useRealTimers();
  vi.restoreAllMocks();
  resetScreens();
});

describe("matching paths", () => {
  const all = [ENTRY, studio, off, tv];
  it("finds a screen by its pattern and by a location", () => {
    expect(screenForPattern(all, "/review")).toBe(ENTRY);
    expect(screenForPattern(all, "/tv-only")).toBeNull();
    expect(screenForPattern(null, "/review")).toBeNull();
    expect(screenAt(all, "/review/studio/v-1")).toEqual({
      entry: studio,
      params: { videoId: "v-1" },
    });
    expect(screenAt(all, "/nowhere")).toBeNull();
    expect(screenAt(all, "/tv-only")).toBeNull();
  });
  it("fills a path's parameters, stopping at a missing one", () => {
    expect(pathOf(studio, { videoId: "a b" })).toBe("/review/studio/a%20b");
    expect(pathOf(studio, {})).toBe("/review/studio");
  });
  it("adds the values that are not path parameters as the next screen's filters", () => {
    // story 62.09: a run's "Show lines" opens Find Similar on its words and library
    expect(
      withQuery(studio, "/review/studio/v1", { videoId: "v1", q: "البخاري", library: "L", n: 2 })
    ).toBe("/review/studio/v1?q=%D8%A7%D9%84%D8%A8%D8%AE%D8%A7%D8%B1%D9%8A&library=L&n=2");
    expect(withQuery(studio, "/review/studio", { q: "", x: null, y: { a: 1 } })).toBe(
      "/review/studio"
    );
  });
  it("lists a section's entries on the web, on, in order", () => {
    expect(navEntries(all, "manage")).toEqual([ENTRY]);
    expect(navEntries(all, "settings")).toEqual([]);
  });
});

function wrap(screens: "on" | "off") {
  const client = new CapabilitiesClient(
    async () => ({ status: "ok", body: { features: {}, plugin_screens: screens }, etag: null }),
    () => Date.now(),
    true
  );
  return ({ children }: { children: ReactNode }) => (
    <I18nProvider>
      <TestAuth user={memberUser}>
        <CapabilitiesProvider client={client}>{children}</CapabilitiesProvider>
      </TestAuth>
    </I18nProvider>
  );
}

describe("usePluginScreens", () => {
  it("reads the list once when the home has plugin screens on", async () => {
    const f = vi.spyOn(globalThis, "fetch").mockImplementation(
      async () =>
        new Response(JSON.stringify({ screens: [ENTRY] }), {
          headers: { "Content-Type": "application/json" },
        })
    );
    const a = renderHook(() => usePluginScreens(), { wrapper: wrap("on") });
    await waitFor(() => expect(a.result.current).toEqual([ENTRY]));
    renderHook(() => usePluginScreens(), { wrapper: wrap("on") });
    await act(async () => {});
    expect(f.mock.calls.filter((c) => String(c[0]).includes("/api/plugin-screens"))).toHaveLength(
      1
    );
  });
  /** A home whose list is `now.screens` and whose capabilities have the ETag `now.etag`. */
  function home() {
    const now = { screens: [ENTRY] as ScreenEntry[], etag: "c-1", ok: true, down: false, reads: 0 };
    vi.spyOn(globalThis, "fetch").mockImplementation(async (url) => {
      const list = String(url).includes("/api/plugin-screens");
      if (list) now.reads++;
      if (list && now.down) return new Response("{}", { status: 500 });
      return list
        ? new Response(JSON.stringify({ screens: now.screens }), {
            headers: { "Content-Type": "application/json" },
          })
        : new Response("{}", {
            status: now.ok ? 200 : 500,
            headers: { "Content-Type": "application/json" },
          });
    });
    const client = new CapabilitiesClient(
      async () => ({
        status: "ok",
        body: { features: {}, plugin_screens: "on", etag: now.etag },
        etag: null,
      }),
      () => Date.now(),
      true
    );
    const wrapper = ({ children }: { children: ReactNode }) => (
      <I18nProvider>
        <TestAuth user={memberUser}>
          <CapabilitiesProvider client={client}>{children}</CapabilitiesProvider>
        </TestAuth>
      </I18nProvider>
    );
    return { now, client, wrapper };
  }

  it.each([
    ["switched off", () => pluginsApi.disable(ENTRY.plugin)],
    ["stopped", () => pluginsApi.stop(ENTRY.plugin)],
    ["removed", () => pluginsApi.remove(ENTRY.plugin)],
  ])("a plugin %s here leaves the list at once", async (_what, call) => {
    const { now, wrapper } = home();
    const a = renderHook(() => usePluginScreens(), { wrapper });
    await waitFor(() => expect(a.result.current).toEqual([ENTRY]));
    now.screens = [];
    await act(async () => void (await call()));
    await waitFor(() => expect(a.result.current).toEqual([]));
  });

  it.each([
    ["switched on", () => pluginsApi.enable(ENTRY.plugin)],
    ["installed", () => pluginsApi.installMaktaba(ENTRY.plugin, true)],
  ])("a plugin %s here joins it at once", async (_what, call) => {
    const { now, wrapper } = home();
    now.screens = [];
    const a = renderHook(() => usePluginScreens(), { wrapper });
    await waitFor(() => expect(a.result.current).toEqual([]));
    now.screens = [ENTRY];
    await act(async () => void (await call()));
    await waitFor(() => expect(a.result.current).toEqual([ENTRY]));
  });

  it("a call that failed may have changed it: the list is read again", async () => {
    const { now, wrapper } = home();
    const a = renderHook(() => usePluginScreens(), { wrapper });
    await waitFor(() => expect(a.result.current).toEqual([ENTRY]));
    now.screens = [];
    now.ok = false;
    await act(async () => void (await pluginsApi.disable(ENTRY.plugin).catch(() => null)));
    await waitFor(() => expect(a.result.current).toEqual([]));
  });

  it("a change made elsewhere arrives with the capabilities' new ETag", async () => {
    const { now, client, wrapper } = home();
    const a = renderHook(() => usePluginScreens(), { wrapper });
    await waitFor(() => expect(a.result.current).toEqual([ENTRY]));
    now.screens = [];
    now.etag = "c-2";
    await act(() => client.changed("c-2")); // what `capabilities_changed` calls
    await waitFor(() => expect(a.result.current).toEqual([]));
  });

  it("a refresh that failed is tried again, and stops once it has the list", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const { now, client, wrapper } = home();
    const a = renderHook(() => usePluginScreens(), { wrapper });
    await waitFor(() => expect(a.result.current).toEqual([ENTRY]));
    now.screens = [];
    now.etag = "c-2";
    now.down = true;
    await act(() => client.changed("c-2"));
    await waitFor(() => expect(now.reads).toBe(2));
    expect(a.result.current).toEqual([ENTRY]);
    now.down = false;
    await act(() => vi.advanceTimersByTimeAsync(2_500));
    expect(a.result.current).toEqual([]);
    await act(() => vi.advanceTimersByTimeAsync(3_600_000));
    expect(now.reads).toBe(3);
  });

  it("a home that stays away is asked less and less, and not once no page shows the list", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const { now, wrapper } = home();
    const a = renderHook(() => usePluginScreens(), { wrapper });
    await waitFor(() => expect(a.result.current).toEqual([ENTRY]));
    now.down = true;
    now.reads = 0;
    await act(async () => void (await pluginsApi.disable(ENTRY.plugin)));
    await act(() => vi.advanceTimersByTimeAsync(60_000));
    // at 0, 2, 6, 14 and 30 s
    expect(now.reads).toBe(5);
    await act(() => vi.advanceTimersByTimeAsync(3_600_000));
    // then every 5 minutes at most
    expect(now.reads).toBeGreaterThan(12);
    expect(now.reads).toBeLessThanOrEqual(5 + 15);
    a.unmount();
    const asked = now.reads;
    await vi.advanceTimersByTimeAsync(3_600_000);
    expect(now.reads).toBe(asked);
  });

  it("is none when the home has them off", async () => {
    vi.spyOn(globalThis, "fetch").mockImplementation(
      async () => new Response("{}", { status: 500 })
    );
    const a = renderHook(() => usePluginScreens(), { wrapper: wrap("off") });
    await waitFor(() => expect(a.result.current).toEqual([]));
  });
  it("is none when signed out", () => {
    const a = renderHook(() => usePluginScreens(), {
      wrapper: ({ children }) => (
        <I18nProvider>
          <TestAuth user={null}>{children}</TestAuth>
        </I18nProvider>
      ),
    });
    expect(a.result.current).toEqual([]);
  });
});
