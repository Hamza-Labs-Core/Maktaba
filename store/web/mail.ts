// The store's email (story 54.15 §1): every message in English and Arabic, sent from the
// `store-mail` queue so a slow provider never holds a request. The provider is the owner's
// choice (README §14 item 10): MAIL_PROVIDER "resend" sends through Resend's HTTP API and
// "postmark" sends through Postmark's HTTP API, each with MAIL_API_KEY; "outbox" writes each
// message to the private bucket (tests, and a store that is not open yet). A message carries
// no secret but its own link.
import type { Env } from "./env";

export type Template =
  | "verify_email"
  | "email_changed"
  | "signin_locked"
  | "mfa_reset_started"
  | "mfa_reset_done"
  | "prefix_lapsed"
  | "review_backlog"
  | "report_urgent"
  | "submission_decided"
  | "checks_unfinished"
  | "report_resolved";

export interface Mail {
  to: string;
  template: Template;
  params: Record<string, string>;
}

interface Half {
  subject: string;
  /** paragraphs above the button */
  before: string[];
  /** paragraphs below it */
  after?: string[];
}

interface Words {
  en: Half;
  ar: Half;
  /** the message's one action: its label in each language, and where it goes (a param, or a store path) */
  button?: { en: string; ar: string; link?: string; path?: string };
}

const WORDS: Record<Template, Words> = {
  verify_email: {
    en: {
      subject: "Confirm your email for Maktaba Plugins",
      before: ["Welcome to Maktaba Plugins. Confirm your email to finish creating your account."],
      after: ["The link works for 24 hours. If you did not sign up, you can ignore this email."],
    },
    ar: {
      subject: "أكّد بريدك في إضافات مكتبة",
      before: ["أهلًا بك في إضافات مكتبة. أكّد بريدك الإلكتروني لإكمال إنشاء حسابك."],
      after: ["يعمل الرابط مدة 24 ساعة. إن لم تكن أنت من سجّل، فتجاهل هذه الرسالة."],
    },
    button: { en: "Confirm your email", ar: "أكّد بريدك", link: "link" },
  },
  email_changed: {
    en: {
      subject: "Your Maktaba Plugins email is changing",
      before: ["Someone asked to change this account's email to {email}."],
      after: ["If it was not you, sign in and secure your account."],
    },
    ar: {
      subject: "يتغيّر بريد حسابك في إضافات مكتبة",
      before: ["طُلب تغيير بريد هذا الحساب إلى {email}."],
      after: ["إن لم تكن أنت، فسجّل الدخول وأمّن حسابك."],
    },
    button: { en: "Open your account", ar: "افتح حسابك", path: "/account" },
  },
  signin_locked: {
    en: {
      subject: "Sign-in to your account is paused",
      before: ["After 5 failed sign-ins, signing in to this account is paused until {until}."],
      after: ["If it was not you, change your password."],
    },
    ar: {
      subject: "أُوقف تسجيل الدخول إلى حسابك مؤقتًا",
      before: ["بعد 5 محاولات فاشلة، أُوقف تسجيل الدخول إلى هذا الحساب حتى {until}."],
      after: ["إن لم تكن أنت، فغيّر كلمة المرور."],
    },
    button: { en: "Open your account", ar: "افتح حسابك", path: "/account" },
  },
  mfa_reset_started: {
    en: {
      subject: "A reset of your sign-in factors was started",
      before: ["A store admin started resetting this account's sign-in factors. It completes on {date}."],
      after: ["If you did not ask for it, reply to this message."],
    },
    ar: {
      subject: "بدأت إعادة تعيين عوامل تسجيل دخولك",
      before: ["بدأ مسؤول المتجر إعادة تعيين عوامل تسجيل الدخول لهذا الحساب، وتكتمل في {date}."],
      after: ["إن لم تطلب ذلك، فردّ على هذه الرسالة."],
    },
  },
  mfa_reset_done: {
    en: {
      subject: "Your sign-in factors were reset",
      before: [
        "This account's sign-in factors were removed. Add a new one before you publish: your signing keys stay suspended until you do.",
      ],
    },
    ar: {
      subject: "أُعيد تعيين عوامل تسجيل دخولك",
      before: ["أُزيلت عوامل تسجيل الدخول لهذا الحساب. أضف عاملًا جديدًا قبل النشر: تبقى مفاتيح التوقيع معلّقة حتى تفعل."],
    },
    button: { en: "Add a sign-in factor", ar: "أضف عامل تسجيل دخول", path: "/account" },
  },
  prefix_lapsed: {
    en: {
      subject: "Your id prefix could not be verified",
      before: [
        "The DNS record maktaba-developer for {prefix} is gone. New submissions under it wait until it is back; listed plugins stay.",
      ],
    },
    ar: {
      subject: "تعذّر التحقق من بادئة معرّفك",
      before: ["اختفى سجل DNS ‏maktaba-developer للبادئة {prefix}. تنتظر الطلبات الجديدة تحتها حتى يعود؛ وتبقى الإضافات المنشورة."],
    },
    button: { en: "Open the developer console", ar: "افتح لوحة المطوّرين", path: "/developers" },
  },
  review_backlog: {
    en: {
      subject: "The review queue is past its target",
      before: ["{count} submissions have waited longer than the review target. The oldest has waited {age}."],
    },
    ar: {
      subject: "تجاوز طابور المراجعة هدفه",
      before: ["انتظر {count} من الطلبات أكثر من هدف المراجعة. وأقدمها ينتظر منذ {age}."],
    },
    button: { en: "Open the review queue", ar: "افتح طابور المراجعة", path: "/admin" },
  },
  report_urgent: {
    en: { subject: "A plugin was reported: {reason}", before: ["A {reason} report on {plugin} waits for triage (target: 24 hours)."] },
    ar: { subject: "أُبلغ عن إضافة: {reason}", before: ["بلاغ {reason} عن {plugin} ينتظر الفرز (الهدف: 24 ساعة)."] },
    button: { en: "Open the reports", ar: "افتح البلاغات", path: "/admin" },
  },
  report_resolved: {
    en: { subject: "Your report was looked at", before: ["Thank you for your report. The store looked at it: {outcome}."] },
    ar: { subject: "نُظر في بلاغك", before: ["شكرًا على بلاغك. نظر فيه المتجر: {outcome}."] },
  },
  submission_decided: {
    en: { subject: "{plugin} {version}: {decision}", before: ["Your submission of {plugin} {version} was {decision}."] },
    ar: { subject: "طلب {plugin} {version}: {decision}", before: ["طلبك لـ {plugin} {version}: {decision}."] },
    button: { en: "See the details", ar: "اطّلع على التفاصيل", path: "/developers" },
  },
  checks_unfinished: {
    en: {
      subject: "{plugin} {version}: the checks did not finish",
      before: [
        "The store could not finish checking {plugin} {version}. That is a fault of the store, not of your plugin.",
        "Submit the same version again in the developer portal.",
      ],
    },
    ar: {
      subject: "{plugin} {version}: لم تكتمل الفحوص",
      before: [
        "تعذّر على المتجر إكمال فحص {plugin} {version}. الخلل في المتجر لا في إضافتك.",
        "أرسل الإصدار نفسه مرة أخرى من بوابة المطوّرين.",
      ],
    },
    button: { en: "Submit it again", ar: "أرسله مرة أخرى", path: "/developers/submit" },
  },
};

const fill = (s: string, p: Record<string, string>) => s.replace(/\{(\w+)\}/g, (_, k: string) => p[k] ?? "");
const esc = (s: string) => s.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;").replace(/"/g, "&quot;");

// maktaba.tv's colours, as Maktaba Cloud's mail uses them (cloud/internal/mail/templates.go): the
// brass of the wordmark and the button, the navy header band, and the text on a light card.
const BRASS = "#E3B252";
const ON_BRASS = "#1A1408";
const NAVY = "#0B111C";
const ON_NAVY = "#E8ECF3";
const ON_NAVY_MUTED = "#B9C2D0";
const INK = "#1C1810";
const MUTED = "#5A5040";
const CREAM = "#FBF5E8";
const RULE = "#EFE3C8";
const SERIF_EN = "Georgia,'Times New Roman',serif";
const SERIF_AR = "'Amiri','Times New Roman',serif";

const STORE = "https://plugins.maktaba.tv";

/** The mail's lockup in text (a mail loads no image): the name, a brass rule, then Plugins in brass. */
function wordmark(lang: "en" | "ar"): string {
  const [name, sub, face] = lang === "ar" ? ["مكتبة", "الإضافات", SERIF_AR] : ["Maktaba", "Plugins", SERIF_EN];
  const span = (color: string, t: string) =>
    `<span style="font-family:${face};font-weight:700;font-size:22px;line-height:28px;color:${color}">${t}</span>`;
  return `<span dir="${lang === "ar" ? "rtl" : "ltr"}">${span(ON_NAVY, name)}<span style="display:inline-block;width:1px;height:18px;margin:0 10px;vertical-align:-2px;background:${BRASS}"></span>${span(BRASS, sub)}</span>`;
}

/** The site's links, as on plugins.maktaba.tv's own header: the catalogue, the developer console, help. */
function nav(lang: "en" | "ar", base: string): string {
  const links: [string, string][] =
    lang === "ar"
      ? [
          ["كل الإضافات", `${base}/ar`],
          ["المطوّرون", `${base}/developers`],
          ["المساعدة", "https://maktaba.tv/ar/help/"],
        ]
      : [
          ["All plugins", `${base}/`],
          ["Developers", `${base}/developers`],
          ["Help", "https://maktaba.tv/help/"],
        ];
  const a = ([t, h]: [string, string]) =>
    `<a href="${esc(h)}" style="color:${ON_NAVY_MUTED};text-decoration:none;white-space:nowrap">${esc(t)}</a>`;
  return `<span dir="${lang === "ar" ? "rtl" : "ltr"}" style="font-size:13px;line-height:20px">${links.map(a).join(`<span style="color:${BRASS};padding:0 8px">·</span>`)}</span>`;
}

/** A template's text as HTML: the words escaped, each param isolated in <bdi> so a Latin id or
 * version keeps its own order inside Arabic text. */
const fillHtml = (t: string, p: Record<string, string>) =>
  esc(t)
    // params side by side ("{plugin} {version}") are one Latin run: one <bdi>, so Arabic keeps their order
    .replace(/\{(\w+)\}((?: \{\w+\})+)/g, (m: string) => `{${m.replace(/[{}]/g, "").split(" ").join("\u0001")}}`)
    .replace(/\{([\w\u0001]+)\}/g, (_, k: string) => {
      const v = k
        .split("\u0001")
        .map((x) => p[x])
        .filter((x) => x !== undefined)
        .join(" ");
      return v === "" ? "" : `<bdi>${esc(v)}</bdi>`;
    });

function half(lang: "en" | "ar", h: Half, p: Record<string, string>, button: { label: string; href: string } | null): string {
  const dir = lang === "ar" ? "rtl" : "ltr";
  const face = lang === "ar" ? SERIF_AR : SERIF_EN;
  const para = (t: string) => `<p style="margin:0 0 16px;overflow-wrap:anywhere">${fillHtml(t, p)}</p>`;
  let out = `<div lang="${lang}" dir="${dir}" style="text-align:start">`;
  out += `<h1 style="font-family:${face};font-size:24px;line-height:32px;font-weight:700;margin:0 0 16px;color:${INK};overflow-wrap:anywhere">${fillHtml(h.subject, p)}</h1>`;
  out += h.before.map(para).join("");
  if (button) {
    const u = esc(button.href);
    out +=
      `<p style="margin:24px 0"><a href="${u}" style="display:inline-block;max-width:100%;box-sizing:border-box;padding:12px 22px;border-radius:8px;background:${BRASS};color:${ON_BRASS};text-decoration:none;font-weight:600">${esc(button.label)}</a></p>` +
      `<p dir="ltr" style="margin:0 0 16px;font-size:13px;color:${MUTED};word-break:break-all;text-align:${lang === "ar" ? "right" : "left"}">${u}</p>`;
  }
  out += (h.after ?? []).map(para).join("");
  return out + `</div>`;
}

/** The params in one language: review.ts sends a submission's decision as English words
 * ("approved", "rejected (<reasons>)", "a question from the reviewer"); Arabic gets its own. */
function paramsIn(lang: "en" | "ar", p: Record<string, string>): Record<string, string> {
  if (lang === "en" || p.decision === undefined) return p;
  const d = p.decision;
  const ar =
    d === "approved"
      ? "تمت الموافقة عليه"
      : d.startsWith("rejected")
        ? `رُفض${d.slice("rejected".length)}`
        : d === "a question from the reviewer"
          ? "للمراجع سؤال عنه"
          : d;
  return { ...p, decision: ar };
}

/** The message's subject, plain text and HTML, English then Arabic. `origin` is the store's (STORE_ORIGIN). */
export function render(m: Mail, origin: string = STORE): { subject: string; text: string; html: string } {
  const w = WORDS[m.template];
  const p = m.params;
  const href = w.button ? (w.button.link ? (p[w.button.link] ?? "") : origin.replace(/\/$/, "") + (w.button.path ?? "")) : "";
  const btn = (lang: "en" | "ar") => (w.button && href ? { label: w.button[lang], href } : null);
  const plain = (lang: "en" | "ar") => {
    const h = w[lang];
    const b = btn(lang);
    return [...h.before, ...(b ? [`${b.label}:\n${b.href}`] : []), ...(h.after ?? [])].map((t) => fill(t, paramsIn(lang, p))).join("\n\n");
  };
  const subject = `${fill(w.en.subject, p)} / ${fill(w.ar.subject, paramsIn("ar", p))}`;
  const text = `${plain("en")}\n\n———\n\n${plain("ar")}\n\n— Maktaba Plugins / إضافات مكتبة\n`;
  const base = origin.replace(/\/$/, "");
  const html =
    `<!doctype html><html lang="en"><head><meta charset="utf-8">` +
    `<meta name="viewport" content="width=device-width,initial-scale=1"><meta name="color-scheme" content="light only">` +
    `<style>@media (max-width:520px){.col{display:block!important;width:auto!important;text-align:left!important}.col-ar{text-align:right!important;padding-top:0!important}.pad{padding-left:18px!important;padding-right:18px!important}}</style>` +
    `<title>${esc(subject)}</title></head>` +
    `<body style="margin:0;padding:24px 12px;background:${CREAM};color:${INK};font-family:-apple-system,'Segoe UI',Tahoma,Arial,sans-serif;font-size:16px;line-height:1.6">` +
    `<div style="width:100%;max-width:560px;box-sizing:border-box;margin:0 auto;background:#FFFFFF;border:1px solid ${RULE};border-radius:12px;overflow:hidden">` +
    `<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="table-layout:fixed;background:${NAVY};border-bottom:3px solid ${BRASS}"><tr>` +
    `<td class="col" style="padding:18px 28px 14px" align="left" valign="top">${wordmark("en")}<br>${nav("en", base)}</td>` +
    `<td class="col col-ar" style="padding:18px 28px 14px" align="right" valign="top" dir="rtl">${wordmark("ar")}<br>${nav("ar", base)}</td></tr></table>` +
    `<div class="pad" style="padding:28px 28px 12px">${half("en", w.en, p, btn("en"))}` +
    `<hr style="border:0;border-top:1px solid ${RULE};margin:12px 0 28px">${half("ar", w.ar, paramsIn("ar", p), btn("ar"))}</div>` +
    `<p style="margin:0;padding:16px 28px;background:${CREAM};border-top:1px solid ${RULE};font-size:13px;color:${MUTED}">` +
    `<a href="${STORE}" style="color:${MUTED}">plugins.maktaba.tv</a> · Maktaba Plugins · <span dir="rtl">إضافات مكتبة</span></p>` +
    `</div></body></html>`;
  return { subject, text, html };
}

export async function sendMail(env: Env, m: Mail): Promise<void> {
  await env.Q_MAIL.send(m);
}

/** The `store-mail` queue's consumer. */
export async function deliver(env: Env, m: Mail): Promise<void> {
  const { subject, text, html } = render(m, env.STORE_ORIGIN);
  if (env.MAIL_PROVIDER === "outbox") {
    await env.PRIVATE.put(
      `mail-outbox/${Date.now()}-${crypto.randomUUID()}.json`,
      JSON.stringify({ to: m.to, template: m.template, params: m.params, subject, text }),
    );
    return;
  }
  if (env.MAIL_PROVIDER === "resend") {
    if (!env.MAIL_API_KEY) throw new Error("MAIL_API_KEY is not set");
    const r = await fetch("https://api.resend.com/emails", {
      method: "POST",
      headers: {
        "Content-Type": "application/json",
        Accept: "application/json",
        Authorization: `Bearer ${env.MAIL_API_KEY}`,
        "User-Agent": "maktaba-store/1",
      },
      body: JSON.stringify({ from: env.MAIL_FROM, to: [m.to], subject, text, html }),
    });
    if (!r.ok) throw new Error(`the mail provider answered ${r.status}`);
    return;
  }
  if (env.MAIL_PROVIDER === "postmark") {
    if (!env.MAIL_API_KEY) throw new Error("MAIL_API_KEY is not set");
    const r = await fetch("https://api.postmarkapp.com/email", {
      method: "POST",
      headers: { "Content-Type": "application/json", Accept: "application/json", "X-Postmark-Server-Token": env.MAIL_API_KEY },
      body: JSON.stringify({ From: env.MAIL_FROM, To: m.to, Subject: subject, TextBody: text, HtmlBody: html, MessageStream: "outbound" }),
    });
    if (!r.ok) throw new Error(`the mail provider answered ${r.status}`);
    return;
  }
  throw new Error(`unsupported MAIL_PROVIDER: ${String(env.MAIL_PROVIDER)}`);
}
