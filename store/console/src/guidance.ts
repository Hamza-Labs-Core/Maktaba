// What a check code or a rejection reason means to the developer, in one language: the review
// guide's own entry (admin/guide.ts, the one table, which test/guide.test.ts holds to every code
// and reason the server can give), with the developer's side of it: what they can do and what
// the check's detail shows.
import { codeGuide, rejectionGuide } from "./admin/guide";

export interface Guidance {
  /** a short name for what the check found */
  label: string;
  /** what it means */
  means: string;
  /** what the developer can do */
  todo: string;
  /** what the check's detail shows, when it has one */
  evidence?: string;
}

type Lang = "en" | "ar";

/** A check code's words, or null for a code the guide does not know (looked up as data). */
export function checkGuidance(code: string, lang: Lang): Guidance | null {
  const g = codeGuide(code);
  if (!g) return null;
  return { label: g.label[lang], means: g.meaning[lang], todo: g.todo[lang], ...(g.evidence ? { evidence: g.evidence[lang] } : {}) };
}

/** A rejection reason's words; a version stopped by a check carries the check's code instead. */
export function reasonGuidance(reason: string, lang: Lang): Guidance | null {
  const r = rejectionGuide(reason);
  return r ? { label: r.label[lang], means: r.meaning[lang], todo: r.todo[lang] } : checkGuidance(reason, lang);
}
