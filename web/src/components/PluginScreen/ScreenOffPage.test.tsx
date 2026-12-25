// Story 62.04: a screen of a plugin that is off: "{name} is off.", and for an admin the way
// to turn it on.
import { render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { afterEach, describe, expect, it } from "vitest";
import { I18nProvider } from "../../lib/i18n";
import { COMPONENTS_PATH } from "../../lib/capabilities";
import { ScreenOffPage, dataPage } from "./ScreenOffPage";

function show(admin: boolean, lang: "en" | "ar" = "en") {
  localStorage.setItem("mkt:locale", lang);
  return render(
    <I18nProvider>
      <MemoryRouter>
        <ScreenOffPage name="Review & correct" admin={admin} />
      </MemoryRouter>
    </I18nProvider>
  );
}

const plainText = (s: string | null) => (s ?? "").replace(/[\u2068\u2069]/g, "");

afterEach(() => localStorage.clear());

describe("ScreenOffPage", () => {
  it("names the plugin and shows an admin where to turn it on", () => {
    show(true);
    expect(plainText(screen.getByTestId("screen-off").textContent)).toContain(
      "Review & correct is off."
    );
    expect(screen.getByRole("link").getAttribute("href")).toBe(COMPONENTS_PATH);
  });
  it("shows no link to anyone else, in Arabic too", () => {
    show(false, "ar");
    expect(screen.queryByRole("link")).toBeNull();
    expect(screen.getByTestId("screen-off").textContent).toMatch(/[\u0600-\u06FF]/);
  });
  // story 62.11: off or removed never deletes, and an admin is shown where the data is
  it.each(["en", "ar"] as const)("gives an admin the plugin's data page (%s)", (lang) => {
    localStorage.setItem("mkt:locale", lang);
    render(
      <I18nProvider>
        <MemoryRouter>
          <ScreenOffPage name="Review & correct" admin plugin="tv.maktaba.review" />
        </MemoryRouter>
      </I18nProvider>
    );
    const hrefs = screen.getAllByRole("link").map((l) => l.getAttribute("href"));
    expect(hrefs).toEqual([COMPONENTS_PATH, dataPage("tv.maktaba.review")]);
    expect(dataPage("tv.maktaba.review")).toBe("/settings/plugins/tv.maktaba.review/data");
  });
  it("gives no data link to anyone else", () => {
    localStorage.setItem("mkt:locale", "en");
    render(
      <I18nProvider>
        <MemoryRouter>
          <ScreenOffPage name="Review & correct" admin={false} plugin="tv.maktaba.review" />
        </MemoryRouter>
      </I18nProvider>
    );
    expect(screen.queryByRole("link")).toBeNull();
  });
});
