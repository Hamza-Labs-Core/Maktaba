// Story 62.04: the pickers' options: libraries read once, languages by name, scopes in words.
import { renderHook, waitFor } from "@testing-library/react";
import { resetLibraryOptions, useLibraryOptions, useOptions, LANGUAGES } from "./pickers";
import { I18nProvider } from "../../../lib/i18n";
import { ScreenProvider } from "../context";
import { afterEach, describe, expect, it, vi } from "vitest";
import { scopeOf } from "../../../test/screenBlock";

afterEach(() => {
  vi.restoreAllMocks();
  localStorage.clear();
});

describe("pickers", () => {
  it("reads the libraries once", async () => {
    resetLibraryOptions();
    const fetchSpy = vi.spyOn(globalThis, "fetch").mockImplementation(
      async () =>
        new Response(JSON.stringify({ items: [{ id: "lib-1", name: "مكتبة", video_count: 1 }] }), {
          headers: { "Content-Type": "application/json" },
        })
    );
    const a = renderHook(() => useLibraryOptions(true));
    await waitFor(() => expect(a.result.current).toEqual([{ id: "lib-1", name: "مكتبة" }]));
    const b = renderHook(() => useLibraryOptions(true));
    await waitFor(() => expect(b.result.current).toHaveLength(1));
    expect(fetchSpy).toHaveBeenCalledTimes(1);
    resetLibraryOptions();
  });
  it("names the transcript languages and the scopes in the person's language", () => {
    localStorage.setItem("mkt:locale", "ar");
    const wrapper = ({ children }: { children: React.ReactNode }) => (
      <I18nProvider>
        <ScreenProvider scope={scopeOf()}>{children}</ScreenProvider>
      </I18nProvider>
    );
    const langs = renderHook(
      () => useOptions({ key: "l", kind: "language-picker", label: "l" }, "—"),
      { wrapper }
    );
    expect(langs.result.current[0]).toEqual(["", "—"]);
    expect(langs.result.current.map(([v]) => v).slice(1)).toEqual([...LANGUAGES]);
    expect(langs.result.current[1]![1]).toMatch(/[\u0600-\u06FF]/);
    const scopes = renderHook(
      () => useOptions({ key: "s", kind: "scope-picker", label: "s" }, "—"),
      { wrapper }
    );
    expect(scopes.result.current[0]![0]).toBe("library");
  });
});
