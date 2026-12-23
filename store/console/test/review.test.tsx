// Story 54.16 §3 and 54.15 §7 (the pages): the admin shell's sections by role, the queue in
// English and Arabic with the decision on each row, several approved with one passkey
// confirmation, a row whose checks failed never approved from the queue, and a submission's
// evidence beside its decision panel.
import { act, cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { Admin, SECTIONS } from "../src/admin/Admin";
import { ADMIN_WORDS } from "../src/admin/words";

const W = ADMIN_WORDS.en;

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  history.replaceState(null, "", "/");
});

const ok = { pass: 9, warn: 0, block: 0, pending: 0, skip: 1 };

const ITEMS = [
  {
    id: "s1",
    plugin: "dev.example.a",
    version: "1.0.0",
    status: "in_review",
    first_version: true,
    reasons: ["first_version"],
    flags: [],
    business_days: 6,
    over_sla: true,
    checks: ok,
    own: false,
  },
  {
    id: "s2",
    plugin: "dev.example.b",
    version: "1.1.0",
    status: "asked",
    first_version: false,
    reasons: ["new_capability"],
    flags: [],
    business_days: 1,
    over_sla: false,
    checks: { ...ok, warn: 1 },
    own: false,
  },
  {
    id: "s3",
    plugin: "dev.example.bad",
    version: "2.0.0",
    status: "in_review",
    first_version: false,
    reasons: [],
    flags: [],
    business_days: 0,
    over_sla: false,
    checks: { ...ok, block: 2 },
    own: false,
  },
];

const ME = (roles: string[]) => ({ id: "me", email: "me@example.com", display_name: "Staff", roles: ["buyer", ...roles] });

type Route = (body: unknown) => [number, unknown];

function server(routes: Record<string, Route>) {
  return vi.fn(async (path: string, init?: RequestInit) => {
    const h = routes[`${init?.method ?? "GET"} ${path}`];
    const [status, body] = h ? h(init?.body ? JSON.parse(String(init.body)) : undefined) : [404, { error: "not_found" }];
    return new Response(JSON.stringify(body), { status });
  });
}

const base = (roles = ["store_admin"], items = ITEMS): Record<string, Route> => ({
  "GET /v1/me": () => [200, ME(roles)],
  "GET /v1/admin/queue": () => [200, { items }],
  "GET /v1/admin/reports": () => [200, { reports: [], reviews: [] }],
});

/** A passkey that confirms; the reauth route counts how often it was asked. */
function passkey() {
  const state = { fresh: false, asked: 0 };
  const getCred = vi.fn(async () => ({
    id: "x",
    rawId: new ArrayBuffer(1),
    type: "public-key",
    response: { clientDataJSON: new ArrayBuffer(1), authenticatorData: new ArrayBuffer(1), signature: new ArrayBuffer(1) },
  }));
  vi.stubGlobal("navigator", { ...navigator, credentials: { get: getCred } });
  const routes: Record<string, Route> = {
    "POST /v1/reauth/passkey/options": () => [200, { challenge_id: "c", publicKey: { challenge: "AA" } }],
    "POST /v1/reauth": () => {
      state.fresh = true;
      state.asked++;
      return [200, {}];
    },
  };
  return { state, getCred, routes };
}

const approveRoute =
  (state: { fresh: boolean }, id: string, extra: Partial<{ approved: string[] }> = {}): Route =>
  () =>
    state.fresh ? [200, { status: "approved", approved: [id], ...extra }] : [401, { error: "reauth_required" }];

beforeEach(() => {
  history.replaceState(null, "", "/admin");
  vi.stubGlobal("scrollTo", () => undefined);
});

describe("the admin pages", () => {
  it("every word in both languages", () => {
    expect(Object.keys(ADMIN_WORDS.ar).sort()).toEqual(Object.keys(ADMIN_WORDS.en).sort());
  });

  it("a store admin sees every section; a reviewer only the queue and the reports", async () => {
    vi.stubGlobal("fetch", server(base(["store_admin"])));
    render(<Admin initialLang="en" path="/admin" />);
    const nav = await screen.findByRole("navigation", { name: W["admin.sections"] });
    for (const s of SECTIONS) expect(within(nav).getByRole("link", { name: new RegExp(W[s.key as keyof typeof W]) })).toBeTruthy();
    // the queue's count beside its name
    await waitFor(() => expect(within(nav).getByLabelText("3 waiting")).toBeTruthy());
    cleanup();

    vi.stubGlobal("fetch", server(base(["store_reviewer"])));
    render(<Admin initialLang="en" path="/admin" />);
    const rnav = await screen.findByRole("navigation", { name: W["admin.sections"] });
    const names = within(rnav)
      .getAllByRole("link")
      .map((a) => a.textContent);
    expect(names.some((n) => n?.includes(W["nav.queue"]))).toBe(true);
    expect(names.some((n) => n?.includes(W["nav.reports"]))).toBe(true);
    for (const k of ["nav.revocations", "nav.accounts", "nav.publisher", "nav.audit"] as const)
      expect(names.some((n) => n?.includes(W[k])), k).toBe(false);
    cleanup();

    // a reviewer who opens an admin-only address is told so (the server refuses anyway)
    vi.stubGlobal("fetch", server(base(["store_reviewer"])));
    render(<Admin initialLang="en" path="/admin/audit" />);
    expect(await screen.findByText(W["admin.not_allowed"])).toBeTruthy();
  });

  for (const lang of ["en", "ar"] as const) {
    it(`${lang}: the queue marks first versions, the target, the asked ones and each row's checks`, async () => {
      vi.stubGlobal("fetch", server(base()));
      render(<Admin initialLang={lang} path="/admin" />);
      const L = ADMIN_WORDS[lang];
      expect(await screen.findByText(L["review.first"])).toBeTruthy();
      expect(screen.getByText(L["review.over_sla"])).toBeTruthy();
      expect(screen.getByText(L["review.asked"])).toBeTruthy();
      expect(screen.getAllByText(L["review.checks_passed"].replace("{n}", "9")).length).toBe(3);
      expect(screen.getByText(L["review.checks_failed"].replace("{n}", "2"))).toBeTruthy();
      expect(document.documentElement.dir).toBe(lang === "ar" ? "rtl" : "ltr");
      // ids and versions are isolated left to right inside the page's direction
      expect(screen.getByText("dev.example.a").closest("bdi")?.getAttribute("dir")).toBe("ltr");
    });
  }

  it("the empty queue and a queue that fails to load say so", async () => {
    vi.stubGlobal("fetch", server(base(["store_admin"], [])));
    render(<Admin initialLang="en" path="/admin" />);
    expect(await screen.findByText(W["review.empty"])).toBeTruthy();
    cleanup();
    vi.stubGlobal("fetch", server({ ...base(), "GET /v1/admin/queue": () => [500, { error: "internal" }] }));
    render(<Admin initialLang="en" path="/admin" />);
    expect(await screen.findByRole("button", { name: W["admin.retry"] })).toBeTruthy();
  });

  it("a row whose checks failed has no Approve on the queue and cannot be selected", async () => {
    vi.stubGlobal("fetch", server(base()));
    render(<Admin initialLang="en" path="/admin" />);
    await screen.findByText("dev.example.bad");
    expect(screen.queryByRole("button", { name: `${W["review.approve"]} dev.example.bad 2.0.0` })).toBeNull();
    expect(screen.getByText(W["review.blocked_hint"])).toBeTruthy();
    const box = screen.getByRole("checkbox", { name: "Select dev.example.bad 2.0.0" }) as HTMLInputElement;
    expect(box.disabled).toBe(true);
    // selecting all takes only the rows that can be approved
    await act(async () => fireEvent.click(screen.getByRole("checkbox", { name: W["review.select_all"] })));
    expect(screen.getByRole("button", { name: "Approve selected (2)" })).toBeTruthy();
    expect(box.checked).toBe(false);
    // a check not run (C10 on a native package) or still waiting is no reason to open it
    expect(screen.getByRole("button", { name: `${W["review.approve"]} dev.example.a 1.0.0` })).toBeTruthy();
  });

  it("a reviewer's own submission is not approved from the queue; a store admin's is", async () => {
    const mine = [{ ...ITEMS[0]!, own: true }];
    vi.stubGlobal("fetch", server(base(["store_reviewer"], mine)));
    render(<Admin initialLang="en" path="/admin" />);
    expect(await screen.findByText(W["review.own_hint"])).toBeTruthy();
    cleanup();
    vi.stubGlobal("fetch", server(base(["store_admin"], mine)));
    render(<Admin initialLang="en" path="/admin" />);
    expect(await screen.findByRole("button", { name: `${W["review.approve"]} dev.example.a 1.0.0` })).toBeTruthy();
  });

  it("Approve on a row asks for the passkey on reauth_required, then approves that row", async () => {
    const pk = passkey();
    const f = server({ ...base(), ...pk.routes, "POST /v1/admin/submissions/s1/approve": approveRoute(pk.state, "s1") });
    vi.stubGlobal("fetch", f);
    render(<Admin initialLang="en" path="/admin" />);
    const btn = await screen.findByRole("button", { name: `${W["review.approve"]} dev.example.a 1.0.0` });
    await act(async () => fireEvent.click(btn));
    await waitFor(() => expect(screen.getByText(`✓ ${W["review.row_approved"]}`)).toBeTruthy());
    expect(pk.getCred).toHaveBeenCalledTimes(1);
    expect(screen.getByText("1 approved.")).toBeTruthy();
    // the other rows were not touched
    expect(new Set(f.mock.calls.filter(([p]) => String(p).endsWith("/approve")).map(([p]) => p))).toEqual(new Set(["/v1/admin/submissions/s1/approve"]));
  });

  it("Approve selected: one passkey confirmation, then each row approved, each row's result shown", async () => {
    const pk = passkey();
    const many = Array.from({ length: 13 }, (_, n) => ({
      ...ITEMS[0]!,
      id: `m${n}`,
      plugin: `tv.maktaba.p${n}`,
      version: "0.3.192",
    }));
    const routes: Record<string, Route> = { ...base(["store_admin"], many), ...pk.routes };
    for (const i of many) routes[`POST /v1/admin/submissions/${i.id}/approve`] = approveRoute(pk.state, i.id);
    // one of them fails on the server
    routes["POST /v1/admin/submissions/m7/approve"] = () => [409, { error: "maktaba_publisher_changed" }];
    vi.stubGlobal("fetch", server(routes));
    render(<Admin initialLang="en" path="/admin" />);
    await screen.findByText("tv.maktaba.p0");
    await act(async () => fireEvent.click(screen.getByRole("checkbox", { name: W["review.select_all"] })));
    await act(async () => fireEvent.click(screen.getByRole("button", { name: "Approve selected (13)" })));
    // a confirmation first, naming how many
    expect(screen.getByText(W["review.bulk_confirm"].replace("{n}", "13"))).toBeTruthy();
    await act(async () => fireEvent.click(screen.getByRole("button", { name: "Approve 13" })));
    await waitFor(() => expect(screen.getByText(/12 approved\./)).toBeTruthy());
    expect(screen.getAllByText(`✓ ${W["review.row_approved"]}`)).toHaveLength(12);
    expect(screen.getByText(W["error.maktaba_publisher_changed"])).toBeTruthy();
    expect(screen.getByText(/1 could not be approved/)).toBeTruthy();
    expect(pk.state.asked).toBe(1);
    expect(pk.getCred).toHaveBeenCalledTimes(1);
  });

  it("a flow approved with one member marks its other selected members, without a second call", async () => {
    const pk = passkey();
    pk.state.fresh = true;
    const two = [ITEMS[0]!, { ...ITEMS[0]!, id: "s9", plugin: "dev.example.flowmate" }];
    const f = server({
      ...base(["store_admin"], two),
      ...pk.routes,
      "POST /v1/admin/submissions/s1/approve": () => [200, { status: "approved", approved: ["s1", "s9"] }],
    });
    vi.stubGlobal("fetch", f);
    render(<Admin initialLang="en" path="/admin" />);
    await screen.findByText("dev.example.flowmate");
    await act(async () => fireEvent.click(screen.getByRole("checkbox", { name: W["review.select_all"] })));
    await act(async () => fireEvent.click(screen.getByRole("button", { name: "Approve selected (2)" })));
    await act(async () => fireEvent.click(screen.getByRole("button", { name: "Approve 2" })));
    await waitFor(() => expect(screen.getByText(/2 approved\./)).toBeTruthy());
    expect(screen.getByText(`✓ ${W["review.row_flow"]}`)).toBeTruthy();
    expect(f.mock.calls.filter(([p]) => String(p).endsWith("/approve"))).toHaveLength(1);
  });

  it("a submission: the decision panel beside the evidence; Approve returns to the queue with a confirmation", async () => {
    const pk = passkey();
    let approved = false;
    vi.stubGlobal(
      "fetch",
      server({
        ...base(),
        ...pk.routes,
        "GET /v1/admin/queue": () => [200, { items: approved ? ITEMS.slice(1) : ITEMS }],
        "GET /v1/admin/submissions/s1": () => [
          200,
          {
            submission: { ...ITEMS[0], route_reasons: '["first_version"]', flags: "[]", created: "2026-12-20T10:00:00Z" },
            version: { notes_en: "Adds tags.", notes_ar: "يضيف الوسوم.", manifest: "id = 'dev.example.a'" },
            report: {
              checks: [
                { id: "C1", result: "pass" },
                { id: "C9", result: "warn", code: "diff", detail: "new capabilities" },
              ],
              capabilities: { required: ["media.read"], optional: ["tags.write"] },
              diff: { new_capabilities: ["media.read"], new_panels: [], new_stages: [], size_ratio: 1.2 },
            },
            developer: "Dev",
            source: { size: 2048, url: "/v1/admin/submissions/s1/source" },
          },
        ],
        "POST /v1/admin/submissions/s1/approve": (b) => {
          const r = approveRoute(pk.state, "s1")(b);
          if (r[0] === 200) approved = true;
          return r;
        },
      }),
    );
    render(<Admin initialLang="en" path="/admin" />);
    const open = await screen.findByRole("button", { name: `${W["review.open"]} dev.example.a 1.0.0` });
    await act(async () => fireEvent.click(open));
    const panel = await screen.findByRole("complementary", { name: W["review.decision"] });
    // reject needs a reason, ask a question
    await act(async () => fireEvent.click(within(panel).getByRole("radio", { name: W["review.d_reject"] })));
    expect((within(panel).getByRole("button", { name: W["review.reject"] }) as HTMLButtonElement).disabled).toBe(true);
    await act(async () => fireEvent.click(within(panel).getByRole("radio", { name: W["review.d_ask"] })));
    expect((within(panel).getByRole("button", { name: W["review.ask"] }) as HTMLButtonElement).disabled).toBe(true);
    // the evidence: capabilities as chips, both notes, the diff, the source
    expect(screen.getAllByText("media.read").length).toBeGreaterThanOrEqual(2);
    expect(screen.getByText("Adds tags.").getAttribute("dir")).toBe("ltr");
    expect(screen.getByText("يضيف الوسوم.").getAttribute("dir")).toBe("rtl");
    expect(screen.getByRole("link", { name: W["review.source"] }).getAttribute("href")).toBe("/v1/admin/submissions/s1/source");
    await act(async () => fireEvent.click(within(panel).getByRole("radio", { name: W["review.d_approve"] })));
    await act(async () => fireEvent.click(within(panel).getByRole("button", { name: "Approve 1.0.0" })));
    expect(await screen.findByText("Approved dev.example.a 1.0.0.")).toBeTruthy();
    expect(location.pathname).toBe("/admin");
    await waitFor(() => expect(screen.queryByText("dev.example.a")).toBeNull());
    expect(pk.getCred).toHaveBeenCalled();
  });

  for (const lang of ["en", "ar"] as const) {
    it(`${lang}: a flow's submission shows the chart, its events and subscriptions, and C12's words`, async () => {
      vi.stubGlobal(
        "fetch",
        server({
          ...base(),
          "GET /v1/admin/submissions/s1": () => [
            200,
            {
              submission: ITEMS[0],
              version: { notes_en: "", notes_ar: "", manifest: "{}" },
              report: {
                checks: [{ id: "C12", result: "warn", code: "flow_x", detail: "an English finding", detail_ar: "ملاحظة بالعربية" }],
                capabilities: { required: [], optional: [] },
                flow: {
                  id: "dev.example.flow",
                  version: "1.0.0",
                  members: ["dev.example.a"],
                  events: ["plugin:dev.example.a/a.done"],
                  subscriptions: ["plugin:dev.example.a/a.done -> dev.example.b/two"],
                },
              },
              flow_chart: '<svg xmlns="http://www.w3.org/2000/svg"><text>dev.example.a</text></svg>',
              developer: "Dev",
              source: null,
            },
          ],
        }),
      );
      render(<Admin initialLang={lang} path="/admin/submissions/s1" />);
      const img = await screen.findByAltText(ADMIN_WORDS[lang]["review.flow_chart"]);
      expect(img.getAttribute("src")).toMatch(/^data:image\/svg\+xml;charset=utf-8,%3Csvg/);
      expect(screen.getByText("plugin:dev.example.a/a.done")).toBeTruthy();
      expect(screen.getByText("plugin:dev.example.a/a.done -> dev.example.b/two")).toBeTruthy();
      expect(screen.getByText(lang === "ar" ? "ملاحظة بالعربية" : /an English finding/)).toBeTruthy();
    });
  }

  it("the audit log pages back with ?before= the oldest id shown", async () => {
    const page = (from: number) => Array.from({ length: 200 }, (_, n) => ({ id: from - n, actor: "a", action: "review.open", target: `t${from - n}`, at: "2026-12-20T10:00:00Z", ip_prefix: "", result: "ok" }));
    const f = server({
      ...base(),
      "GET /v1/admin/audit": () => [200, { rows: page(400) }],
      "GET /v1/admin/audit?before=201": () => [200, { rows: page(200).slice(0, 5) }],
    });
    vi.stubGlobal("fetch", f);
    render(<Admin initialLang="en" path="/admin/audit" />);
    await screen.findByText("t400");
    await act(async () => fireEvent.click(screen.getByRole("button", { name: W["admin.older"] })));
    await screen.findByText("t196");
    expect(screen.getByText("t400")).toBeTruthy();
    expect(screen.getByText(W["audit.end"])).toBeTruthy();
  });

  it("reports: an open report is resolved with an outcome after the passkey", async () => {
    const pk = passkey();
    pk.state.fresh = true;
    let open = true;
    vi.stubGlobal(
      "fetch",
      server({
        ...base(["store_reviewer"]),
        ...pk.routes,
        "GET /v1/admin/reports": () => [
          200,
          {
            reports: open
              ? [{ id: "r1", plugin: "dev.example.a", version: "1.0.0", reason: "malware", details: "It mines.", account: "x", home: "", urgent: 1, created: "2026-12-20T10:00:00Z" }]
              : [],
            reviews: [],
          },
        ],
        "POST /v1/admin/reports/r1/resolve": (b) => ((open = false), (b as { outcome: string }).outcome === "disable" ? [200, { status: "resolved" }] : [400, { error: "outcome_invalid" }]),
      }),
    );
    render(<Admin initialLang="en" path="/admin/reports" />);
    expect(await screen.findByText(W["reports.urgent"])).toBeTruthy();
    fireEvent.change(screen.getByRole("combobox", { name: W["reports.outcome"] }), { target: { value: "disable" } });
    await act(async () => fireEvent.click(screen.getByRole("button", { name: W["reports.resolve"] })));
    expect(await screen.findByText(W["reports.empty"])).toBeTruthy();
  });
});
