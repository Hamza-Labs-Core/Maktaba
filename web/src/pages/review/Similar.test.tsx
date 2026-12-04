import { describe, expect, it, vi, beforeEach } from "vitest";
import { render, screen, fireEvent } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { ToastProvider } from "@ds/components/Toast/Toast";

const m = vi.hoisted(() => ({
  searchSimilar: vi.fn(),
  applySimilar: vi.fn(),
  undoBatch: vi.fn(),
}));
vi.mock("../../lib/reviewApi", async () => {
  const actual = await vi.importActual<typeof import("../../lib/reviewApi")>("../../lib/reviewApi");
  return { ...actual, reviewApi: { ...actual.reviewApi, ...m } };
});

import { I18nProvider } from "../../lib/i18n";
import { ReviewSimilar } from "./Similar";

beforeEach(() => {
  for (const f of Object.values(m)) f.mockReset();
});

describe("ReviewSimilar", () => {
  it("leaves fuzzy matches unchecked by default, applies checked matches with scoped rule, and exposes batch undo", async () => {
    m.searchSimilar.mockResolvedValue({
      total: 2,
      next_cursor: null,
      items: [
        {
          transcript_id: "t1",
          video_id: "v1",
          video_title: "درس الحديث",
          library_id: "11111111-1111-4111-8111-111111111111",
          segment_seq: 2,
          char_start: 4,
          char_len: 7,
          matched_text: "البخارى",
          context: "روى البخارى الحديث",
          match_kind: "folded",
          flag_id: null,
          start_sec: 12,
          end_sec: 16,
          language: "ar",
          direction: "rtl",
          clip_url: "/stream/clip/v1?sig=x",
        },
        {
          transcript_id: "t1",
          video_id: "v1",
          video_title: "درس الحديث",
          library_id: "11111111-1111-4111-8111-111111111111",
          segment_seq: 3,
          char_start: 4,
          char_len: 6,
          matched_text: "البخري",
          context: "روى البخري الحديث",
          match_kind: "fuzzy",
          flag_id: null,
          start_sec: 20,
          end_sec: 24,
          language: "ar",
          direction: "rtl",
          clip_url: "/stream/clip/v1?sig=y",
        },
      ],
    });
    m.applySimilar.mockResolvedValue({
      batch_id: "b1",
      applied: 1,
      skipped_stale: 0,
      rule_id: "r1",
    });
    m.undoBatch.mockResolvedValue({ undone: 1, skipped: [] });

    render(
      <I18nProvider>
        <ToastProvider>
          <MemoryRouter initialEntries={["/review/similar?q=البخارى&to=البخاري"]}>
            <ReviewSimilar />
          </MemoryRouter>
        </ToastProvider>
      </I18nProvider>
    );

    fireEvent.click(screen.getByRole("button", { name: "Search" }));
    expect(await screen.findByText("روى البخارى الحديث")).toBeInTheDocument();
    expect(screen.getByText("روى البخري الحديث")).toBeInTheDocument();

    // Folded match is checked by default; fuzzy match must start unchecked.
    const foldedBox = screen.getByLabelText(/البخارى/) as HTMLInputElement;
    const fuzzyBox = screen.getByLabelText(/البخري/) as HTMLInputElement;
    expect(foldedBox.checked).toBe(true);
    expect(fuzzyBox.checked).toBe(false);

    // Enable save-as-rule and switch action to auto_apply -> defaults to library scope + exact mode.
    fireEvent.click(screen.getByLabelText("Also save as learned rule"));
    fireEvent.change(screen.getByLabelText("Behavior"), { target: { value: "auto_apply" } });

    fireEvent.click(screen.getByRole("button", { name: "Apply selected" }));
    const undoBtn = await screen.findByRole("button", { name: "Undo" });
    expect(m.applySimilar).toHaveBeenCalledWith(
      expect.objectContaining({
        replacement: "البخاري",
        items: [expect.objectContaining({ before: "البخارى", segment_seq: 2 })],
        create_rule: expect.objectContaining({
          scope: "library",
          scope_id: "11111111-1111-4111-8111-111111111111",
          match_mode: "exact",
          action: "auto_apply",
        }),
      })
    );
    fireEvent.click(undoBtn);
    expect(m.undoBatch).toHaveBeenCalledWith("b1");
  });
});
