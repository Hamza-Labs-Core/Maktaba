// Story 62.04: $sel.<line>.changed, on word boundaries, in code points of the source text.
import { describe, expect, it } from "vitest";
import { diffSpans } from "./diffSpans";

const cp = (s: string) => Array.from(s).length;

describe("diffSpans", () => {
  it("is one span for ابن تيميه → ابن تيمية (the acceptance case)", () => {
    expect(diffSpans("ابن تيميه", "ابن تيمية")).toEqual([
      { before: "تيميه", after: "تيمية", char_start: 4, char_len: 5 },
    ]);
  });

  it("counts Arabic diacritics as code points", () => {
    const src = "قَالَ ابْنُ تَيْمِيَه رَحِمَهُ اللَّهُ";
    const out = diffSpans(src, "قَالَ ابْنُ تَيْمِيَّة رَحِمَهُ اللَّهُ");
    expect(out).toHaveLength(1);
    expect(out[0]!.before).toBe("تَيْمِيَه");
    expect(out[0]!.after).toBe("تَيْمِيَّة");
    expect(out[0]!.char_start).toBe(cp("قَالَ ابْنُ "));
    expect(out[0]!.char_len).toBe(cp("تَيْمِيَه"));
    // a diacritic alone is a change of its word
    expect(diffSpans("مُحَمَّد", "مُحَمَّدٌ")).toEqual([
      { before: "مُحَمَّد", after: "مُحَمَّدٌ", char_start: 0, char_len: cp("مُحَمَّد") },
    ]);
  });

  it("finds several spans, in order", () => {
    expect(diffSpans("قال ابن تيميه في كتاب الايمان", "قال ابن تيمية في كتاب الإيمان")).toEqual([
      { before: "تيميه", after: "تيمية", char_start: 8, char_len: 5 },
      { before: "الايمان", after: "الإيمان", char_start: 22, char_len: 7 },
    ]);
  });

  it("keeps adjacent changed words in one span with their spacing", () => {
    expect(diffSpans("a b c d", "a x  y d")).toEqual([
      { before: "b c", after: "x  y", char_start: 2, char_len: 3 },
    ]);
  });

  it("takes no change from spacing alone between the same words", () => {
    expect(diffSpans("ابن  تيمية", "ابن تيمية")).toEqual([]);
    expect(diffSpans(" a b ", "a b")).toEqual([]);
    expect(diffSpans("a\tb", "a b")).toEqual([]);
  });

  it("sees words joined or split by a space as a change", () => {
    expect(diffSpans("عبد الله قال", "عبدالله قال")).toEqual([
      { before: "عبد الله", after: "عبدالله", char_start: 0, char_len: 8 },
    ]);
    expect(diffSpans("عبدالله قال", "عبد الله قال")).toEqual([
      { before: "عبدالله", after: "عبد الله", char_start: 0, char_len: 7 },
    ]);
  });

  it("takes a neighbour along for a word only added or only removed", () => {
    // added after "ابن": the span is "ابن" → "ابن عبد"
    expect(diffSpans("ابن تيمية", "ابن عبد تيمية")).toEqual([
      { before: "ابن", after: "ابن عبد", char_start: 0, char_len: 3 },
    ]);
    // removed at the start: the next shared word comes along
    expect(diffSpans("و قال", "قال")).toEqual([
      { before: "و قال", after: "قال", char_start: 0, char_len: 5 },
    ]);
  });

  it("handles empty texts and an unchanged line", () => {
    expect(diffSpans("", "")).toEqual([]);
    expect(diffSpans("نفس السطر", "نفس السطر")).toEqual([]);
    expect(diffSpans("", "جديد")).toEqual([
      { before: "", after: "جديد", char_start: 0, char_len: 0 },
    ]);
  });

  it("counts an emoji as one code point", () => {
    expect(diffSpans("😀 a b", "😀 a c")).toEqual([
      { before: "b", after: "c", char_start: 4, char_len: 1 },
    ]);
  });
});
