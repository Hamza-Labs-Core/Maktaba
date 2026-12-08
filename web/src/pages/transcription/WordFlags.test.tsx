import { describe, it, expect, vi, beforeEach } from "vitest";
import { render, screen, waitFor } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { I18nProvider } from "../../lib/i18n";

const { summary } = vi.hoisted(() => ({ summary: vi.fn() }));
vi.mock("../../lib/reviewApi", async () => {
  const actual = await vi.importActual<typeof import("../../lib/reviewApi")>("../../lib/reviewApi");
  return { ...actual, reviewApi: { ...actual.reviewApi, summary } };
});

import { ApiError } from "../../lib/api";
import { WordFlags } from "./WordFlags";

function show() {
  return render(
    <I18nProvider>
      <MemoryRouter>
        <WordFlags />
      </MemoryRouter>
    </I18nProvider>
  );
}

// Story 62.08: /api/review/summary is the review plugin's action; with the plugin off it
// answers 409 plugin_off and the Transcription page shows no review link.
describe("WordFlags", () => {
  beforeEach(() => {
    summary.mockReset();
  });

  it("links to the review queue while the plugin is on", async () => {
    summary.mockResolvedValue({ open: 3, libraries: [], languages: {} });
    show();
    expect(await screen.findByRole("link")).toHaveAttribute("href", "/review");
  });

  it("shows nothing when the review plugin is off", async () => {
    summary.mockRejectedValue(
      new ApiError({
        type: "about:blank",
        title: "off",
        status: 409,
        code: "plugin_off",
      } as ConstructorParameters<typeof ApiError>[0])
    );
    show();
    await waitFor(() => expect(summary).toHaveBeenCalled());
    await waitFor(() => expect(document.querySelector(".mkt-tr__flags")).toBeNull());
    expect(screen.queryByRole("link")).toBeNull();
  });
});
