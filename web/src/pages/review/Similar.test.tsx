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
  it("searches Arabic folded matches, applies in batch, and exposes batch undo", async () => {
    m.searchSimilar.mockResolvedValue({
      total: 1,
      items: [
        {
          transcript_id: "t1",
          video_id: "v1",
          video_title: "درس الحديث",
          library_id: "l1",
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
      ],
    });
    m.applySimilar.mockResolvedValue({
      batch_id: "b1",
      applied: 1,
      skipped_stale: 0,
      rule_id: null,
    });
    m.undoBatch.mockResolvedValue({ undone: 1 });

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
    fireEvent.click(screen.getByRole("button", { name: "Apply selected" }));
    const undoBtn = await screen.findByRole("button", { name: "Undo" });
    expect(m.applySimilar).toHaveBeenCalledWith(
      expect.objectContaining({ replacement: "البخاري" })
    );
    fireEvent.click(undoBtn);
    expect(m.undoBatch).toHaveBeenCalledWith("b1");
  });
});
