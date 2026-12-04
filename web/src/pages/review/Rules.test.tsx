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
  it("lists, adds scoped exact auto_apply rule, toggles, and deletes correction rules", async () => {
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
          match_mode: "exact",
          action: "auto_apply",
          enabled: true,
          hits: 4,
          created_at: "2026-12-03T00:00:00Z",
          updated_at: "2026-12-03T00:00:00Z",
        },
      ],
    });
    m.createRule.mockResolvedValue({ id: "r2", wrong_key: "الصلوه" });
    m.updateRule.mockResolvedValue({ id: "r1" });
    m.deleteRule.mockResolvedValue({ deleted: "r1" });

    render(
      <I18nProvider>
        <MemoryRouter>
          <ReviewRules />
        </MemoryRouter>
      </I18nProvider>
    );

    expect(await screen.findByText("البخارى")).toBeInTheDocument();

    // Selecting folded then auto_apply forces exact match_mode and supports scoped rules.
    fireEvent.change(screen.getByLabelText("Heard (wrong)"), { target: { value: "الصلوة" } });
    fireEvent.change(screen.getByLabelText("Correction (right)"), { target: { value: "الصلاة" } });
    fireEvent.change(screen.getByLabelText("Scope"), { target: { value: "speaker" } });
    fireEvent.change(screen.getByLabelText("Scope ID"), {
      target: { value: "22222222-2222-4222-8222-222222222222" },
    });
    fireEvent.change(screen.getByLabelText("Match modes"), { target: { value: "folded" } });
    fireEvent.change(screen.getByLabelText("Behavior"), { target: { value: "auto_apply" } });
    fireEvent.click(screen.getByRole("button", { name: "Add rule" }));

    expect(m.createRule).toHaveBeenCalledWith({
      scope: "speaker",
      scope_id: "22222222-2222-4222-8222-222222222222",
      language: "ar",
      wrong: "الصلوة",
      right_text: "الصلاة",
      match_mode: "exact",
      action: "auto_apply",
    });

    fireEvent.click(screen.getByRole("button", { name: "Disable" }));
    expect(m.updateRule).toHaveBeenCalledWith("r1", { enabled: false });
    fireEvent.click(screen.getByRole("button", { name: "Delete" }));
    expect(m.deleteRule).toHaveBeenCalledWith("r1");
  });
});
