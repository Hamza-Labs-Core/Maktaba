// $sel.<line>.changed (Epic 62 story 62.04, README §5.2): the spans of a transcript line a
// person changed, from the line's source text and the edited text, on word boundaries. A
// span is [{before, after, char_start, char_len}] with the offsets in code points of the
// source text, as transcript_edits spans are (lib/codepoints.ts): a combining mark, an
// Arabic diacritic among them, is one code point.
//
// Words are runs of non-space; the words both texts share, in order (their longest common
// subsequence), anchor the rest. Each stretch between anchors that differs is one span,
// its inner spacing kept. A word only added or only removed takes its neighbour along, so
// every span has a before to find elsewhere ("ابن تيميه" → "ابن  تيمية" is one span,
// before "تيميه", after "تيمية"). Spacing alone, between the same words, is no change.
import type { ChangedSpan } from "./types";

interface Word {
  text: string;
  /** code points */
  start: number;
  end: number;
}

function words(text: string): Word[] {
  const out: Word[] = [];
  const cps = Array.from(text);
  let i = 0;
  while (i < cps.length) {
    if (/\s/u.test(cps[i]!)) {
      i++;
      continue;
    }
    const start = i;
    while (i < cps.length && !/\s/u.test(cps[i]!)) i++;
    out.push({ text: cps.slice(start, i).join(""), start, end: i });
  }
  return out;
}

/** Past this many word pairs, only the shared start and end anchor (one span between). */
const MAX_CELLS = 250_000;

/** The pairs (i in a, j in b) of a longest common subsequence of the two word lists. */
function anchors(a: Word[], b: Word[]): Array<[number, number]> {
  let lo = 0;
  while (lo < a.length && lo < b.length && a[lo]!.text === b[lo]!.text) lo++;
  let ha = a.length;
  let hb = b.length;
  while (ha > lo && hb > lo && a[ha - 1]!.text === b[hb - 1]!.text) {
    ha--;
    hb--;
  }
  const head: Array<[number, number]> = [];
  for (let k = 0; k < lo; k++) head.push([k, k]);
  const tail: Array<[number, number]> = [];
  for (let k = 0; ha + k < a.length; k++) tail.push([ha + k, hb + k]);
  const n = ha - lo;
  const m = hb - lo;
  const mid: Array<[number, number]> = [];
  if (n > 0 && m > 0 && n * m <= MAX_CELLS) {
    // dp[i][j]: the LCS length of a[lo+i..ha) and b[lo+j..hb)
    const dp: Uint32Array[] = [];
    for (let i = 0; i <= n; i++) dp.push(new Uint32Array(m + 1));
    for (let i = n - 1; i >= 0; i--) {
      for (let j = m - 1; j >= 0; j--) {
        dp[i]![j] =
          a[lo + i]!.text === b[lo + j]!.text
            ? dp[i + 1]![j + 1]! + 1
            : Math.max(dp[i + 1]![j]!, dp[i]![j + 1]!);
      }
    }
    let i = 0;
    let j = 0;
    while (i < n && j < m) {
      if (a[lo + i]!.text === b[lo + j]!.text) {
        mid.push([lo + i, lo + j]);
        i++;
        j++;
      } else if (dp[i + 1]![j]! >= dp[i]![j + 1]!) i++;
      else j++;
    }
  }
  return [...head, ...mid, ...tail];
}

/** The changed spans of `edited` against `source`, in the order they appear. */
export function diffSpans(source: string, edited: string): ChangedSpan[] {
  const src = Array.from(source);
  const dst = Array.from(edited);
  const a = words(source);
  const b = words(edited);
  const pairs = anchors(a, b);
  const out: ChangedSpan[] = [];
  // the gaps between anchors, with a sentinel anchor past the end of both
  const bounds: Array<[number, number]> = [[-1, -1], ...pairs, [a.length, b.length]];
  for (let k = 0; k + 1 < bounds.length; k++) {
    let [i0, j0] = bounds[k]!;
    let [i1, j1] = bounds[k + 1]!;
    i0++;
    j0++;
    if (i0 === i1 && j0 === j1) continue;
    // an added or a removed word only: take the neighbouring shared word along
    if (i0 === i1 || j0 === j1) {
      if (i0 > 0 && j0 > 0) {
        i0--;
        j0--;
      } else if (i1 < a.length && j1 < b.length) {
        i1++;
        j1++;
      }
    }
    const sStart = i0 < i1 ? a[i0]!.start : i0 < a.length ? a[i0]!.start : src.length;
    const sEnd = i0 < i1 ? a[i1 - 1]!.end : sStart;
    const dStart = j0 < j1 ? b[j0]!.start : 0;
    const dEnd = j0 < j1 ? b[j1 - 1]!.end : dStart;
    out.push({
      before: src.slice(sStart, sEnd).join(""),
      after: dst.slice(dStart, dEnd).join(""),
      char_start: sStart,
      char_len: sEnd - sStart,
    });
  }
  return out;
}
