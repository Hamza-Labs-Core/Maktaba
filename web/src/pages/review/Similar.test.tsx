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

import { ApiError } from "../../lib/api";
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

  it("shows applied/failed counts with batch undo on partial failure, and shows skipped count after undo", async () => {
    m.searchSimilar.mockResolvedValue({
      total: 2,
      next_cursor: null,
      items: [
        {
          transcript_id: "t1",
          video_id: "v1",
          video_title: "درس الحديث",
          library_id: "11111111-1111-4111-8111-111111111111",
          segment_seq: 0,
          char_start: 4,
          char_len: 7,
          matched_text: "البخارى",
          context: "روى البخارى الحديث الأول",
          match_kind: "folded",
          flag_id: null,
          start_sec: 1,
          end_sec: 5,
          language: "ar",
          direction: "rtl",
          clip_url: "",
        },
        {
          transcript_id: "t1",
          video_id: "v1",
          video_title: "درس الحديث",
          library_id: "11111111-1111-4111-8111-111111111111",
          segment_seq: 1,
          char_start: 4,
          char_len: 7,
          matched_text: "البخارى",
          context: "روى البخارى الحديث الثاني",
          match_kind: "folded",
          flag_id: null,
          start_sec: 6,
          end_sec: 10,
          language: "ar",
          direction: "rtl",
          clip_url: "",
        },
      ],
    });
    m.applySimilar.mockRejectedValue(
      new ApiError({
        type: "https://maktaba.tv/problems/internal",
        title: "Internal Server Error",
        status: 500,
        detail: "commit",
        batch_id: "b-partial",
        applied: 1,
        skipped_stale: 0,
        failed: 1,
      } as never)
    );
    m.undoBatch.mockResolvedValue({
      undone: 1,
      skipped: [{ edit_id: "e2", reason: "changed_since" }],
    });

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
    expect(await screen.findByText("روى البخارى الحديث الأول")).toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: "Apply selected" }));
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "Applied to 1 occurrences; 1 failed."
    );
    const undoBtn = await screen.findByRole("button", { name: "Undo" });
    fireEvent.click(undoBtn);
    expect(m.undoBatch).toHaveBeenCalledWith("b-partial");
    expect(await screen.findByText("Undid 1; skipped 1 that changed since.")).toBeInTheDocument();
  });

  it("offers batch undo when edits committed but saving the rule failed", async () => {
    m.searchSimilar.mockResolvedValue({
      total: 1,
      next_cursor: null,
      items: [
        {
          transcript_id: "t1",
          video_id: "v1",
          video_title: "درس الحديث",
          library_id: "11111111-1111-4111-8111-111111111111",
          segment_seq: 0,
          char_start: 4,
          char_len: 7,
          matched_text: "البخارى",
          context: "روى البخارى الحديث",
          match_kind: "folded",
          flag_id: null,
          start_sec: 1,
          end_sec: 5,
          language: "ar",
          direction: "rtl",
          clip_url: "",
        },
      ],
    });
    m.applySimilar.mockRejectedValue(
      new ApiError({
        type: "https://maktaba.tv/problems/internal",
        title: "Internal Server Error",
        status: 500,
        detail: "save rule",
        batch_id: "b-rule",
        applied: 1,
        skipped_stale: 0,
        failed: 0,
        rule_failed: true,
      } as never)
    );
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

    fireEvent.click(screen.getByRole("button", { name: "Apply selected" }));
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "Applied to 1 occurrences, but saving the rule failed."
    );
    fireEvent.click(await screen.findByRole("button", { name: "Undo" }));
    expect(m.undoBatch).toHaveBeenCalledWith("b-rule");
    expect(await screen.findByText("Undone")).toBeInTheDocument();
  });
});
