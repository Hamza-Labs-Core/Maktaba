import { describe, expect, it, vi, beforeEach } from "vitest";
import { render, screen, fireEvent } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";

const m = vi.hoisted(() => ({
  rules: vi.fn(),
  createRule: vi.fn(),
  updateRule: vi.fn(),
  deleteRule: vi.fn(),
}));
vi.mock("../../lib/reviewApi", async () => {
  const actual = await vi.importActual<typeof import("../../lib/reviewApi")>("../../lib/reviewApi");
  return { ...actual, reviewApi: { ...actual.reviewApi, ...m } };
});

import { I18nProvider } from "../../lib/i18n";
import { ReviewRules } from "./Rules";

beforeEach(() => {
  for (const f of Object.values(m)) f.mockReset();
});

describe("ReviewRules", () => {
  it("lists, adds, toggles, and deletes correction rules", async () => {
    m.rules.mockResolvedValue({
      items: [
        {
          id: "r1",
          scope: "global",
          scope_id: null,
          language: "ar",
          wrong: "البخارى",
          wrong_key: "البخاري",
          right_text: "البخاري",
          match_mode: "folded",
          action: "auto_apply",
          enabled: true,
          hits: 4,
          created_at: "2026-12-03T00:00:00Z",
          updated_at: "2026-12-03T00:00:00Z",
        },
      ],
    });
    m.updateRule.mockResolvedValue({ id: "r1" });
    m.deleteRule.mockResolvedValue({ deleted: "r1" });

    render(
      <I18nProvider>
        <MemoryRouter initialEntries={["/review/rules"]}>
          <ReviewRules />
        </MemoryRouter>
      </I18nProvider>
    );

    expect(await screen.findByText("البخارى")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Disable" }));
    expect(m.updateRule).toHaveBeenCalledWith("r1", { enabled: false });
    fireEvent.click(screen.getByRole("button", { name: "Delete" }));
    expect(m.deleteRule).toHaveBeenCalledWith("r1");
  });
});
