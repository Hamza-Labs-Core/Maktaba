// Story 62.04: the screens this person may open: none in a player, signed out or without
// plugin screens; the list once per sign-in, language and rights; paths matched and filled.
import { act, renderHook, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { CapabilitiesClient, CapabilitiesProvider } from "../../lib/capabilities";
import { I18nProvider } from "../../lib/i18n";
import { TestAuth, memberUser } from "../../test/pageHarness";
import { ENTRY } from "../../test/fixtures/pluginScreen";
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
