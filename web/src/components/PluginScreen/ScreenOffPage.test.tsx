// Story 62.04: a screen of a plugin that is off: "{name} is off.", and for an admin the way
// to turn it on.
import { render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { afterEach, describe, expect, it } from "vitest";
import { I18nProvider } from "../../lib/i18n";
import { COMPONENTS_PATH } from "../../lib/capabilities";
import { ScreenOffPage } from "./ScreenOffPage";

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
});
