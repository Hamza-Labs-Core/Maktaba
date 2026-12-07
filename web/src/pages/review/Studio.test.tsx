import { describe, expect, it, vi, beforeEach } from "vitest";
import { render, screen, act, fireEvent } from "@testing-library/react";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { ToastProvider } from "@ds/components/Toast/Toast";

const m = vi.hoisted(() => ({
  evalSets: vi.fn(),
  evalItems: vi.fn(),
  verifyEvalItem: vi.fn(),
  undoEvalItem: vi.fn(),
  segmentClip: vi.fn(),
  undoEdit: vi.fn(),
  fixWord: vi.fn(),
}));

vi.mock("../../lib/reviewApi", async () => {
  const actual = await vi.importActual<typeof import("../../lib/reviewApi")>("../../lib/reviewApi");
  return { ...actual, reviewApi: { ...actual.reviewApi, ...m } };
});

import { I18nProvider } from "../../lib/i18n";
import { ReviewStudio } from "./Studio";
import type { EvalItem } from "../../lib/reviewApi";

function item(id: string, seq: number, text: string): EvalItem {
  return {
    id,
    eval_set_id: "es1",
    video_id: "v1",
    video_title: "درس التفسير",
    transcript_id: "t1",
    segment_seq: seq,
    start_sec: seq * 10,
    end_sec: seq * 10 + 9,
    speaker_id: null,
    library_id: "l1",
    language: "ar",
    direction: "rtl",
    original_text: text,
    current_text: text,
    ref_text: null,
    before: "",
    after: "",
    status: "pending",
    edit_count: 0,
    verified_at: null,
  };
}

function mount(path: string) {
  return render(
    <I18nProvider>
      <ToastProvider>
        <MemoryRouter initialEntries={[path]}>
          <Routes>
            <Route path="/review/studio" element={<ReviewStudio />} />
            <Route path="/review/eval/:setId" element={<ReviewStudio />} />
          </Routes>
        </MemoryRouter>
      </ToastProvider>
    </I18nProvider>
  );
}

beforeEach(() => {
  for (const f of Object.values(m)) f.mockReset();
  HTMLMediaElement.prototype.play = vi.fn(() => Promise.resolve());
  HTMLMediaElement.prototype.pause = vi.fn();
  m.segmentClip.mockResolvedValue({
    url: "/stream/clip/v1?mode=segment&sig=x",
    start: 0,
    end: 9.25,
    expires_at: "",
  });
});

describe("ReviewStudio", () => {
  it("lists eval sets on /review/studio", async () => {
    m.evalSets.mockResolvedValue({
      items: [
        {
          id: "es1",
          name: "ar-eval-v1",
          kind: "asr",
          language: "ar",
          status: "active",
          total_items: 100,
          verified_items: 25,
          skipped_items: 0,
          pending_items: 75,
          total_sec: 14400,
          verified_sec: 3600,
          created_at: "2026-12-03T00:00:00Z",
          frozen_at: null,
        },
      ],
    });
    mount("/review/studio");
    expect(await screen.findByText("ar-eval-v1")).toBeInTheDocument();
  });

  it("plays segment clip, edits RTL Arabic text, verifies with Ctrl+Enter, and undoes with U", async () => {
    m.evalItems.mockResolvedValue({
      items: [item("i1", 0, "قال الشيخ رحمه الله"), item("i2", 1, "الحمد لله")],
    });
    m.verifyEvalItem.mockResolvedValue({
      status: "verified",
      edit_id: "e1",
      text: "قال الإمام رحمه الله",
    });
    m.undoEvalItem.mockResolvedValue({ status: "pending", undone_edit_id: "e1" });

    mount("/review/eval/es1");
    const box = (await screen.findByLabelText("Segment text")) as HTMLTextAreaElement;
    expect(box.dir).toBe("rtl");
    expect(box.value).toBe("قال الشيخ رحمه الله");
    expect(m.segmentClip).toHaveBeenCalledWith("v1", 0);

    fireEvent.change(box, { target: { value: "قال الإمام رحمه الله" } });
    box.focus();
    await act(async () => {
      window.dispatchEvent(new KeyboardEvent("keydown", { code: "Enter", ctrlKey: true }));
    });
    expect(m.verifyEvalItem).toHaveBeenCalledWith("es1", "i1", {
      action: "verify",
      text: "قال الإمام رحمه الله",
      before: "قال الشيخ رحمه الله",
    });
    // Advances to segment 1 and supports physical KeyU undo even on Arabic keyboard layout.
    expect((await screen.findByLabelText("Segment text")) as HTMLTextAreaElement).toHaveValue(
      "الحمد لله"
    );
    box.blur();
    await act(async () => {
      window.dispatchEvent(new KeyboardEvent("keydown", { code: "KeyU", key: "ع" }));
    });
    expect(m.undoEvalItem).toHaveBeenCalledWith("es1", "i1");
  });
});

describe("the Studio's clip player (moved to the clip_player block, story 62.04)", () => {
  it("keeps its rates, loop and nudges, the nudges left to right", async () => {
    m.evalItems.mockResolvedValue({ items: [item("i1", 0, "قال الشيخ رحمه الله")] });
    const { container } = mount("/review/eval/es1");
    await screen.findByLabelText("Segment text");
    const nudge = await screen.findByRole("group", { name: /Move in the clip/ });
    expect(nudge.getAttribute("dir")).toBe("ltr");
    expect(container.querySelector(".mkt-review-player button[aria-pressed]")).not.toBeNull();
    expect(container.querySelectorAll(".mkt-review-player > button").length).toBeGreaterThanOrEqual(
      5
    );
  });
});
