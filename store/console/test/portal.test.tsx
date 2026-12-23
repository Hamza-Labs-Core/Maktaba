// The developer portal (plugins.maktaba.tv/developers): the section nav, the overview's setup
// checklist, the lists' search, status filter and sort kept in the URL, a submission's timeline,
// keys and prefixes with re-auth, and the agreement. English and Arabic.
import { act, cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { App } from "../src/App";
import { WORDS } from "../src/i18n";
import { applyList, byNewest, byText, parseQuery } from "../src/lists";
import { matches, queryValue, readQuery } from "../src/query";
import { Pid, phaseOf, setupOf } from "../src/portal/kit";
import { parseKey } from "../src/portal/Keys";
import { checkGuidance, reasonGuidance } from "../src/guidance";
import { timelineOf } from "../src/portal/Submission";

/** An element's text as a screen reader has it: without what is hidden from one. */
const heard = (el: Element) => {
  const c = el.cloneNode(true) as Element;
  for (const x of c.querySelectorAll('[aria-hidden="true"]')) x.remove();
  return c.textContent;
};
const w = (lang: "en" | "ar", k: string) => (WORDS[lang] as Record<string, string>)[k]!;
const fill = (text: string, p: Record<string, string | number>) => text.replace(/\{(\w+)\}/g, (_, k: string) => String(p[k]));

const ME = {
  id: "a_1",
  email: "dev@maktaba.tv",
  email_verified: true,
  display_name: "Maktaba",
  locale: "en",
  roles: ["buyer", "developer"],
  factors: [{ id: "f_1", kind: "passkey", name: "MacBook", added: "2026-11-01T00:00:00Z", last_used: "2026-12-20T00:00:00Z" }],
  sessions: [{ id: "s1", created: "2026-11-01T00:00:00Z", last_seen: "2026-12-20T00:00:00Z", device: "Safari on macOS", current: true }],
};

const KEY = "3f9a1c2b4d5e6f708192a3b4c5d6e7f8";
const sub = (id: string, plugin: string, version: string, status: string, created: string, extra: Record<string, unknown> = {}) => ({
  id,
  plugin,
  version,
  status,
  decision: "",
  reasons: "[]",
  created,
  ...extra,
});
const DEV = {
  developer: { agreement_version: 1, status: "active" },
  agreement_current: 1,
  keys: [
    { id: KEY, added: "2026-11-02T00:00:00Z", revoked_at: null, suspended_at: null },
    { id: "0123456789abcdef0123456789abcdef", added: "2026-10-01T00:00:00Z", revoked_at: "2026-11-02T00:00:00Z", suspended_at: null },
  ],
  prefixes: [{ prefix: "tv.maktaba", kind: "maktaba", token: null, verified_at: "2026-11-01T00:00:00Z", lapsed_at: null }],
  plugins: [
    { id: "tv.maktaba.review", names: '{"en":"Review","ar":"المراجعة"}', status: "listed", live_version: "0.3.192", live_released: "2026-12-10T00:00:00Z" },
    { id: "tv.maktaba.classify", names: '{"en":"Classify"}', status: "listed", live_version: "0.3.191", live_released: "2026-12-01T00:00:00Z" },
    { id: "tv.maktaba.youtube", names: "{}", status: "draft", live_version: null, live_released: null },
  ],
  submissions: [
    sub("s_1", "tv.maktaba.review", "0.3.192", "approved", "2026-12-09T00:00:00Z", { decided_at: "2026-12-10T00:00:00Z" }),
    sub("s_2", "tv.maktaba.youtube", "0.3.192", "asked", "2026-12-11T00:00:00Z", { asked_at: "2026-12-12T00:00:00Z" }),
    sub("s_3", "tv.maktaba.classify", "0.3.192", "checking", "2026-12-12T00:00:00Z"),
    sub("s_4", "tv.maktaba.classify", "0.3.190", "rejected", "2026-11-20T00:00:00Z", { decision: "rejected", reasons: '["asks_too_much"]' }),
  ],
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

beforeEach(() => {
  const m = new Map<string, string>();
  vi.stubGlobal("localStorage", {
    getItem: (k: string) => m.get(k) ?? null,
    setItem: (k: string, v: string) => void m.set(k, v),
    removeItem: (k: string) => void m.delete(k),
  });
  history.replaceState(null, "", "/");
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe("the list tools", () => {
  const items = [
    { id: "tv.maktaba.review", st: "listed", at: "2026-12-10" },
    { id: "tv.maktaba.classify", st: "draft", at: "2026-12-01" },
    { id: "tv.maktaba.livetv-slots", st: "listed", at: null },
  ];
  const spec = {
    text: (i: (typeof items)[number]) => i.id,
    status: (i: (typeof items)[number]) => i.st,
    sorts: [
      { key: "name", label: "", dir: "ascending" as const, cmp: (a: (typeof items)[number], b: (typeof items)[number]) => byText(a.id, b.id) },
      { key: "new", label: "", dir: "descending" as const, cmp: (a: (typeof items)[number], b: (typeof items)[number]) => byNewest(a.at, b.at) },
    ],
  };
  it("searches every word, filters by status and sorts; an unknown sort keeps the first", () => {
    expect(applyList(items, { q: "", status: "", sort: "name" }, spec).map((i) => i.id)).toEqual([
      "tv.maktaba.classify",
      "tv.maktaba.livetv-slots",
      "tv.maktaba.review",
    ]);
    expect(applyList(items, { q: "MAKTABA live", status: "", sort: "name" }, spec).map((i) => i.id)).toEqual(["tv.maktaba.livetv-slots"]);
    expect(applyList(items, { q: "", status: "listed", sort: "new" }, spec).map((i) => i.id)).toEqual(["tv.maktaba.review", "tv.maktaba.livetv-slots"]);
    expect(applyList(items, { q: "", status: "", sort: "nonsense" }, spec)[0]!.id).toBe("tv.maktaba.classify");
  });
});

describe("a list's query from the URL", () => {
  it("is checked against the list's own sorts and statuses: anything else is the default", () => {
    const allowed = { sorts: ["new", "old"], statuses: ["asked"] };
    for (const bad of ["constructor", "__proto__", "toString", "hasOwnProperty", ""])
      expect(parseQuery(`?sort=${bad}&status=${bad}`, "new", allowed), bad).toEqual({ q: "", status: "", sort: "new" });
    expect(parseQuery("?sort=old&status=asked&q=tv", "new", allowed)).toEqual({ q: "tv", status: "asked", sort: "old" });
  });

  for (const bad of ["constructor", "__proto__"])
    it(`?sort=${bad} on a page falls back to the default sort`, async () => {
      history.replaceState(null, "", `/developers/submissions?sort=${bad}&status=${bad}`);
      serve({ "GET /v1/me": () => [200, ME], "GET /v1/developers/me": () => [200, DEV] });
      render(<App path="/developers/submissions" />);
      await screen.findByRole("heading", { level: 1, name: w("en", "portal.nav.submissions") });
      expect((screen.getByLabelText(w("en", "list.sort")) as HTMLSelectElement).value).toBe("new");
      expect((screen.getByLabelText(w("en", "list.status")) as HTMLSelectElement).value).toBe("");
      expect(screen.getAllByRole("row")).toHaveLength(5);
      expect(screen.queryByRole("button", { name: w("en", "list.clear") })).toBeNull();
    });
});

describe("the address's filters, one helper for the admin pages and the portal", () => {
  it("a value is one of its key's list, else the default; free text is text, cut to 200", () => {
    const allowed = { sort: ["new", "old"], status: ["all", "asked"] };
    for (const bad of ["constructor", "__proto__", "toString", "valueOf"]) {
      expect(queryValue(bad, "new", allowed.sort), bad).toBe("new");
      expect(readQuery(`?sort=${bad}&status=${bad}`, { q: "", status: "all", sort: "new" }, allowed), bad).toEqual({ q: "", status: "all", sort: "new" });
    }
    expect(readQuery(`?q=${"x".repeat(300)}`, { q: "" }).q).toHaveLength(200);
    // a key the defaults do not name is never read
    expect(readQuery("?__proto__=x&polluted=1", { q: "" })).toEqual({ q: "" });
    expect(({} as Record<string, unknown>).polluted).toBeUndefined();
  });

  it("a search matches every word, case and accents aside", () => {
    expect(matches("tv.maktaba.Thumbnails 0.3.192", "thumb 192")).toBe(true);
    expect(matches("Café", "cafe")).toBe(true);
    expect(matches("tv.maktaba.plex", "plex youtube")).toBe(false);
  });
});

describe("what the portal works out", () => {
  it("the setup's next step is the first not done", () => {
    const d = { ...DEV, keys: [], prefixes: [] };
    expect(setupOf(d, 1, ["developer"]).next).toBe("key");
    expect(setupOf(d, 0, ["developer"]).next).toBe("factor");
    expect(setupOf({ ...DEV, developer: null }, 1, ["buyer"]).next).toBe("agreement");
    expect(setupOf(DEV, 1, ["developer"])).toMatchObject({ ready: true, next: null });
    // a lapsed prefix and a revoked key do not count
    expect(
      setupOf({ ...DEV, prefixes: [{ ...DEV.prefixes[0]!, lapsed_at: "2026-12-01T00:00:00Z" }] }, 1, ["developer"]).next,
    ).toBe("prefix");
  });

  it("an approved version homes install now is published; an older one is approved", () => {
    expect(phaseOf(DEV.submissions[0]!, DEV.plugins)).toBe("published");
    expect(phaseOf({ plugin: "tv.maktaba.review", version: "0.3.191", status: "approved" }, DEV.plugins)).toBe("approved");
    expect(phaseOf(DEV.submissions[1]!, DEV.plugins)).toBe("asked");
  });

  it("a timeline: what was done, what is now, what comes", () => {
    const base = { id: "s", plugin: "p", version: "1", decision: "", reasons: "[]", notes: "", question: "", report: null, created: "2026-12-01T00:00:00Z" };
    expect(timelineOf({ ...base, status: "checking" }, "checking").map((x) => [x.key, x.state])).toEqual([
      ["submitted", "done"],
      ["checks", "now"],
      ["review", "later"],
      ["approved", "later"],
      ["published", "later"],
    ]);
    expect(timelineOf({ ...base, status: "asked", question: "Why?", asked_at: "2026-12-02T00:00:00Z" }, "asked").map((x) => [x.key, x.state])).toContainEqual(["asked", "now"]);
    expect(timelineOf({ ...base, status: "rejected", decision: "blocked" }, "rejected").map((x) => [x.key, x.state])).toEqual([
      ["submitted", "done"],
      ["checks", "bad"],
      ["stopped", "bad"],
    ]);
    expect(timelineOf({ ...base, status: "approved" }, "published").at(-1)).toEqual({ key: "published", state: "done" });
  });

  it("a pasted key: JSON with a 32-hex id and a public key, or why not", () => {
    expect(parseKey("")).toBeNull();
    expect(parseKey("id = 1")).toBe("json");
    expect(parseKey('{"id": "xyz", "public": "abc"}')).toBe("shape");
    expect(parseKey(JSON.stringify({ id: KEY, public: "A".repeat(43) + "=" }))).toEqual({ id: KEY, public: "A".repeat(43) + "=" });
  });
});

describe("the overview", () => {
  for (const lang of ["en", "ar"] as const) {
    it(`${lang}: the setup checklist calls out the next step; recent submissions and plugins with their live version`, async () => {
      localStorage.setItem("mks:lang", lang);
      serve({ "GET /v1/me": () => [200, ME], "GET /v1/developers/me": () => [200, { ...DEV, keys: [] }] });
      render(<App path="/developers" />);
      expect(await screen.findByRole("heading", { level: 1, name: fill(w(lang, "portal.overview.title"), { name: "Maktaba" }) })).toBeTruthy();
      const list = screen.getByRole("heading", { name: w(lang, "portal.setup.title") }).closest("section")!;
      const next = list.querySelector('[aria-current="step"]')!;
      expect(next.textContent).toContain(w(lang, "portal.setup.key"));
      expect(within(next as HTMLElement).getByRole("link", { name: w(lang, "portal.setup.key_go") }).getAttribute("href")).toBe("/developers/keys");
      expect(screen.getByRole("progressbar").getAttribute("aria-valuenow")).toBe("3");
      // the reviewer's question is called out first
      expect(screen.getByText(fill(w(lang, "portal.overview.asked"), { n: 1 }))).toBeTruthy();
      // published, a question, checking: each a pill
      for (const k of ["pill.published", "pill.asked", "pill.checking"]) expect(screen.getAllByText(w(lang, k)).length, k).toBeGreaterThan(0);
      expect(screen.getByText("0.3.192", { selector: "bdi" })).toBeTruthy();
      // the nav marks the submission waiting for an answer
      expect(screen.getByLabelText(fill(w(lang, "portal.nav.asked"), { n: 1 }))).toBeTruthy();
      expect(document.documentElement.dir).toBe(lang === "ar" ? "rtl" : "ltr");
    });
  }

  it("a ready account has no checklist and offers to submit", async () => {
    serve({ "GET /v1/me": () => [200, ME], "GET /v1/developers/me": () => [200, DEV] });
    render(<App path="/developers" />);
    await screen.findByText(w("en", "portal.overview.lead_ready"));
    expect(screen.queryByRole("heading", { name: w("en", "portal.setup.title") })).toBeNull();
  });

  it("the developer's data failing to load says so and tries again", async () => {
    let n = 0;
    serve({ "GET /v1/me": () => [200, ME], "GET /v1/developers/me": () => (n++ === 0 ? [500, { error: "internal" }] : [200, DEV]) });
    render(<App path="/developers" />);
    const alert = await screen.findByRole("alert");
    expect(alert.textContent).toContain(w("en", "error.generic"));
    await act(async () => fireEvent.click(screen.getByRole("button", { name: w("en", "portal.retry") })));
    expect(await screen.findByText(w("en", "portal.overview.lead_ready"))).toBeTruthy();
  });
});

describe("filters and sorts in the URL", () => {
  it("submissions: a status filter from the URL, search, a header sort with aria-sort, and Clear filters", async () => {
    history.replaceState(null, "", "/developers/submissions?status=asked");
    serve({ "GET /v1/me": () => [200, ME], "GET /v1/developers/me": () => [200, DEV] });
    render(<App path="/developers/submissions" />);
    await screen.findByRole("heading", { level: 1, name: w("en", "portal.nav.submissions") });
    const rows = () => screen.getAllByRole("row").slice(1).map((r) => heard(r.querySelector("td")!));
    expect(rows()).toEqual(["tv.maktaba.youtube 0.3.192" + w("en", "portal.overview.asked_answer")]);
    expect((screen.getByLabelText(w("en", "list.status")) as HTMLSelectElement).value).toBe("asked");
    expect(screen.getByText(fill(w("en", "list.count"), { shown: 1, total: 4 }))).toBeTruthy();
    // all statuses, then a search
    fireEvent.change(screen.getByLabelText(w("en", "list.status")), { target: { value: "" } });
    expect(location.search).toBe("");
    fireEvent.change(screen.getByLabelText(w("en", "list.search")), { target: { value: "classify" } });
    expect(new URLSearchParams(location.search).get("q")).toBe("classify");
    expect(rows().map((r) => r!.split(" ")[1])).toEqual(["0.3.192", "0.3.190"]);
    // newest first is the default: its header says so
    const submitted = screen.getByRole("columnheader", { name: new RegExp(w("en", "portal.col.submitted")) });
    expect(submitted.getAttribute("aria-sort")).toBe("descending");
    fireEvent.click(within(submitted).getByRole("button"));
    expect(submitted.getAttribute("aria-sort")).toBe("ascending");
    expect(new URLSearchParams(location.search).get("sort")).toBe("old");
    expect(rows().map((r) => r!.split(" ")[1])).toEqual(["0.3.190", "0.3.192"]);
    // the sort select is the same sort
    expect((screen.getByLabelText(w("en", "list.sort")) as HTMLSelectElement).value).toBe("old");
    fireEvent.click(screen.getByRole("button", { name: w("en", "list.clear") }));
    expect(location.search).toBe("");
    expect(rows()).toHaveLength(4);
    expect(screen.queryByRole("button", { name: w("en", "list.clear") })).toBeNull();
  });

  it("plugins: by status, then by name Z–A; nothing matching says so with a way back", async () => {
    history.replaceState(null, "", "/developers/plugins?sort=name_za");
    serve({ "GET /v1/me": () => [200, ME], "GET /v1/developers/me": () => [200, DEV] });
    render(<App path="/developers/plugins" />);
    await screen.findByRole("heading", { level: 1, name: w("en", "portal.nav.plugins") });
    const ids = () => screen.getAllByRole("row").slice(1).map((r) => heard(r.querySelector("code")!));
    expect(ids()).toEqual(["tv.maktaba.youtube", "tv.maktaba.review", "tv.maktaba.classify"]);
    const plugin = screen.getByRole("columnheader", { name: new RegExp(w("en", "portal.col.plugin")) });
    expect(plugin.getAttribute("aria-sort")).toBe("descending");
    fireEvent.change(screen.getByLabelText(w("en", "list.status")), { target: { value: "draft" } });
    expect(ids()).toEqual(["tv.maktaba.youtube"]);
    fireEvent.change(screen.getByLabelText(w("en", "list.search")), { target: { value: "nothing-like-it" } });
    expect(screen.getByText(w("en", "list.none"))).toBeTruthy();
    fireEvent.click(screen.getAllByRole("button", { name: w("en", "list.clear") })[0]!);
    expect(ids()).toEqual(["tv.maktaba.classify", "tv.maktaba.review", "tv.maktaba.youtube"]);
  });

  it("keys: active or revoked", async () => {
    history.replaceState(null, "", "/developers/keys?status=revoked");
    serve({ "GET /v1/me": () => [200, ME], "GET /v1/developers/me": () => [200, DEV] });
    render(<App path="/developers/keys" />);
    await screen.findByRole("heading", { level: 1, name: w("en", "dev.keys") });
    expect(screen.getAllByRole("row")).toHaveLength(2);
    expect(screen.getByText("0123456789abcdef0123456789abcdef")).toBeTruthy();
    fireEvent.change(screen.getByLabelText(w("en", "list.status")), { target: { value: "active" } });
    expect(screen.getByText(KEY)).toBeTruthy();
    expect(screen.queryByText("0123456789abcdef0123456789abcdef")).toBeNull();
  });
});

describe("signing keys and prefixes", () => {
  it("a key is added after confirming it's you; one is revoked in two steps", async () => {
    let confirmed = false;
    let dev = { ...DEV };
    const pub = "A".repeat(43) + "=";
    const NEW = "aaaabbbbccccddddeeeeffff00001111";
    serve({
      "GET /v1/me": () => [200, ME],
      "GET /v1/developers/me": () => [200, dev],
      "POST /v1/reauth/passkey/options": () => [200, { challenge_id: "c", publicKey: { challenge: "AA" } }],
      "POST /v1/reauth": () => ((confirmed = true), [200, {}]),
      "POST /v1/developers/keys": () =>
        confirmed
          ? ((dev = { ...dev, keys: [...dev.keys, { id: NEW, added: "2026-12-23T00:00:00Z", revoked_at: null, suspended_at: null }] }), [201, { id: NEW }])
          : [401, { error: "reauth_required" }],
      [`DELETE /v1/developers/keys/${KEY}`]: () => [409, { error: "forbidden" }],
    });
    // a passkey in the browser
    vi.stubGlobal("navigator", {
      ...navigator,
      credentials: {
        get: async () => ({
          id: "k",
          rawId: new Uint8Array([1]).buffer,
          type: "public-key",
          response: { clientDataJSON: new Uint8Array([1]).buffer, authenticatorData: new Uint8Array([1]).buffer, signature: new Uint8Array([1]).buffer },
        }),
      },
    });
    render(<App path="/developers/keys" />);
    const text = await screen.findByLabelText(w("en", "dev.keys.help"));
    fireEvent.change(text, { target: { value: "not json" } });
    expect(screen.getByText(w("en", "portal.keys.bad_json"))).toBeTruthy();
    fireEvent.change(text, { target: { value: JSON.stringify({ id: NEW, public: pub }) } });
    expect(screen.getByText(fill(w("en", "portal.keys.will_add"), { id: NEW }))).toBeTruthy();
    await act(async () => fireEvent.click(screen.getByRole("button", { name: w("en", "dev.keys.add") })));
    // the passkey is offered first in the dialog
    const dialog = await screen.findByRole("dialog", { name: w("en", "reauth.title") });
    await act(async () => fireEvent.click(within(dialog).getByRole("button", { name: w("en", "reauth.passkey") })));
    expect(await screen.findByText(fill(w("en", "portal.keys.added"), { id: NEW }))).toBeTruthy();
    expect(calls.filter((c) => c.key === "POST /v1/developers/keys").at(-1)!.body).toEqual({ id: NEW, public: pub });
    expect(await screen.findByText(NEW)).toBeTruthy();
    // revoking asks once more in place, then shows the store's refusal
    const row = screen.getByText(KEY).closest("tr")!;
    await act(async () => fireEvent.click(within(row).getByRole("button", { name: w("en", "dev.keys.revoke") })));
    await act(async () => fireEvent.click(screen.getByRole("button", { name: w("en", "portal.keys.revoke_confirm") })));
    expect((await screen.findByRole("alert")).textContent).toBe(w("en", "error.forbidden"));
  });

  it("a DNS prefix: its TXT record to copy, and the check's answer", async () => {
    let dev = { ...DEV, prefixes: [] as { prefix: string; kind: string; token: string | null; verified_at: string | null; lapsed_at: string | null }[] };
    serve({
      "GET /v1/me": () => [200, ME],
      "GET /v1/developers/me": () => [200, dev],
      "POST /v1/developers/prefixes": (b) => {
        dev = { ...dev, prefixes: [{ prefix: b.prefix, kind: "dns", token: "tok123", verified_at: null, lapsed_at: null }] };
        return [201, { prefix: b.prefix, domain: "example.dev", txt: "maktaba-developer=tok123", verified: false }];
      },
      "POST /v1/developers/prefixes/dev.example/check": () => [200, { prefix: "dev.example", verified: false }],
    });
    render(<App path="/developers/prefixes" />);
    expect(await screen.findByText(w("en", "portal.prefixes.empty"))).toBeTruthy();
    const input = screen.getByLabelText(w("en", "dev.prefix.domain"));
    fireEvent.change(input, { target: { value: "tv.maktaba.mine" } });
    expect(screen.getByText(w("en", "portal.prefixes.reserved"))).toBeTruthy();
    fireEvent.change(input, { target: { value: "dev.example" } });
    expect(screen.getByText(fill(w("en", "portal.prefixes.will_prove"), { domain: "example.dev" }))).toBeTruthy();
    await act(async () => fireEvent.click(screen.getByRole("button", { name: w("en", "dev.prefix.claim") })));
    expect(await screen.findByText("maktaba-developer=tok123")).toBeTruthy();
    expect(screen.getByText(w("en", "pill.pending"), { selector: ".pill" })).toBeTruthy();
    await act(async () => fireEvent.click(screen.getByRole("button", { name: `${w("en", "dev.prefix.check")}: dev.example` })));
    expect((await screen.findByRole("alert")).textContent).toBe(fill(w("en", "portal.prefixes.not_found"), { domain: "example.dev" }));
    // a community handle is a prefix of its own
    fireEvent.click(screen.getByLabelText(w("en", "portal.prefixes.kind_community")));
    fireEvent.change(screen.getByLabelText(w("en", "portal.prefixes.handle")), { target: { value: "X" } });
    expect(screen.getByText(w("en", "error.handle_invalid"))).toBeTruthy();
  });

  it("an account that is not a developer is sent to the agreement, and accepts it", async () => {
    let me = { ...ME, roles: ["buyer"] };
    let dev = { ...DEV, developer: null as null | { agreement_version: number; status: string }, keys: [], prefixes: [], plugins: [], submissions: [] };
    serve({
      "GET /v1/me": () => [200, me],
      "GET /v1/developers/me": () => [200, dev],
      "POST /v1/developers": () => ((me = { ...me, roles: ["buyer", "developer"] }), (dev = { ...dev, developer: { agreement_version: 1, status: "active" } }), [200, {}]),
    });
    render(<App path="/developers/keys" />);
    expect(await screen.findByText(w("en", "portal.not_developer"))).toBeTruthy();
    await act(async () => fireEvent.click(screen.getByRole("link", { name: w("en", "dev.become") })));
    const accept = await screen.findByRole("button", { name: w("en", "dev.become") });
    expect((accept as HTMLButtonElement).disabled).toBe(true);
    fireEvent.click(screen.getByLabelText(fill(w("en", "dev.agreement"), { version: 1 })));
    await act(async () => fireEvent.click(accept));
    expect(await screen.findByText(fill(w("en", "portal.agreement.accepted_now"), { version: 1 }))).toBeTruthy();
    await waitFor(() => expect(screen.getAllByText(w("en", "portal.agreement.accepted")).length).toBeGreaterThan(0));
  });
});

describe("a plugin id in a narrow box", () => {
  it("breaks only after a dot, and is read as one id", () => {
    render(
      <a href="/x">
        <Pid id="tv.maktaba.livetv-slots" />
      </a>,
    );
    const boxes = [...document.querySelectorAll('.pid-text [aria-hidden="true"] > span')].map((x) => x.textContent);
    expect(boxes).toEqual(["tv.", "maktaba.", "livetv-slots"]);
    expect(screen.getByRole("link", { name: "tv.maktaba.livetv-slots" })).toBeTruthy();
  });
});

describe("a submission's page", () => {
  it("published: its timeline is done to the end; a link to the store page", async () => {
    serve({
      "GET /v1/me": () => [200, ME],
      "GET /v1/developers/me": () => [200, DEV],
      "GET /v1/submissions/s_1": () => [
        200,
        { ...DEV.submissions[0], notes: "", question: "", report: { checks: [{ id: "C1", result: "pass" }] }, checked_at: "2026-12-09T01:00:00Z" },
      ],
    });
    render(<App path="/developers/submissions/s_1" />);
    expect(await screen.findByText(w("en", "portal.sub.published_note"))).toBeTruthy();
    const tl = screen.getByRole("list", { name: w("en", "portal.sub.timeline") });
    expect([...tl.querySelectorAll("li")].map((li) => li.className)).toEqual(["t-done", "t-done", "t-done", "t-done", "t-done"]);
    expect(screen.getByRole("link", { name: w("en", "portal.plugins.view") }).getAttribute("href")).toBe("/p/tv.maktaba.review");
    expect(screen.getByText(fill(w("en", "portal.sub.sum_pass"), { n: 1 }))).toBeTruthy();
  });

  for (const lang of ["en", "ar"] as const) {
    it(`${lang}: each check and reason in plain words, what to do about it, and its evidence`, async () => {
      localStorage.setItem("mks:lang", lang);
      serve({
        "GET /v1/me": () => [200, ME],
        "GET /v1/developers/me": () => [200, DEV],
        "GET /v1/submissions/s_w": () => [
          200,
          {
            ...DEV.submissions[0],
            id: "s_w",
            status: "rejected",
            decision: "rejected",
            reasons: '["asks_too_much"]',
            notes: "",
            question: "",
            report: {
              checks: [
                { id: "C1", result: "pass" },
                { id: "C6", result: "warn", code: "strings_link", detail: "description, ar:description" },
                { id: "C5", result: "warn", code: "capability_audit", detail: "no reason given: network.fetch" },
              ],
            },
          },
        ],
      });
      render(<App path="/developers/submissions/s_w" />);
      const link = checkGuidance("strings_link", lang)!;
      const row = (await screen.findByText(link.label)).closest("li")!;
      expect(row.textContent).toContain(link.means);
      expect(row.textContent).toContain(w(lang, "portal.guide.todo"));
      expect(row.textContent).toContain(link.todo);
      expect(row.textContent).toContain(link.evidence!);
      // which strings, and the raw code only as a small note
      expect(within(row as HTMLElement).getByText("description, ar:description")).toBeTruthy();
      expect(within(row as HTMLElement).getByText("strings_link")).toBeTruthy();
      const caps = screen.getByText(checkGuidance("capability_audit", lang)!.label).closest("li")!;
      expect(caps.textContent).toContain("network.fetch");
      // the reviewer's reason: what it means and what to do
      const why = screen.getByRole("heading", { name: w(lang, "dev.sub.why") }).closest("section")!;
      expect(why.textContent).toContain(reasonGuidance("asks_too_much", lang)!.label);
      expect(why.textContent).toContain(reasonGuidance("asks_too_much", lang)!.todo);
      // a passing check keeps its short name, with no advice
      expect(screen.queryAllByText(w(lang, "portal.guide.todo"))).toHaveLength(3);
    });
  }

  it("another account's submission: the store's refusal, and the way back", async () => {
    serve({ "GET /v1/me": () => [200, ME], "GET /v1/developers/me": () => [200, DEV], "GET /v1/submissions/s_x": () => [403, { error: "forbidden" }] });
    render(<App path="/developers/submissions/s_x" />);
    expect((await screen.findByRole("alert")).textContent).toContain(w("en", "error.forbidden"));
    expect(screen.getByRole("link", { name: new RegExp(w("en", "portal.subs.back")) })).toBeTruthy();
  });
});

describe("sign in", () => {
  it("passkey first, then email; a code when the account asks for one; back to the console page asked for", async () => {
    history.replaceState(null, "", "/developers/keys");
    let signedIn = false;
    serve({
      "GET /v1/me": () => (signedIn ? [200, ME] : [401, { error: "signed_out" }]),
      "GET /v1/developers/me": () => [200, DEV],
      "POST /v1/sessions": (b) => (b.code ? ((signedIn = true), [200, {}]) : [401, { error: "code_required" }]),
    });
    render(<App path="/developers/keys" />);
    await screen.findByRole("heading", { name: w("en", "signin.title") });
    const buttons = screen.getAllByRole("button").map((b) => b.textContent);
    expect(buttons.indexOf(w("en", "signin.passkey"))).toBeLessThan(buttons.indexOf(w("en", "signin.submit")));
    fireEvent.change(screen.getByLabelText(w("en", "signin.email")), { target: { value: "dev@maktaba.tv" } });
    fireEvent.change(screen.getByLabelText(w("en", "signin.password")), { target: { value: "correct horse" } });
    await act(async () => fireEvent.click(screen.getByRole("button", { name: w("en", "signin.submit") })));
    expect((await screen.findByRole("alert")).textContent).toBe(w("en", "error.code_required"));
    fireEvent.change(screen.getByLabelText(w("en", "signin.code")), { target: { value: "123456" } });
    await act(async () => fireEvent.click(screen.getByRole("button", { name: w("en", "signin.submit") })));
    expect(await screen.findByRole("heading", { level: 1, name: w("en", "dev.keys") })).toBeTruthy();
  });

  it("sign up says how long a password must be, and where to go next", async () => {
    serve({ "GET /v1/me": () => [401, { error: "signed_out" }], "POST /v1/accounts": () => [201, {}] });
    render(<App path="/signup" />);
    await screen.findByRole("heading", { name: w("en", "signup.title") });
    fireEvent.change(screen.getByLabelText(w("en", "signin.email")), { target: { value: "new@example.com" } });
    fireEvent.change(screen.getByLabelText(w("en", "signin.password")), { target: { value: "short" } });
    expect(screen.getByLabelText(w("en", "signin.password")).getAttribute("aria-invalid")).toBe("true");
    fireEvent.change(screen.getByLabelText(w("en", "signin.password")), { target: { value: "long enough now" } });
    await act(async () => fireEvent.click(screen.getByRole("button", { name: w("en", "signup.submit") })));
    expect(await screen.findByText(w("en", "signup.check"))).toBeTruthy();
    expect(screen.getByText(fill(w("en", "auth.check_note"), { email: "new@example.com" }))).toBeTruthy();
  });
});

describe("a version replaced by a newer one (web/supersede.ts)", () => {
  it("the list shows a neutral 'Replaced by 0.3.193' pill, in English and Arabic", async () => {
    const data = {
      ...DEV,
      submissions: [
        sub("s_9", "tv.maktaba.review", "0.3.193", "in_review", "2026-12-21T00:00:00Z"),
        sub("s_8", "tv.maktaba.review", "0.3.192", "superseded", "2026-12-20T00:00:00Z", { superseded_by_version: "0.3.193", decided_at: "2026-12-21T00:00:00Z" }),
      ],
    };
    for (const lang of ["en", "ar"] as const) {
      localStorage.setItem("mks:lang", lang);
      history.replaceState(null, "", "/developers/submissions");
      serve({ "GET /v1/me": () => [200, ME], "GET /v1/developers/me": () => [200, data] });
      render(<App path="/developers/submissions" />);
      await screen.findByRole("heading", { level: 1, name: w(lang, "portal.nav.submissions") });
      const pill = await screen.findByText(fill(w(lang, "pill.superseded_by"), { version: "0.3.193" }));
      expect(pill.closest(".pill")!.className).toContain("tone-quiet");
      cleanup();
      localStorage.removeItem("mks:lang");
    }
  });

  it("the timeline says what it replaced, or what replaced it", () => {
    const base = { id: "s", plugin: "p", version: "1", decision: "", reasons: "[]", notes: "", question: "", report: null, created: "2026-12-01T00:00:00Z" };
    const newer = timelineOf({ ...base, status: "in_review", replaced: [{ id: "o", version: "0.3.192", question: "", answer: "" }] }, "in_review");
    expect(newer.find((x) => x.key === "replaced")).toEqual({ key: "replaced", state: "done", params: { versions: "0.3.192" } });
    const old = timelineOf({ ...base, status: "superseded", decision: "superseded", superseded_by: { id: "n", version: "0.3.193" } }, "superseded");
    expect(old.at(-1)).toMatchObject({ key: "superseded_by", state: "done", params: { version: "0.3.193" } });
    expect(old.map((x) => x.key)).not.toContain("approved");
  });
});
