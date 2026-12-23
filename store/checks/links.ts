// C6's link rule, in one place: the check (web/checks.ts) flags a plugin text that holds a web
// address, an email or a phone number, and the review page marks the same words in that text.

// what flags a text (the check)
const URL_LIKE = /(https?:\/\/|www\.|[a-z0-9-]+\.(com|net|org|io|dev|tv|app|me|ly)\b)/i;
const EMAIL = /[^\s@]+@[^\s@]+\.[a-z]{2,}/i;
const PHONE = /(\+?\d[\d\s().-]{7,}\d)/;
// the whole of each match, to mark it (the review page): the same rules, to the address's end
const URL_SPAN = /(https?:\/\/|www\.)\S+|[a-z0-9-]+(\.[a-z0-9-]+)*\.(com|net|org|io|dev|tv|app|me|ly)\b(\/[^\s)\]»]*)?/gi;
const EMAIL_SPAN = /[^\s@]+@[^\s@]+\.[a-z]{2,}/gi;
const PHONE_SPAN = /\+?\d[\d\s().-]{7,}\d/g;

/** Whether a text holds a link, an email or a phone number. */
export function hasLink(text: string): boolean {
  return URL_LIKE.test(text) || EMAIL.test(text) || PHONE.test(text);
}

/** Where a text holds a link, an email or a phone number: sorted, non-overlapping [start, end) spans. */
export function linkSpans(text: string): [number, number][] {
  const spans: [number, number][] = [];
  for (const re of [EMAIL_SPAN, URL_SPAN, PHONE_SPAN]) {
    re.lastIndex = 0;
    for (const m of text.matchAll(re)) spans.push([m.index, m.index + m[0].length]);
  }
  spans.sort((a, b) => a[0] - b[0] || b[1] - a[1]);
  const out: [number, number][] = [];
  for (const s of spans) {
    const last = out[out.length - 1];
    if (last && s[0] < last[1]) last[1] = Math.max(last[1], s[1]);
    else out.push([s[0], s[1]]);
  }
  return out;
}

/** A text cut at its links: the parts in order, each marked when it is a link. */
export function splitLinks(text: string): { text: string; link: boolean }[] {
  const parts: { text: string; link: boolean }[] = [];
  let at = 0;
  for (const [a, b] of linkSpans(text)) {
    if (a > at) parts.push({ text: text.slice(at, a), link: false });
    parts.push({ text: text.slice(a, b), link: true });
    at = b;
  }
  if (at < text.length) parts.push({ text: text.slice(at), link: false });
  return parts;
}
