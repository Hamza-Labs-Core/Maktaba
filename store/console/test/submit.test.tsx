// The submit page and a submission's page (stories 54.15 §8, 54.16 §1), in English and Arabic:
// what is read from the files, the request, both uploads, an upload that stops and goes on, and
// each check's result in words.
import { zstdCompressSync } from "node:zlib";
import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { App } from "../src/App";
import { CHECK_GUIDANCE } from "../src/guidance";
import { WORDS } from "../src/i18n";
import { readHead } from "../src/package";

const ME = {
  id: "a_1",
  email: "dev@example.com",
  email_verified: true,
  display_name: "Dev",
  locale: "en",
  roles: ["developer"],
  factors: [{ id: "f_1", kind: "totp", name: "Authenticator", added: "2026-11-01T00:00:00Z", last_used: null }],
  sessions: [],
};

type Answer = [number, unknown];
let calls: { key: string; body: unknown }[];
function serve(routes: Record<string, (body: any) => Answer>) {
  calls = [];
  vi.stubGlobal("fetch", async (path: string, init?: RequestInit) => {
    const key = `${init?.method ?? "GET"} ${path}`;
    const body = init?.body ? JSON.parse(String(init.body)) : undefined;
    calls.push({ key, body });
    const [status, answer] = (routes[key] ?? (() => [404, { error: "not_found" }] as Answer))(body);
    return new Response(JSON.stringify(answer), { status, headers: { "Content-Type": "application/json" } });
  });
}

/** The PUTs to the bucket: each answers the next status of its URL (200 when none is left). */
let puts: { url: string; type: string; size: number }[];
let putAnswers: Record<string, number[]>;
class FakeXHR {
  upload: { onprogress?: (e: unknown) => void } = {};
  onload?: () => void;
  onerror?: () => void;
  status = 0;
  url = "";
  type = "";
  open(_m: string, url: string) {
    this.url = url;
  }
  setRequestHeader(k: string, v: string) {
    if (k.toLowerCase() !== "content-type") throw new Error(`the bucket's CORS rule does not allow ${k}`);
    this.type = v;
  }
  send(f: Blob) {
    puts.push({ url: this.url, type: this.type, size: f.size });
    this.upload.onprogress?.({ lengthComputable: true, loaded: f.size / 2, total: f.size });
    this.status = putAnswers[this.url]?.shift() ?? 200;
    setTimeout(() => (this.status ? this.onload?.() : this.onerror?.()), 0);
  }
}

function tar(files: Record<string, string>): Uint8Array {
  const out: Buffer[] = [];
  for (const [name, text] of Object.entries(files)) {
    const body = Buffer.from(text);
    const h = Buffer.alloc(512);
    h.write(name, 0);
    h.write(body.length.toString(8).padStart(11, "0"), 124);
    h.write("ustar", 257);
    out.push(h, body, Buffer.alloc((512 - (body.length % 512)) % 512));
  }
  return Buffer.concat([...out, Buffer.alloc(1024)]);
}

const manifest = (range = ">=0.3.84, <1.0.0") => `id = "dev.example.hello"\nversion = "1.2.0"\nmaktaba = "${range}"\n`;

/** jsdom's File has no arrayBuffer on some versions: Node's bytes behind it. */
function file(name: string, bytes: Uint8Array): File {
  const f = new File([bytes as BlobPart], name);
  const give = (b: Uint8Array) => async () => b.buffer.slice(b.byteOffset, b.byteOffset + b.byteLength) as ArrayBuffer;
  f.arrayBuffer = give(bytes);
  f.slice = (a = 0, z = bytes.length) => ({ arrayBuffer: give(bytes.subarray(a, z)) }) as Blob;
  return f;
}
const packed = (files: Record<string, string>) => file("hello.mkplugin", zstdCompressSync(tar(files)));
const SIGNED = () => packed({ "manifest.toml": manifest(), "files.json": "{}", "signatures/developer.sig": "{}", "plugin.wasm": "x" });
const SOURCE = () => file("source.tar.zst", zstdCompressSync(tar({ "Cargo.toml": "[package]" })));

const w = (lang: "en" | "ar", k: string) => (WORDS[lang] as Record<string, string>)[k]!;

const DEV = {
  developer: { agreement_version: 1, status: "active" },
  agreement_current: 1,
  keys: [{ id: "0".repeat(32), added: "2026-11-01T00:00:00Z", revoked_at: null, suspended_at: null }],
  prefixes: [{ prefix: "dev.example", kind: "dns", token: "t", verified_at: "2026-11-01T00:00:00Z", lapsed_at: null }],
  plugins: [],
  submissions: [],
};

const next = async (lang: "en" | "ar") => act(async () => fireEvent.click(button(lang, "portal.submit.continue")));

/** The package step: the file, then on to the source. */
async function pickPackage(lang: "en" | "ar", pkg: File) {
  await screen.findByRole("heading", { name: w(lang, "portal.step.package") });
  await act(async () => fireEvent.change(screen.getByLabelText(w(lang, "dev.submit.package")), { target: { files: [pkg] } }));
}

/** Every step up to the review: package, source, notes. */
async function fill(lang: "en" | "ar", pkg: File, src = SOURCE()) {
  await screen.findByRole("heading", { level: 1, name: w(lang, "dev.submit.title") });
  await pickPackage(lang, pkg);
  await next(lang);
  await act(async () => fireEvent.change(await screen.findByLabelText(w(lang, "dev.submit.source")), { target: { files: [src] } }));
  await next(lang);
  fireEvent.change(await screen.findByLabelText(w(lang, "dev.submit.notes.en")), { target: { value: "First version" } });
  fireEvent.change(screen.getByLabelText(w(lang, "dev.submit.notes.ar")), { target: { value: "الإصدار الأول" } });
  await next(lang);
  await screen.findByRole("heading", { name: w(lang, "portal.step.review") });
}
const button = (lang: "en" | "ar", k: string) => screen.getByRole("button", { name: w(lang, k) }) as HTMLButtonElement;

const CHECKING = { id: "s_1", plugin: "dev.example.hello", version: "1.2.0", status: "checking", decision: "", reasons: "[]", notes: "", question: "", report: null };
const UPLOAD = { package: "https://bucket.example/p?sig=1", source: "https://bucket.example/s?sig=2" };

beforeEach(() => {
  const m = new Map<string, string>();
  vi.stubGlobal("localStorage", {
    getItem: (k: string) => m.get(k) ?? null,
    setItem: (k: string, v: string) => void m.set(k, v),
    removeItem: (k: string) => void m.delete(k),
  });
  puts = [];
  putAnswers = {};
  vi.stubGlobal("XMLHttpRequest", FakeXHR);
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe("a package's head", () => {
  it("gives the id, version, signature and upper bound", async () => {
    expect(await readHead(SIGNED())).toEqual({ id: "dev.example.hello", version: "1.2.0", signed: true, bounded: true });
    // a third file larger than what is read, in place of the signature
    const big = packed({ "manifest.toml": manifest(">=0.3.84"), "files.json": "{}", "plugin.wasm": "x".repeat(5 << 20) });
    expect(await readHead(big)).toEqual({ id: "dev.example.hello", version: "1.2.0", signed: false, bounded: false });
  });

  it("is null for a file that is no package", async () => {
    expect(await readHead(file("a.zip", Buffer.from("PK not a package")))).toBeNull();
    expect(await readHead(packed({ "Cargo.toml": "[package]" }))).toBeNull();
    expect(await readHead(packed({ "manifest.toml": "id = " }))).toBeNull();
  });
});

describe("the submit page", () => {
  for (const lang of ["en", "ar"] as const) {
    it(`${lang}: confirms it's you, sends both files, starts the checks and shows them`, async () => {
      localStorage.setItem("mks:lang", lang);
      let confirmed = false;
      serve({
        "GET /v1/me": () => [200, ME],
        "GET /v1/developers/me": () => [200, DEV],
        "POST /v1/submissions": () => (confirmed ? [201, { id: "s_1", upload: UPLOAD }] : [401, { error: "reauth_required" }]),
        "POST /v1/reauth": () => ((confirmed = true), [200, {}]),
        "POST /v1/submissions/s_1/uploaded": () => [200, { id: "s_1", status: "checking" }],
        "GET /v1/submissions/s_1": () => [200, CHECKING],
      });
      render(<App path="/developers/submit" />);
      const pkg = SIGNED();
      await screen.findByRole("heading", { level: 1, name: w(lang, "dev.submit.title") });
      await pickPackage(lang, pkg);
      expect(document.documentElement.dir).toBe(lang === "ar" ? "rtl" : "ltr");
      const id = screen.getByLabelText(w(lang, "dev.submit.id")) as HTMLInputElement;
      expect([id.value, id.dir, id.readOnly]).toEqual(["dev.example.hello", "ltr", true]);
      await next(lang);
      await act(async () => fireEvent.change(await screen.findByLabelText(w(lang, "dev.submit.source")), { target: { files: [SOURCE()] } }));
      await next(lang);
      expect(((await screen.findByLabelText(w(lang, "dev.submit.notes.ar"))) as HTMLElement).dir).toBe("rtl");
      fireEvent.change(screen.getByLabelText(w(lang, "dev.submit.notes.en")), { target: { value: "First version" } });
      fireEvent.change(screen.getByLabelText(w(lang, "dev.submit.notes.ar")), { target: { value: "الإصدار الأول" } });
      await next(lang);
      // the review shows both notes and the files before anything is sent
      expect(await screen.findByText("الإصدار الأول")).toBeTruthy();
      expect(calls.some((c) => c.key === "POST /v1/submissions")).toBe(false);
      await act(async () => fireEvent.click(button(lang, "dev.submit.send")));
      fireEvent.change(await screen.findByLabelText(w(lang, "reauth.code")), { target: { value: "123456" } });
      await act(async () => fireEvent.click(button(lang, "reauth.confirm")));
      expect(await screen.findByText(w(lang, "pill.checking"))).toBeTruthy();
      expect(screen.getByText(w(lang, "dev.sub.checking"))).toBeTruthy();
      // the submission's page says it was submitted, once
      expect(screen.getByText(w(lang, "portal.submit.done").replace("{id}", "dev.example.hello").replace("{version}", "1.2.0"))).toBeTruthy();
      const digest = Buffer.from(await crypto.subtle.digest("SHA-256", await pkg.arrayBuffer())).toString("hex");
      expect(calls.filter((c) => c.key === "POST /v1/submissions").at(-1)!.body).toEqual({
        plugin_id: "dev.example.hello",
        version: "1.2.0",
        package_sha256: digest,
        package_size: pkg.size,
        source_size: SOURCE().size,
        notes_en: "First version",
        notes_ar: "الإصدار الأول",
      });
      expect(puts.map((p) => [p.url, p.type])).toEqual([
        [UPLOAD.package, "application/octet-stream"],
        [UPLOAD.source, "application/octet-stream"],
      ]);
    });
  }

  it("an upload that stops goes on from the file that did not arrive", async () => {
    serve({
      "GET /v1/me": () => [200, ME],
        "GET /v1/developers/me": () => [200, DEV],
      "POST /v1/submissions": () => [201, { id: "s_1", upload: UPLOAD }],
      "POST /v1/submissions/s_1/uploaded": () => [200, {}],
      "GET /v1/submissions/s_1": () => [200, CHECKING],
    });
    putAnswers = { [UPLOAD.source]: [0] };
    render(<App path="/developers/submit" />);
    await fill("en", SIGNED());
    await act(async () => fireEvent.click(button("en", "dev.submit.send")));
    expect(await screen.findByText(w("en", "error.upload_failed"))).toBeTruthy();
    expect((screen.getByLabelText(w("en", "dev.submit.sending.package")) as HTMLProgressElement).value).toBe(1);
    expect(calls.some((c) => c.key.endsWith("/uploaded"))).toBe(false);
    await act(async () => fireEvent.click(button("en", "dev.submit.again")));
    expect(await screen.findByText(w("en", "pill.checking"))).toBeTruthy();
    expect(puts.map((p) => p.url)).toEqual([UPLOAD.package, UPLOAD.source, UPLOAD.source]);
  });

  it("files the store found damaged are both sent again", async () => {
    const said: Answer[] = [[400, { error: "upload_digest" }], [200, {}]];
    serve({
      "GET /v1/me": () => [200, ME],
        "GET /v1/developers/me": () => [200, DEV],
      "POST /v1/submissions": () => [201, { id: "s_1", upload: UPLOAD }],
      "POST /v1/submissions/s_1/uploaded": () => said.shift()!,
      "GET /v1/submissions/s_1": () => [200, CHECKING],
    });
    render(<App path="/developers/submit" />);
    await fill("en", SIGNED());
    await act(async () => fireEvent.click(button("en", "dev.submit.send")));
    expect(await screen.findByText(w("en", "error.upload_digest"))).toBeTruthy();
    await act(async () => fireEvent.click(button("en", "dev.submit.again")));
    expect(await screen.findByText(w("en", "pill.checking"))).toBeTruthy();
    expect(puts).toHaveLength(4);
  });

  it("the steps: each once, numbered once, the current one marked; a step count with a bar for a narrow column", async () => {
    serve({ "GET /v1/me": () => [200, ME], "GET /v1/developers/me": () => [200, DEV] });
    render(<App path="/developers/submit" />);
    await screen.findByRole("heading", { name: w("en", "portal.step.package") });
    const steps = screen.getByRole("list", { name: w("en", "portal.submit.steps") });
    expect(steps.className).toBe("wizard");
    const items = [...steps.querySelectorAll(":scope > li")];
    expect(items.map((li) => li.querySelector(".s-num")!.textContent)).toEqual(["1", "2", "3", "4", "5"]);
    expect(items.map((li) => li.querySelector(".s-label")!.textContent)).toEqual(
      ["package", "source", "notes", "review", "sending"].map((k) => w("en", `portal.step.${k}`)),
    );
    expect(items.map((li) => li.getAttribute("aria-current"))).toEqual(["step", null, null, null, null]);
    const bar = screen.getByRole("progressbar", { name: w("en", "portal.submit.steps") });
    expect(bar.getAttribute("aria-valuenow")).toBe("1");
    expect(bar.getAttribute("aria-valuetext")).toBe(w("en", "portal.step.of").replace("{n}", "1").replace("{total}", "5"));
    await pickPackage("en", SIGNED());
    await next("en");
    expect(steps.querySelector('[aria-current="step"] .s-label')!.textContent).toBe(w("en", "portal.step.source"));
    expect(steps.querySelector(".s-done .s-num")!.textContent).toBe("✓");
    expect(bar.getAttribute("aria-valuenow")).toBe("2");
  });

  it("an unsigned package, one with no upper bound and a source that is no archive do not go on", async () => {
    serve({ "GET /v1/me": () => [200, ME], "GET /v1/developers/me": () => [200, DEV] });
    render(<App path="/developers/submit" />);
    await pickPackage("en", packed({ "manifest.toml": manifest(), "files.json": "{}", "plugin.wasm": "x" }));
    expect(screen.getByText(w("en", "dev.submit.package.unsigned"))).toBeTruthy();
    await next("en");
    // still the package step
    expect(screen.getByRole("heading", { name: w("en", "portal.step.package") })).toBeTruthy();
    await act(async () =>
      fireEvent.change(screen.getByLabelText(w("en", "dev.submit.package")), {
        target: { files: [packed({ "manifest.toml": manifest(">=0.3.84"), "files.json": "{}", "signatures/developer.sig": "{}" })] },
      }),
    );
    expect(screen.getByText(w("en", "dev.submit.package.unbounded"))).toBeTruthy();
    await act(async () => fireEvent.change(screen.getByLabelText(w("en", "dev.submit.package")), { target: { files: [SIGNED()] } }));
    await next("en");
    await act(async () => fireEvent.change(await screen.findByLabelText(w("en", "dev.submit.source")), { target: { files: [file("source.zip", Buffer.from("PK\u0003\u0004"))] } }));
    expect(screen.getByText(w("en", "dev.submit.source.kind"))).toBeTruthy();
    await next("en");
    expect(screen.getByRole("heading", { name: w("en", "portal.step.source") })).toBeTruthy();
    await act(async () => fireEvent.change(screen.getByLabelText(w("en", "dev.submit.source")), { target: { files: [SOURCE()] } }));
    await next("en");
    // notes in one language only: it says what is missing
    fireEvent.change(await screen.findByLabelText(w("en", "dev.submit.notes.en")), { target: { value: "Only English" } });
    await next("en");
    expect(screen.getByText(w("en", "portal.submit.need_notes"))).toBeTruthy();
    fireEvent.change(screen.getByLabelText(w("en", "dev.submit.notes.ar")), { target: { value: "بالعربية" } });
    await next("en");
    expect(button("en", "dev.submit.send").disabled).toBe(false);
  });

  it("a dropped package is read as a chosen one", async () => {
    serve({ "GET /v1/me": () => [200, ME], "GET /v1/developers/me": () => [200, DEV] });
    render(<App path="/developers/submit" />);
    await screen.findByRole("heading", { name: w("en", "portal.step.package") });
    const zone = screen.getByLabelText(w("en", "dev.submit.package")).closest(".drop")!;
    await act(async () => fireEvent.drop(zone, { dataTransfer: { files: [SIGNED()] } }));
    await waitFor(() => expect((screen.getByLabelText(w("en", "dev.submit.id")) as HTMLInputElement).value).toBe("dev.example.hello"));
  });

  it("a version already submitted, or an id under no verified prefix, is said before anything is sent", async () => {
    serve({
      "GET /v1/me": () => [200, ME],
      "GET /v1/developers/me": () => [
        200,
        { ...DEV, prefixes: [], submissions: [{ id: "s_0", plugin: "dev.example.hello", version: "1.2.0", status: "rejected", created: "2026-11-01T00:00:00Z" }] },
      ],
    });
    render(<App path="/developers/submit" />);
    await pickPackage("en", SIGNED());
    expect(await screen.findByText(w("en", "error.version_exists"))).toBeTruthy();
    expect(screen.getByText(w("en", "portal.submit.not_covered"))).toBeTruthy();
    // the setup is not finished: the page says so
    expect(screen.getByText(w("en", "portal.submit.setup"))).toBeTruthy();
  });

  it("a package that cannot be read asks for its id and version; the store's refusal is shown", async () => {
    serve({ "GET /v1/me": () => [200, ME], "GET /v1/developers/me": () => [200, DEV], "POST /v1/submissions": () => [409, { error: "version_exists" }] });
    render(<App path="/developers/submit" />);
    await pickPackage("en", file("x.mkplugin", Buffer.from("not a package")));
    expect(screen.getAllByText(w("en", "dev.submit.package.unread")).length).toBeGreaterThan(0);
    await next("en");
    expect(screen.getByText(w("en", "portal.submit.need_id"))).toBeTruthy();
    fireEvent.change(screen.getByLabelText(w("en", "dev.submit.id")), { target: { value: "dev.example.hello" } });
    fireEvent.change(screen.getByLabelText(w("en", "dev.submit.version")), { target: { value: "1.2" } });
    await next("en");
    expect(screen.getByText(w("en", "error.version_invalid"))).toBeTruthy();
    fireEvent.change(screen.getByLabelText(w("en", "dev.submit.version")), { target: { value: "1.2.0" } });
    await next("en");
    await act(async () => fireEvent.change(await screen.findByLabelText(w("en", "dev.submit.source")), { target: { files: [SOURCE()] } }));
    await next("en");
    fireEvent.change(await screen.findByLabelText(w("en", "dev.submit.notes.en")), { target: { value: "First version" } });
    fireEvent.change(screen.getByLabelText(w("en", "dev.submit.notes.ar")), { target: { value: "الإصدار الأول" } });
    await next("en");
    await act(async () => fireEvent.click(button("en", "dev.submit.send")));
    expect(await screen.findByText(w("en", "error.version_exists"))).toBeTruthy();
    expect(puts).toHaveLength(0);
  });
});

describe("a submission's page", () => {
  const REPORT = {
    checks: [
      { id: "C1", result: "pass" },
      { id: "C3", result: "block", code: "manifest_bad_range", detail: "maktaba: not a range" },
      { id: "C10", result: "warn", code: "rebuild_differs", detail: "rebuilt abc, package def" },
      { id: "C12", result: "block", code: "flow_cycle", detail: "a cycle", detail_ar: "حلقة" },
    ],
    runner: { c10: { toolchain: "rustc 1.100.1 (abc 2026-11-01)" } },
  };

  for (const lang of ["en", "ar"] as const) {
    it(`${lang}: each check's result and what its code means`, async () => {
      localStorage.setItem("mks:lang", lang);
      serve({
        "GET /v1/me": () => [200, ME],
        "GET /v1/developers/me": () => [200, DEV],
        "GET /v1/submissions/s_1": () => [
          200,
          { ...CHECKING, status: "rejected", decision: "blocked", reasons: '["manifest_bad_range"]', report: REPORT },
        ],
      });
      render(<App path="/developers/submissions/s_1" />);
      expect(await screen.findByText(w(lang, "pill.rejected"))).toBeTruthy();
      for (const k of ["check.C1", "check.C3", "check.C10", "check.C12", "result.pass", "result.warn"])
        expect(screen.getAllByText(w(lang, k)).length, k).toBeGreaterThan(0);
      // each code in plain words (its own, or its family's), with what to do about it
      for (const c of ["manifest_bad_range", "rebuild_differs", "flow_cycle"]) {
        const g = CHECK_GUIDANCE[c]![lang];
        const row = screen.getByText(g.label).closest("li")!;
        expect(row.textContent, c).toContain(g.todo);
      }
      expect(screen.getByText(/rustc 1\.100\.1/)).toBeTruthy();
      // a detail in Arabic is shown in Arabic; a build log stays left to right
      expect(screen.getByText(lang === "ar" ? "حلقة" : "a cycle")).toBeTruthy();
      expect(screen.getByText("rebuilt abc, package def").dir).toBe("ltr");
    });
  }

  it("a reviewer's question is answered, once it's confirmed to be you", async () => {
    let confirmed = false;
    let status = "asked";
    serve({
      "GET /v1/me": () => [200, ME],
        "GET /v1/developers/me": () => [200, DEV],
      "GET /v1/submissions/s_1": () => [200, { ...CHECKING, status, question: "Why the network?" }],
      "POST /v1/reauth": () => ((confirmed = true), [200, {}]),
      "POST /v1/submissions/s_1/answer": () => (confirmed ? ((status = "in_review"), [200, {}]) : [401, { error: "reauth_required" }]),
    });
    render(<App path="/developers/submissions/s_1" />);
    expect(await screen.findByText("Why the network?")).toBeTruthy();
    fireEvent.change(screen.getByLabelText(w("en", "dev.sub.answer")), { target: { value: "For posters" } });
    await act(async () => fireEvent.click(button("en", "dev.sub.send")));
    fireEvent.change(await screen.findByLabelText(w("en", "reauth.code")), { target: { value: "123456" } });
    await act(async () => fireEvent.click(button("en", "reauth.confirm")));
    await waitFor(() => expect(screen.getByText(w("en", "pill.in_review"))).toBeTruthy());
    expect(screen.getByText(w("en", "portal.sub.answered"))).toBeTruthy();
    expect(calls.filter((c) => c.key.endsWith("/answer")).at(-1)!.body).toEqual({ answer: "For posters" });
  });

  it("a rejection by a person shows the reasons and the notes", async () => {
    serve({
      "GET /v1/me": () => [200, ME],
        "GET /v1/developers/me": () => [200, DEV],
      "GET /v1/submissions/s_1": () => [
        200,
        { ...CHECKING, status: "rejected", decision: "rejected", reasons: '["asks_too_much"]', notes: "Drop the network." },
      ],
    });
    render(<App path="/developers/submissions/s_1" />);
    expect(await screen.findByText(w("en", "reason.asks_too_much"))).toBeTruthy();
    expect(screen.getByText("Drop the network.")).toBeTruthy();
  });

  it("the console lists each submission with a link to its page", async () => {
    serve({
      "GET /v1/me": () => [200, ME],
      "GET /v1/developers/me": () => [
        200,
        { developer: { agreement_version: 1, status: "active" }, agreement_current: 1, keys: [], prefixes: [], plugins: [], submissions: [CHECKING] },
      ],
      "GET /v1/submissions/s_1": () => [200, CHECKING],
    });
    render(<App path="/developers" />);
    fireEvent.click(await screen.findByRole("link", { name: "dev.example.hello 1.2.0" }));
    expect(await screen.findByText(w("en", "dev.sub.checking"))).toBeTruthy();
  });
});
