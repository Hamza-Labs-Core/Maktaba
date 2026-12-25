// Story 62.04: where screens open: a replaced core path shows the plugin's screen while it
// is on, else the core page; an unknown path is a screen, "{name} is off." for an admin, or
// the 404.
import { act, render, screen } from "@testing-library/react";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { ToastProvider } from "@ds/components/Toast/Toast";
import { I18nProvider } from "../../lib/i18n";
import { TestAuth, adminUser, memberUser } from "../../test/pageHarness";
import { ENTRY, fakeHome } from "../../test/fixtures/pluginScreen";
import type { ScreenEntry } from "./types";

const entries = vi.hoisted(() => ({ value: null as ScreenEntry[] | null }));
vi.mock("./screens", async (orig) => ({
  ...(await orig<typeof import("./screens")>()),
  usePluginScreens: () => entries.value,
}));

import { PATIENCE_MS, PluginScreenOrNotFound, ScreenOrCore } from "./PluginScreenRoute";

const extra: ScreenEntry = { ...ENTRY, id: "rules", path: "/review/rules", nav: undefined };

function show(path: string, user = memberUser) {
  vi.spyOn(globalThis, "fetch").mockImplementation(fakeHome().fetchMock);
  return render(
    <I18nProvider>
      <ToastProvider>
        <TestAuth user={user}>
          <MemoryRouter initialEntries={[path]}>
            <Routes>
              <Route
                path="/review"
                element={
                  <ScreenOrCore path="/review">
                    <p>core review</p>
                  </ScreenOrCore>
                }
              />
              <Route path="*" element={<PluginScreenOrNotFound />} />
            </Routes>
          </MemoryRouter>
        </TestAuth>
      </ToastProvider>
    </I18nProvider>
  );
}

beforeEach(() => {
  entries.value = null;
});
afterEach(() => {
  vi.restoreAllMocks();
  vi.useRealTimers();
});

describe("ScreenOrCore", () => {
  it("shows the core page while there is no screen at the path", () => {
    entries.value = [];
    show("/review");
    expect(screen.getByText("core review")).toBeTruthy();
  });
  it("shows the core page when the plugin is off", () => {
    entries.value = [{ ...ENTRY, state: "off" }];
    show("/review");
    expect(screen.getByText("core review")).toBeTruthy();
  });
  it("shows the plugin's screen when it is on", async () => {
    entries.value = [ENTRY];
    show("/review");
    expect(await screen.findByRole("heading", { name: "Review queue" })).toBeTruthy();
    expect(screen.queryByText("core review")).toBeNull();
  });
});

describe("PluginScreenOrNotFound", () => {
  it("opens a plugin's own path", async () => {
    entries.value = [extra];
    show("/review/rules");
    expect(await screen.findByRole("heading", { name: "Review queue" })).toBeTruthy();
  });
  it("is the 404 for an unknown path once the list is in, or after a moment", () => {
    vi.useFakeTimers();
    show("/nowhere");
    expect(screen.getByRole("status")).toBeTruthy();
    act(() => {
      vi.advanceTimersByTime(PATIENCE_MS + 10);
    });
    expect(screen.queryByRole("status")).toBeNull();
  });
  it("says an off plugin's screen is off to an admin, the 404 to anyone else", () => {
    entries.value = [{ ...extra, state: "off" }];
    show("/review/rules", adminUser);
    expect(screen.getByTestId("screen-off")).toBeTruthy();
  });
  it("is the 404 for a reviewer at an off plugin's path", () => {
    entries.value = [{ ...extra, state: "off" }];
    show("/review/rules", memberUser);
    expect(screen.queryByTestId("screen-off")).toBeNull();
  });
});

// Story 62.11: the hand-written review pages are retired; each old path is ScreenOrCore over
// PluginScreenOrNotFound (serverRoutes.tsx), so an old bookmark opens the screen while the
// plugin is on, says "Review & correct is off." with its data page to an admin while it is
// off or removed, and is the 404 to anyone else.
function showRetired(path: string, user = memberUser) {
  vi.spyOn(globalThis, "fetch").mockImplementation(fakeHome().fetchMock);
  return render(
    <I18nProvider>
      <ToastProvider>
        <TestAuth user={user}>
          <MemoryRouter initialEntries={[path]}>
            <Routes>
              <Route
                path="/review"
                element={
                  <ScreenOrCore path="/review">
                    <PluginScreenOrNotFound />
                  </ScreenOrCore>
                }
              />
            </Routes>
          </MemoryRouter>
        </TestAuth>
      </ToastProvider>
    </I18nProvider>
  );
}

describe("a retired review page (story 62.11)", () => {
  it("opens the plugin's screen while it is on", async () => {
    entries.value = [ENTRY];
    showRetired("/review");
    expect(await screen.findByRole("heading", { name: "Review queue" })).toBeTruthy();
  });
  it("tells an admin the plugin is off, and where its kept data is", () => {
    entries.value = [{ ...ENTRY, state: "off" }];
    showRetired("/review", adminUser);
    const off = screen.getByTestId("screen-off");
    expect(off.textContent?.replace(/[⁨⁩]/g, "")).toContain("Review & correct is off.");
    const data = screen.getByRole("link", { name: /data is kept/ });
    expect(data.getAttribute("href")).toBe("/settings/plugins/tv.maktaba.review/data");
  });
  it("is the 404 to anyone else", () => {
    entries.value = [{ ...ENTRY, state: "off" }];
    showRetired("/review", memberUser);
    expect(screen.queryByTestId("screen-off")).toBeNull();
    expect(screen.queryByRole("heading", { name: "Review queue" })).toBeNull();
  });
});
