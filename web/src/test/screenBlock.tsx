// Renders one plugin-screen block the way PluginScreen does (Epic 62 story 62.04): inside
// the app's words in English or Arabic and a screen scope the test chooses. Test code only.
import type { ReactElement } from "react";
import { render } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { vi } from "vitest";
import { I18nProvider } from "../lib/i18n";
import { EMPTY_SCOPE, ScreenProvider, type ScreenScope } from "../components/PluginScreen/context";

export function scopeOf(over: Partial<ScreenScope> = {}): ScreenScope {
  const words = over.word;
  return {
    ...EMPTY_SCOPE,
    plugin: "tv.maktaba.review",
    run: vi.fn(),
    playClip: vi.fn(),
    ...over,
    word: words ?? ((k) => k),
    wordOr: over.wordOr ?? ((k, f) => (words ? words(k) : f)),
  };
}

export function renderBlock(
  ui: ReactElement,
  { lang = "en", scope = scopeOf() }: { lang?: "en" | "ar"; scope?: ScreenScope } = {}
) {
  localStorage.setItem("mkt:locale", lang);
  return render(
    <I18nProvider>
      <MemoryRouter>
        <ScreenProvider scope={scope}>
          <main dir={lang === "ar" ? "rtl" : "ltr"}>{ui}</main>
        </ScreenProvider>
      </MemoryRouter>
    </I18nProvider>
  );
}
