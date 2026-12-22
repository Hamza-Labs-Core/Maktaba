import { afterEach, describe, expect, it } from "vitest";
import type { Env } from "../../web/env";
import { deliver, render, type Mail } from "../../web/mail";
import { E } from "./helpers";

const SAMPLE: Mail = {
  to: "dev@example.test",
  template: "verify_email",
  params: { link: "https://plugins.maktaba.tv/verify?token=abc" },
};

const origFetch = globalThis.fetch;

afterEach(() => {
  globalThis.fetch = origFetch;
});

function envWith(overrides: Partial<Env>): Env {
  return { ...(E as unknown as Env), ...overrides };
}

describe("store mail rendering and delivery", () => {
  it("renders subject, text and HTML in English and Arabic with interpolated params", () => {
    const out = render(SAMPLE);
    expect(out.subject).toBe("Confirm your email for Maktaba Plugins / أكّد بريدك في إضافات مكتبة");
    expect(out.text).toContain("Confirm your email:\nhttps://plugins.maktaba.tv/verify?token=abc");
    expect(out.text).toContain("أكّد بريدك:\nhttps://plugins.maktaba.tv/verify?token=abc");
    expect(out.text).toContain("— Maktaba Plugins / إضافات مكتبة");
    // the HTML: one layout, both languages, the link as a button in each, nothing loaded
    expect(out.html).toMatch(/^<!doctype html>/);
    expect(out.html).toContain('<div lang="ar" dir="rtl"');
    expect(out.html.match(/href="https:\/\/plugins\.maktaba\.tv\/verify\?token=abc"/g)).toHaveLength(2);
    expect(out.html).not.toMatch(/<img|<link|<script|src=/);
  });

  it("escapes params in the HTML and points store-path buttons at the store's origin", () => {
    const out = render(
      { to: "x@example.test", template: "submission_decided", params: { plugin: "<b>x</b>", version: "1.0.0", decision: "approved" } },
      "https://store.example.test/",
    );
    expect(out.html).toContain("&lt;b&gt;x&lt;/b&gt;");
    expect(out.html).not.toContain("<b>x</b>");
    expect(out.html).toContain('href="https://store.example.test/developers"');
    // a message with no action has no button
    expect(render({ to: "x", template: "report_resolved", params: { outcome: "done" } }).html).not.toContain(
      "background:#E3B252;color:#1A1408",
    );
    // every message carries the site's links in its header, in both languages
    expect(out.html).toContain('href="https://store.example.test/developers"');
    expect(out.html).toContain('href="https://maktaba.tv/ar/help/"');
  });

  it("says a submission's decision in Arabic in the Arabic half", () => {
    const out = render({
      to: "x",
      template: "submission_decided",
      params: { plugin: "p.x", version: "1.0.0", decision: "rejected (asks_too_much)" },
    });
    expect(out.subject).toContain("p.x 1.0.0: rejected (asks_too_much)");
    expect(out.subject).toContain("رُفض (asks_too_much)");
    expect(out.html).toContain("رُفض (asks_too_much)");
    expect(
      render({ to: "x", template: "submission_decided", params: { plugin: "p.x", version: "1.0.0", decision: "approved" } }).text,
    ).toContain("تمت الموافقة عليه");
  });

  it("delivers via Resend with Bearer auth, expected headers, and payload", async () => {
    const calls: Array<{ url: string; init: RequestInit | undefined }> = [];
    globalThis.fetch = (async (input: RequestInfo | URL, init?: RequestInit) => {
      calls.push({ url: String(input), init });
      return new Response(JSON.stringify({ id: "re_msg_1" }), { status: 200 });
    }) as typeof fetch;

    await deliver(
      envWith({
        MAIL_PROVIDER: "resend",
        MAIL_API_KEY: "re_test_key_123",
        MAIL_FROM: "Maktaba Plugins <no-reply@plugins.maktaba.tv>",
      }),
      SAMPLE,
    );

    expect(calls).toHaveLength(1);
    const call = calls[0]!;
    expect(call.url).toBe("https://api.resend.com/emails");
    expect(call.init?.method).toBe("POST");
    expect(call.init?.headers).toEqual({
      "Content-Type": "application/json",
      Accept: "application/json",
      Authorization: "Bearer re_test_key_123",
      "User-Agent": "maktaba-store/1",
    });
    const rendered = render(SAMPLE, E.STORE_ORIGIN);
    expect(JSON.parse(String(call.init?.body))).toEqual({
      from: "Maktaba Plugins <no-reply@plugins.maktaba.tv>",
      to: [SAMPLE.to],
      subject: rendered.subject,
      text: rendered.text,
      html: rendered.html,
    });
  });

  it("fails Resend delivery when MAIL_API_KEY is missing or HTTP status is non-2xx", async () => {
    let called = 0;
    globalThis.fetch = (async () => {
      called++;
      return new Response("rate limited", { status: 429 });
    }) as typeof fetch;

    await expect(deliver(envWith({ MAIL_PROVIDER: "resend", MAIL_API_KEY: undefined }), SAMPLE)).rejects.toThrow("MAIL_API_KEY is not set");
    expect(called).toBe(0);

    await expect(deliver(envWith({ MAIL_PROVIDER: "resend", MAIL_API_KEY: "re_test_key_123" }), SAMPLE)).rejects.toThrow("429");
    expect(called).toBe(1);
  });

  it("delivers via Postmark with expected header, body, and error handling", async () => {
    const calls: Array<{ url: string; init: RequestInit | undefined }> = [];
    globalThis.fetch = (async (input: RequestInfo | URL, init?: RequestInit) => {
      calls.push({ url: String(input), init });
      return new Response(JSON.stringify({ MessageID: "pm_1" }), { status: 200 });
    }) as typeof fetch;

    await deliver(
      envWith({
        MAIL_PROVIDER: "postmark",
        MAIL_API_KEY: "pm_test_token",
        MAIL_FROM: "Maktaba Plugins <no-reply@plugins.maktaba.tv>",
      }),
      SAMPLE,
    );

    expect(calls).toHaveLength(1);
    const call = calls[0]!;
    expect(call.url).toBe("https://api.postmarkapp.com/email");
    expect(call.init?.method).toBe("POST");
    expect(call.init?.headers).toEqual({
      "Content-Type": "application/json",
      Accept: "application/json",
      "X-Postmark-Server-Token": "pm_test_token",
    });
    const rendered = render(SAMPLE, E.STORE_ORIGIN);
    expect(JSON.parse(String(call.init?.body))).toEqual({
      From: "Maktaba Plugins <no-reply@plugins.maktaba.tv>",
      To: SAMPLE.to,
      Subject: rendered.subject,
      TextBody: rendered.text,
      HtmlBody: rendered.html,
      MessageStream: "outbound",
    });

    await expect(deliver(envWith({ MAIL_PROVIDER: "postmark", MAIL_API_KEY: undefined }), SAMPLE)).rejects.toThrow(
      "MAIL_API_KEY is not set",
    );

    globalThis.fetch = (async () => new Response("server error", { status: 502 })) as typeof fetch;
    await expect(deliver(envWith({ MAIL_PROVIDER: "postmark", MAIL_API_KEY: "pm_test_token" }), SAMPLE)).rejects.toThrow("502");
  });

  it("writes JSON to PRIVATE bucket when MAIL_PROVIDER is outbox", async () => {
    let called = 0;
    globalThis.fetch = (async () => {
      called++;
      return new Response(null, { status: 200 });
    }) as typeof fetch;

    const recipient = `outbox-${crypto.randomUUID()}@example.test`;
    const mail: Mail = { ...SAMPLE, to: recipient };
    await deliver(envWith({ MAIL_PROVIDER: "outbox", MAIL_API_KEY: undefined }), mail);

    expect(called).toBe(0);
    const listed = await E.PRIVATE.list({ prefix: "mail-outbox/" });
    const records = await Promise.all(
      listed.objects.map(async (o) => JSON.parse(await (await E.PRIVATE.get(o.key))!.text()) as Record<string, unknown>),
    );
    const saved = records.find((r) => r.to === recipient);
    const rendered = render(mail, E.STORE_ORIGIN);
    expect(saved).toEqual({
      to: recipient,
      template: mail.template,
      params: mail.params,
      subject: rendered.subject,
      text: rendered.text,
    });
  });

  it("throws on an unsupported MAIL_PROVIDER without calling fetch", async () => {
    let called = 0;
    globalThis.fetch = (async () => {
      called++;
      return new Response(null, { status: 200 });
    }) as typeof fetch;

    await expect(deliver(envWith({ MAIL_PROVIDER: "sendgrid" as Env["MAIL_PROVIDER"], MAIL_API_KEY: "sg_test" }), SAMPLE)).rejects.toThrow(
      "unsupported MAIL_PROVIDER: sendgrid",
    );
    expect(called).toBe(0);
  });
});
