// Story 54.16 §3 and 54.15 §7 (the pages): the admin shell's sections by role, the queue in
// English and Arabic with the decision on each row, several approved with one passkey
// confirmation, a row whose checks failed never approved from the queue, and a submission's
// evidence beside its decision panel.
import { act, cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { Admin, SECTIONS } from "../src/admin/Admin";
import { queryValue } from "../src/admin/kit";
import { compareVersions, filterQueue, groupQueue, QUEUE_DEFAULTS } from "../src/admin/Review";
import { CODES, OUTCOMES, REASONS } from "../src/admin/guide";
import { ADMIN_WORDS, at } from "../src/admin/words";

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

/** POST /v1/admin/submissions/approve: each id approved unless refused names it; counts its calls. */
function batchRoute(state: { fresh: boolean }, refused: Record<string, string> = {}, flows: Record<string, string[]> = {}) {
  const calls: string[][] = [];
  const route: Route = (b) => {
    if (!state.fresh) return [401, { error: "reauth_required" }];
    const ids = (b as { ids: string[] }).ids;
    calls.push(ids);
    return [
      200,
      {
        status: "done",
        results: ids.map((id) => (refused[id] ? { id, result: "refused", code: refused[id] } : { id, result: "approved", approved: flows[id] ?? [id] })),
      },
    ];
  };
  return { route, calls };
}

/** Our dialog first: it says what is confirmed; Use passkey opens the browser's sheet. */
async function usePasskeyInDialog() {
  const d = await screen.findByRole("dialog", { name: W["passkey.title"] });
  await act(async () => fireEvent.click(within(d).getByRole("button", { name: W["passkey.use"] })));
  return d;
}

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
    it(`${lang}: the header and the section list lead back to the developer portal`, async () => {
      vi.stubGlobal("fetch", server(base(["store_admin"])));
      render(<Admin initialLang={lang} path="/admin" />);
      const t = (k: string) => at(lang, k);
      const header = await screen.findByRole("navigation", { name: t("app.name") });
      const links = within(header)
        .getAllByRole("link")
        .map((a) => [a.textContent, a.getAttribute("href"), a.getAttribute("aria-current")]);
      expect(links).toEqual([
        [t("nav.plugins"), lang === "ar" ? "/ar" : "/", null],
        [t("nav.developers"), "/developers", null],
        [t("nav.account"), "/account", null],
        [t("nav.admin"), "/admin", "page"],
      ]);
      const nav = screen.getByRole("navigation", { name: t("admin.sections") });
      expect(within(nav).getByRole("link", { name: t("admin.open_portal") }).getAttribute("href")).toBe("/developers");
    });
  }

  for (const lang of ["en", "ar"] as const) {
    it(`${lang}: the queue marks first versions, the target, the asked ones and each row's checks`, async () => {
      vi.stubGlobal("fetch", server(base()));
      render(<Admin initialLang={lang} path="/admin" />);
      const L = ADMIN_WORDS[lang];
      const table = await screen.findByRole("table");
      expect(within(table).getByText(L["review.first"])).toBeTruthy();
      expect(within(table).getByText(L["review.over_sla"])).toBeTruthy();
      expect(within(table).getByText(L["review.asked"])).toBeTruthy();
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
    // a short pill in the Decision column; the whole sentence is its tooltip and Open's description
    const pill = screen.getByText(W["review.blocked_short"]);
    expect(pill.getAttribute("title")).toBe(W["review.blocked_hint"]);
    const open = screen.getByRole("button", { name: `${W["review.open"]} dev.example.bad 2.0.0` });
    expect(document.getElementById(open.getAttribute("aria-describedby")!)?.textContent).toBe(W["review.blocked_hint"]);
    // a flagged or a not-run result explains itself, on hover and to a screen reader
    expect(screen.getAllByTitle(W["review.flagged_hint"]).length).toBeGreaterThan(0);
    expect(screen.getAllByTitle(W["review.skipped_hint"]).length).toBeGreaterThan(0);
    const sum = screen.getAllByRole("list").find((l) => l.getAttribute("aria-describedby")?.includes("-warn"))!;
    expect(sum.getAttribute("aria-describedby")!.split(" ").map((id) => document.getElementById(id)?.textContent)).toEqual([
      W["review.flagged_hint"],
      W["review.skipped_hint"],
    ]);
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
    expect(screen.getByText(W["review.own_short"]).getAttribute("title")).toBe(W["review.own_hint"]);
    cleanup();
    vi.stubGlobal("fetch", server(base(["store_admin"], mine)));
    render(<Admin initialLang="en" path="/admin" />);
    expect(await screen.findByRole("button", { name: `${W["review.approve"]} dev.example.a 1.0.0` })).toBeTruthy();
  });

  it("Approve on a row: our dialog only on reauth_required, then that row approved in one request", async () => {
    const pk = passkey();
    const b = batchRoute(pk.state);
    const f = server({ ...base(), ...pk.routes, "POST /v1/admin/submissions/approve": b.route });
    vi.stubGlobal("fetch", f);
    render(<Admin initialLang="en" path="/admin" />);
    const btn = await screen.findByRole("button", { name: `${W["review.approve"]} dev.example.a 1.0.0` });
    await act(async () => fireEvent.click(btn));
    // the dialog names the version and why; the browser's sheet has not opened yet
    const d = await screen.findByRole("dialog", { name: W["passkey.title"] });
    expect(d.textContent).toContain(W["passkey.why.approve"].replace("{what}", "dev.example.a 1.0.0"));
    expect(pk.getCred).not.toHaveBeenCalled();
    await usePasskeyInDialog();
    await waitFor(() => expect(screen.getByText(`✓ ${W["review.row_approved"]}`)).toBeTruthy());
    expect(pk.getCred).toHaveBeenCalledTimes(1);
    expect(screen.getByText("1 approved.")).toBeTruthy();
    expect(b.calls).toEqual([["s1"]]);
    // the side panel: confirmed, and how long it lasts
    expect(screen.getByText(/Confirmed\. Decisions for the next 5 minutes will not ask again\./)).toBeTruthy();
    // the mock's /v1/reauth answers no window: counted from now, and said as about
    expect(screen.getByText(/Passkey confirmed · about (5|4) min left/)).toBeTruthy();
  });

  it("the window the server answers with counts down, then says the next decision will ask", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      const pk = passkey();
      const until = new Date(Date.now() + 5 * 60_000).toISOString();
      const b = batchRoute(pk.state);
      vi.stubGlobal(
        "fetch",
        server({
          ...base(),
          ...pk.routes,
          "POST /v1/reauth": () => {
            pk.state.fresh = true;
            return [200, { status: "confirmed", kind: "passkey", until }];
          },
          "POST /v1/admin/submissions/approve": b.route,
        }),
      );
      render(<Admin initialLang="en" path="/admin" />);
      const approveBtn = await screen.findByRole("button", { name: `${W["review.approve"]} dev.example.a 1.0.0` });
      await act(async () => fireEvent.click(approveBtn));
      await usePasskeyInDialog();
      await waitFor(() => expect(screen.getByText("Passkey confirmed · 5 min left")).toBeTruthy());
      await act(async () => vi.advanceTimersByTime(90_000));
      expect(screen.getByText("Passkey confirmed · 4 min left")).toBeTruthy();
      await act(async () => vi.advanceTimersByTime(3 * 60_000 + 15_000));
      expect(screen.getByText(W["passkey.status_under_minute"])).toBeTruthy();
      await act(async () => vi.advanceTimersByTime(60_000));
      expect(screen.getByText(W["passkey.status_off"])).toBeTruthy();
    } finally {
      vi.useRealTimers();
    }
  });

  it("a session already confirmed (GET /v1/me) shows its window on load", async () => {
    const pk = passkey();
    const until = new Date(Date.now() + 3 * 60_000 + 10_000).toISOString();
    vi.stubGlobal("fetch", server({ ...base(), ...pk.routes, "GET /v1/me": () => [200, { ...ME(["store_admin"]), passkey_until: until }] }));
    render(<Admin initialLang="en" path="/admin" />);
    expect(await screen.findByText("Passkey confirmed · 4 min left")).toBeTruthy();
  });

  it("no dialog when the passkey is still fresh", async () => {
    const pk = passkey();
    pk.state.fresh = true;
    const b = batchRoute(pk.state);
    vi.stubGlobal("fetch", server({ ...base(), ...pk.routes, "POST /v1/admin/submissions/approve": b.route }));
    render(<Admin initialLang="en" path="/admin" />);
    const approveBtn = await screen.findByRole("button", { name: `${W["review.approve"]} dev.example.a 1.0.0` });
    await act(async () => fireEvent.click(approveBtn));
    await waitFor(() => expect(screen.getByText("1 approved.")).toBeTruthy());
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(pk.getCred).not.toHaveBeenCalled();
  });

  it("Approve selected: one request for all, one passkey confirmation, each row's result shown", async () => {
    const pk = passkey();
    const many = Array.from({ length: 13 }, (_, n) => ({
      ...ITEMS[0]!,
      id: `m${n}`,
      plugin: `tv.maktaba.p${n}`,
      version: "0.3.192",
    }));
    // one of them is refused on the server
    const b = batchRoute(pk.state, { m7: "maktaba_publisher_changed" });
    const f = server({ ...base(["store_admin"], many), ...pk.routes, "POST /v1/admin/submissions/approve": b.route });
    vi.stubGlobal("fetch", f);
    render(<Admin initialLang="en" path="/admin" />);
    await screen.findByText("tv.maktaba.p0");
    await act(async () => fireEvent.click(screen.getByRole("checkbox", { name: W["review.select_all"] })));
    await act(async () => fireEvent.click(screen.getByRole("button", { name: "Approve selected (13)" })));
    expect(screen.getByText(W["review.bulk_confirm"].replace("{n}", "13"))).toBeTruthy();
    await act(async () => fireEvent.click(screen.getByRole("button", { name: "Approve 13" })));
    const d = await screen.findByRole("dialog", { name: W["passkey.title"] });
    expect(d.textContent).toContain(W["passkey.why.approve_batch"].replace("{n}", "13"));
    await usePasskeyInDialog();
    await waitFor(() => expect(screen.getByText(/12 approved\./)).toBeTruthy());
    expect(screen.getAllByText(`✓ ${W["review.row_approved"]}`)).toHaveLength(12);
    expect(screen.getByText(W["error.maktaba_publisher_changed"])).toBeTruthy();
    expect(screen.getByText(/1 could not be approved/)).toBeTruthy();
    expect(pk.state.asked).toBe(1);
    expect(pk.getCred).toHaveBeenCalledTimes(1);
    // exactly one approval request with every id (the first answered reauth_required)
    expect(b.calls).toEqual([many.map((i) => i.id)]);
    expect(f.mock.calls.filter(([p]) => String(p).includes("/approve"))).toHaveLength(2);
    expect(f.mock.calls.some(([p]) => /\/submissions\/m\d+\/approve/.test(String(p)))).toBe(false);
  });

  it("cancelling the dialog sends no decision, says nothing was approved, and keeps the selection", async () => {
    const pk = passkey();
    const b = batchRoute(pk.state);
    vi.stubGlobal("fetch", server({ ...base(), ...pk.routes, "POST /v1/admin/submissions/approve": b.route }));
    render(<Admin initialLang="en" path="/admin" />);
    await screen.findByText("dev.example.a");
    await act(async () => fireEvent.click(screen.getByRole("checkbox", { name: W["review.select_all"] })));
    await act(async () => fireEvent.click(screen.getByRole("button", { name: "Approve selected (2)" })));
    await act(async () => fireEvent.click(screen.getByRole("button", { name: "Approve 2" })));
    const d = await screen.findByRole("dialog", { name: W["passkey.title"] });
    // Escape cancels
    await act(async () => fireEvent.keyDown(d, { key: "Escape" }));
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(pk.getCred).not.toHaveBeenCalled();
    expect(b.calls).toEqual([]);
    expect(screen.getByText(W["passkey.fail.cancelled"].replace("{nothing}", W["passkey.nothing_approved"]))).toBeTruthy();
    // the same rows still selected: one click tries again
    expect(screen.getByRole("button", { name: "Approve selected (2)" })).toBeTruthy();
    expect(screen.queryByText(`✓ ${W["review.row_approved"]}`)).toBeNull();
  });

  it("while the dialog is open nothing says Approving; after a cancel each Approve is back and the selection kept (bulk)", async () => {
    const pk = passkey();
    pk.getCred.mockRejectedValueOnce(new DOMException("cancelled", "NotAllowedError"));
    const b = batchRoute(pk.state);
    vi.stubGlobal("fetch", server({ ...base(), ...pk.routes, "POST /v1/admin/submissions/approve": b.route }));
    render(<Admin initialLang="en" path="/admin" />);
    await screen.findByText("dev.example.a");
    await act(async () => fireEvent.click(screen.getByRole("checkbox", { name: W["review.select_all"] })));
    await act(async () => fireEvent.click(screen.getByRole("button", { name: "Approve selected (2)" })));
    await act(async () => fireEvent.click(screen.getByRole("button", { name: "Approve 2" })));
    await screen.findByRole("dialog", { name: W["passkey.title"] });
    const approving = () => screen.queryAllByText(new RegExp(`^(${W["review.row_working"]}|Approving 2 versions…)$`));
    expect(approving()).toEqual([]);
    // the browser's sheet cancelled: the failed dialog, and still nothing says Approving
    await usePasskeyInDialog();
    const failed = await screen.findByRole("alertdialog", { name: W["passkey.failed_title"] });
    expect(approving()).toEqual([]);
    await act(async () => fireEvent.click(within(failed).getByRole("button", { name: W["admin.cancel"] })));
    expect(screen.queryByRole("alertdialog")).toBeNull();
    expect(approving()).toEqual([]);
    expect(screen.getByRole("button", { name: `${W["review.approve"]} dev.example.a 1.0.0` })).toBeTruthy();
    expect(screen.getByRole("button", { name: "Approve selected (2)" })).toBeTruthy();
    expect(screen.getByText("2 selected")).toBeTruthy();
    expect(b.calls).toEqual([]);
  });

  it("a single row: no Approving while the dialog is open; Cancel puts its Approve back", async () => {
    const pk = passkey();
    const b = batchRoute(pk.state);
    vi.stubGlobal("fetch", server({ ...base(), ...pk.routes, "POST /v1/admin/submissions/approve": b.route }));
    render(<Admin initialLang="en" path="/admin" />);
    const approveBtn = await screen.findByRole("button", { name: `${W["review.approve"]} dev.example.a 1.0.0` });
    await act(async () => fireEvent.click(approveBtn));
    const d = await screen.findByRole("dialog", { name: W["passkey.title"] });
    expect(screen.queryAllByText(W["review.row_working"])).toEqual([]);
    await act(async () => fireEvent.click(within(d).getByRole("button", { name: W["admin.cancel"] })));
    expect(screen.getByRole("button", { name: `${W["review.approve"]} dev.example.a 1.0.0` })).toBeTruthy();
    expect(screen.queryAllByText(W["review.row_working"])).toEqual([]);
    // and once confirmed, the request is sent and the row says so
    await act(async () => fireEvent.click(screen.getByRole("button", { name: `${W["review.approve"]} dev.example.a 1.0.0` })));
    await usePasskeyInDialog();
    await waitFor(() => expect(screen.getByText(`✓ ${W["review.row_approved"]}`)).toBeTruthy());
    expect(b.calls).toEqual([["s1"]]);
  });

  it("a browser sheet cancelled: the dialog says so, Try again and Use another device; Cancel ends it, nothing approved", async () => {
    const pk = passkey();
    pk.getCred.mockRejectedValueOnce(new DOMException("cancelled", "NotAllowedError"));
    const b = batchRoute(pk.state);
    vi.stubGlobal("fetch", server({ ...base(), ...pk.routes, "POST /v1/admin/submissions/approve": b.route }));
    render(<Admin initialLang="en" path="/admin" />);
    const approveBtn = await screen.findByRole("button", { name: `${W["review.approve"]} dev.example.a 1.0.0` });
    await act(async () => fireEvent.click(approveBtn));
    await usePasskeyInDialog();
    const failed = await screen.findByRole("alertdialog", { name: W["passkey.failed_title"] });
    expect(failed.textContent).toContain(W["passkey.fail.cancelled"].replace("{nothing}", W["passkey.nothing_approved"]));
    expect(within(failed).getByRole("button", { name: W["passkey.other_device"] })).toBeTruthy();
    // Try again: the sheet again, and this time it confirms
    await act(async () => fireEvent.click(within(failed).getByRole("button", { name: W["passkey.try_again"] })));
    await waitFor(() => expect(screen.getByText("1 approved.")).toBeTruthy());
    expect(pk.getCred).toHaveBeenCalledTimes(2);
    expect(b.calls).toEqual([["s1"]]);
  });

  it("a passkey of another account, and a server error, each say nothing changed", async () => {
    for (const [route, key] of [
      [() => [401, { error: "passkey_unknown" }], "passkey.fail.wrong_account"],
      [() => [500, { error: "internal" }], "passkey.fail.server"],
    ] as [Route, string][]) {
      const pk = passkey();
      const b = batchRoute(pk.state);
      vi.stubGlobal("fetch", server({ ...base(), ...pk.routes, "POST /v1/reauth": route, "POST /v1/admin/submissions/approve": b.route }));
      render(<Admin initialLang="en" path="/admin" />);
      const approveBtn = await screen.findByRole("button", { name: `${W["review.approve"]} dev.example.a 1.0.0` });
    await act(async () => fireEvent.click(approveBtn));
      await usePasskeyInDialog();
      const failed = await screen.findByRole("alertdialog");
      expect(failed.textContent).toContain(W[key as keyof typeof W]!.replace("{nothing}", W["passkey.nothing_approved"]));
      await act(async () => fireEvent.click(within(failed).getByRole("button", { name: W["admin.cancel"] })));
      expect(b.calls).toEqual([]);
      cleanup();
    }
  });

  it("the dialog keeps the focus: Tab wraps inside it", async () => {
    const pk = passkey();
    vi.stubGlobal("fetch", server({ ...base(), ...pk.routes, "POST /v1/admin/submissions/approve": batchRoute(pk.state).route }));
    render(<Admin initialLang="en" path="/admin" />);
    const approveBtn = await screen.findByRole("button", { name: `${W["review.approve"]} dev.example.a 1.0.0` });
    await act(async () => fireEvent.click(approveBtn));
    const d = await screen.findByRole("dialog");
    const [use, cancel] = within(d).getAllByRole("button");
    expect(document.activeElement).toBe(use);
    cancel!.focus();
    await act(async () => fireEvent.keyDown(d, { key: "Tab" }));
    expect(document.activeElement).toBe(use);
    await act(async () => fireEvent.keyDown(d, { key: "Tab", shiftKey: true }));
    expect(document.activeElement).toBe(cancel);
  });

  it("a flow approved with one member marks its other selected members, in the same request", async () => {
    const pk = passkey();
    pk.state.fresh = true;
    const two = [ITEMS[0]!, { ...ITEMS[0]!, id: "s9", plugin: "dev.example.flowmate" }];
    const b = batchRoute(pk.state, {}, { s1: ["s1", "s9"], s9: ["s9"] });
    vi.stubGlobal("fetch", server({ ...base(["store_admin"], two), ...pk.routes, "POST /v1/admin/submissions/approve": b.route }));
    render(<Admin initialLang="en" path="/admin" />);
    await screen.findByText("dev.example.flowmate");
    await act(async () => fireEvent.click(screen.getByRole("checkbox", { name: W["review.select_all"] })));
    await act(async () => fireEvent.click(screen.getByRole("button", { name: "Approve selected (2)" })));
    await act(async () => fireEvent.click(screen.getByRole("button", { name: "Approve 2" })));
    await waitFor(() => expect(screen.getByText(/2 approved\./)).toBeTruthy());
    expect(b.calls).toHaveLength(1);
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
              work: { starts: ["work"], gives: ["metadata"], response: "background" },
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
    // the kind the checks worked out, and why
    expect(screen.getByText(W["review.kind_background"]!)).toBeTruthy();
    expect(screen.getByText(/Starts from: jobs in the queue\. Gives: information about your videos\./)).toBeTruthy();
    // the evidence: capabilities as chips, both notes, the diff, the source
    expect(screen.getAllByText("media.read").length).toBeGreaterThanOrEqual(2);
    expect(screen.getByText("Adds tags.").getAttribute("dir")).toBe("ltr");
    expect(screen.getByText("يضيف الوسوم.").getAttribute("dir")).toBe("rtl");
    expect(screen.getByRole("link", { name: W["review.source"] }).getAttribute("href")).toBe("/v1/admin/submissions/s1/source");
    await act(async () => fireEvent.click(within(panel).getByRole("radio", { name: W["review.d_approve"] })));
    await act(async () => fireEvent.click(within(panel).getByRole("button", { name: "Approve 1.0.0" })));
    await usePasskeyInDialog();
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
                checks: [{ id: "C12", result: "warn", code: "flow_unknown_event", detail: "an English finding", detail_ar: "ملاحظة بالعربية" }],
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
      // C12's own words: in the checks, and as the evidence of What to check
      const finding = lang === "ar" ? "ملاحظة بالعربية" : /an English finding/;
      expect(within(document.querySelector("ul.checks") as HTMLElement).getByText(finding)).toBeTruthy();
      expect(within(document.querySelector(".what-to-check") as HTMLElement).getByText(finding)).toBeTruthy();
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

// ---- the queue's developer, filters and sorts --------------------------------------------

const MIX = [
  ...["tags", "faces", "scenes"].map((n, k) => ({
    ...ITEMS[0]!,
    id: `fp${k}`,
    plugin: `tv.maktaba.${n}`,
    version: "0.3.192",
    waiting_since: `2026-12-1${k}T09:00:00Z`,
    business_days: 6 - k,
    developer: { account: "acc_m", name: "Publisher Account" },
    over_sla: k === 0,
    first_party: true,
  })),
  {
    ...ITEMS[1]!,
    id: "o1",
    plugin: "dev.alpha.lyrics",
    waiting_since: "2026-12-15T09:00:00Z",
    developer: { account: "acc_z", name: "Zaid Studio" },
    first_party: false,
  },
  {
    ...ITEMS[2]!,
    id: "o2",
    plugin: "dev.beta.weather",
    waiting_since: "2026-12-09T09:00:00Z",
    business_days: 9,
    over_sla: true,
    developer: { account: "acc_a", name: "Amal Apps" },
    first_party: false,
  },
];

const pluginsShown = () => [...document.querySelectorAll("table.queue tbody .pid code")].map((c) => c.textContent);

describe("the queue's developer, filters and sorts", () => {
  it("names each row's developer: Maktaba's own with its badge, the others by name", async () => {
    vi.stubGlobal("fetch", server(base(["store_admin"], MIX)));
    render(<Admin initialLang="en" path="/admin" />);
    await screen.findByText("tv.maktaba.tags");
    expect(screen.getAllByText(W["review.maktaba_own"])).toHaveLength(3);
    expect(screen.getByText("Zaid Studio").tagName).toBe("BDI");
    // the publisher account's own name is not shown for Maktaba's rows
    expect(screen.queryByText("Publisher Account")).toBeNull();
  });

  it("filters combine, say how many match, and Clear filters brings every row back", async () => {
    vi.stubGlobal("fetch", server(base(["store_admin"], MIX)));
    render(<Admin initialLang="en" path="/admin" />);
    await screen.findByText("tv.maktaba.tags");
    const pick = (name: string, value: string) => fireEvent.change(screen.getByRole("combobox", { name }), { target: { value } });
    await act(async () => pick(W["filter.author"], "other"));
    expect(pluginsShown().sort()).toEqual(["dev.alpha.lyrics", "dev.beta.weather"]);
    expect(screen.getByText("2 of 5 shown")).toBeTruthy();
    expect(location.search).toContain("author=other");
    await act(async () => pick(W["filter.checks"], "failed"));
    expect(pluginsShown()).toEqual(["dev.beta.weather"]);
    await act(async () => pick(W["filter.checks"], "ready"));
    expect(pluginsShown()).toEqual(["dev.alpha.lyrics"]);
    await act(async () => fireEvent.click(screen.getByRole("button", { name: W["filter.clear"] })));
    expect(pluginsShown()).toHaveLength(5);
    expect(location.search).toBe("");
    // the search takes a developer's name as well as an id
    await act(async () => fireEvent.change(screen.getByRole("searchbox", { name: W["filter.search_queue"] }), { target: { value: "amal" } }));
    expect(pluginsShown()).toEqual(["dev.beta.weather"]);
    await act(async () => fireEvent.change(screen.getByRole("searchbox", { name: W["filter.search_queue"] }), { target: { value: "" } }));
    await act(async () => pick(W["filter.author"], "maktaba"));
    await act(async () => pick(W["filter.status"], "asked"));
    expect(screen.getByText(W["review.empty_filter"])).toBeTruthy();
    await act(async () => pick(W["filter.status"], "all"));
    await act(async () => fireEvent.click(screen.getByRole("checkbox", { name: W["filter.late"] })));
    expect(pluginsShown()).toEqual(["tv.maktaba.tags"]);
  });

  it("sorts by a column header (aria-sort) or the select, and a reload keeps the filters and the sort", async () => {
    history.replaceState(null, "", "/admin?author=maktaba&sort=id");
    vi.stubGlobal("fetch", server(base(["store_admin"], MIX)));
    render(<Admin initialLang="en" path="/admin" />);
    await screen.findByText("tv.maktaba.tags");
    expect(pluginsShown()).toEqual(["tv.maktaba.faces", "tv.maktaba.scenes", "tv.maktaba.tags"]);
    const th = (name: string) => screen.getByRole("button", { name: `Sort by ${name}` }).closest("th")!;
    expect(th(W["review.col_plugin"]).getAttribute("aria-sort")).toBe("ascending");
    await act(async () => fireEvent.click(screen.getByRole("button", { name: W["filter.clear"] })));
    await act(async () => fireEvent.click(screen.getByRole("button", { name: `Sort by ${W["review.col_developer"]}` })));
    // Amal, Maktaba ×3 (by id), Zaid
    expect(pluginsShown()).toEqual(["dev.beta.weather", "tv.maktaba.faces", "tv.maktaba.scenes", "tv.maktaba.tags", "dev.alpha.lyrics"]);
    expect(th(W["review.col_developer"]).getAttribute("aria-sort")).toBe("ascending");
    expect(th(W["review.col_plugin"]).getAttribute("aria-sort")).toBeNull();
    expect(location.search).toBe("?sort=developer");
    await act(async () => fireEvent.change(screen.getByRole("combobox", { name: W["filter.sort"] }), { target: { value: "checks" } }));
    expect(pluginsShown()[0]).toBe("dev.beta.weather");
    await act(async () => fireEvent.change(screen.getByRole("combobox", { name: W["filter.sort"] }), { target: { value: "newest" } }));
    expect(pluginsShown()).toEqual(["dev.alpha.lyrics", "tv.maktaba.scenes", "tv.maktaba.faces", "tv.maktaba.tags", "dev.beta.weather"]);
    await act(async () => fireEvent.change(screen.getByRole("combobox", { name: W["filter.sort"] }), { target: { value: "waiting" } }));
    expect(pluginsShown()[0]).toBe("dev.beta.weather");
  });

  it("a sort or filter the URL names but the page does not offer falls back to its default (?sort=constructor, __proto__)", async () => {
    vi.stubGlobal("fetch", server(base(["store_admin"], MIX)));
    render(<Admin initialLang="en" path="/admin" />);
    await screen.findByText("tv.maktaba.tags");
    const oldest = pluginsShown();
    cleanup();
    for (const bad of ["constructor", "__proto__", "toString", "hasOwnProperty", "nope"]) {
      history.replaceState(null, "", `/admin?sort=${bad}&author=${bad}&checks=${bad}`);
      vi.stubGlobal("fetch", server(base(["store_admin"], MIX)));
      render(<Admin initialLang="en" path="/admin" />);
      await screen.findByText("tv.maktaba.tags");
      expect(pluginsShown()).toEqual(oldest);
      expect((screen.getByRole("combobox", { name: W["filter.sort"] }) as HTMLSelectElement).value).toBe("oldest");
      expect((screen.getByRole("combobox", { name: W["filter.author"] }) as HTMLSelectElement).value).toBe("all");
      expect(screen.queryByRole("button", { name: W["filter.clear"] })).toBeNull();
      cleanup();
    }
    // the sort itself never reaches a property every object has, whoever calls it
    expect(filterQueue(MIX, { ...QUEUE_DEFAULTS, sort: "constructor" }).map((i) => i.plugin)).toEqual(oldest);
    expect(filterQueue(MIX, { ...QUEUE_DEFAULTS, sort: "__proto__" }).map((i) => i.plugin)).toEqual(oldest);
    // and every other admin page: the audit log's outcome and sort
    history.replaceState(null, "", "/admin/audit?sort=__proto__&outcome=constructor");
    const rows = [
      { id: 2, actor: "a", action: "review.approve", target: "t2", at: "2026-12-20T10:02:00Z", ip_prefix: "", result: "reauth_required" },
      { id: 1, actor: "a", action: "review.approve", target: "t1", at: "2026-12-20T10:01:00Z", ip_prefix: "", result: "ok" },
    ];
    vi.stubGlobal("fetch", server({ ...base(), "GET /v1/admin/audit": () => [200, { rows }] }));
    render(<Admin initialLang="en" path="/admin/audit" />);
    await screen.findByText("t2");
    expect([...document.querySelectorAll("table.audit td.target code")].map((c) => c.textContent)).toEqual(["t2", "t1"]);
    expect((screen.getByRole("combobox", { name: W["audit.outcome"] }) as HTMLSelectElement).value).toBe("all");
    expect((screen.getByRole("combobox", { name: W["filter.sort"] }) as HTMLSelectElement).value).toBe("newest");
  });

  it("queryValue keeps a listed value or free text, and nothing else", () => {
    expect(queryValue("newest", "oldest", ["oldest", "newest"])).toBe("newest");
    expect(queryValue("constructor", "oldest", ["oldest", "newest"])).toBe("oldest");
    expect(queryValue("__proto__", "all", ["all"])).toBe("all");
    expect(queryValue(null, "all", ["all"])).toBe("all");
    expect(queryValue("tv.maktaba", "", undefined)).toBe("tv.maktaba");
  });

  it("Select all takes only the visible rows that can be approved", async () => {
    const pk = passkey();
    pk.state.fresh = true;
    const b = batchRoute(pk.state);
    const f = server({ ...base(["store_admin"], MIX), ...pk.routes, "POST /v1/admin/submissions/approve": b.route });
    vi.stubGlobal("fetch", f);
    render(<Admin initialLang="en" path="/admin" />);
    await screen.findByText("tv.maktaba.tags");
    // first every approvable row, then narrow to Maktaba's: the hidden one is not approved
    await act(async () => fireEvent.click(screen.getByRole("checkbox", { name: W["review.select_all"] })));
    expect(screen.getByRole("button", { name: "Approve selected (4)" })).toBeTruthy();
    await act(async () => fireEvent.change(screen.getByRole("combobox", { name: W["filter.author"] }), { target: { value: "maktaba" } }));
    expect(screen.getByRole("button", { name: "Approve selected (3)" })).toBeTruthy();
    await act(async () => fireEvent.click(screen.getByRole("button", { name: "Approve selected (3)" })));
    await act(async () => fireEvent.click(screen.getByRole("button", { name: "Approve 3" })));
    await waitFor(() => expect(screen.getByText(/3 approved\./)).toBeTruthy());
    expect(b.calls.map((c) => [...c].sort())).toEqual([["fp0", "fp1", "fp2"]]);
    expect(f.mock.calls.filter(([p]) => String(p).endsWith("/approve"))).toHaveLength(1);
  });

  it("the audit log filters by action and outcome, and sorts oldest first", async () => {
    const rows = [
      { id: 3, actor: "a", action: "review.approve", target: "t3", at: "2026-12-20T10:03:00Z", ip_prefix: "", result: "ok" },
      { id: 2, actor: "a", action: "role.grant", target: "t2", at: "2026-12-20T10:02:00Z", ip_prefix: "", result: "reauth_required" },
      { id: 1, actor: "a", action: "review.approve", target: "t1", at: "2026-12-20T10:01:00Z", ip_prefix: "", result: "self_approved" },
    ];
    vi.stubGlobal("fetch", server({ ...base(), "GET /v1/admin/audit": () => [200, { rows }] }));
    render(<Admin initialLang="en" path="/admin/audit" />);
    await screen.findByText("t3");
    const targets = () => [...document.querySelectorAll("table.audit td.target code")].map((c) => c.textContent);
    await act(async () => fireEvent.change(screen.getByRole("combobox", { name: W["audit.outcome"] }), { target: { value: "refused" } }));
    expect(targets()).toEqual(["t2"]);
    await act(async () => fireEvent.change(screen.getByRole("combobox", { name: W["audit.outcome"] }), { target: { value: "all" } }));
    await act(async () => fireEvent.change(screen.getByRole("combobox", { name: W["audit.action"] }), { target: { value: "review.approve" } }));
    expect(targets()).toEqual(["t3", "t1"]);
    await act(async () => fireEvent.change(screen.getByRole("combobox", { name: W["filter.sort"] }), { target: { value: "oldest" } }));
    expect(targets()).toEqual(["t1", "t3"]);
  });

  it("reports filter by reason and urgency and search their words", async () => {
    const reports = [
      { id: "r1", plugin: "dev.a.x", version: "", reason: "malware", details: "It mines.", account: "x", home: "", urgent: 1, created: "2026-12-20T10:00:00Z" },
      { id: "r2", plugin: "dev.b.y", version: "", reason: "other", details: "Ugly icon.", account: "x", home: "", urgent: 0, created: "2026-12-19T10:00:00Z" },
    ];
    vi.stubGlobal("fetch", server({ ...base(), "GET /v1/admin/reports": () => [200, { reports, reviews: [] }] }));
    render(<Admin initialLang="en" path="/admin/reports" />);
    await screen.findByText("It mines.");
    await act(async () => fireEvent.change(screen.getByRole("combobox", { name: W["reports.reason"] }), { target: { value: "other" } }));
    expect(screen.queryByText("It mines.")).toBeNull();
    expect(screen.getByText("Ugly icon.")).toBeTruthy();
    await act(async () => fireEvent.click(screen.getByRole("button", { name: W["filter.clear"] })));
    await act(async () => fireEvent.change(screen.getByRole("searchbox", { name: W["reports.search"] }), { target: { value: "icon" } }));
    expect(screen.queryByText("It mines.")).toBeNull();
    await act(async () => fireEvent.change(screen.getByRole("searchbox", { name: W["reports.search"] }), { target: { value: "" } }));
    await act(async () => fireEvent.click(screen.getByRole("checkbox", { name: W["reports.urgent_only"] })));
    expect(screen.queryByText("Ugly icon.")).toBeNull();
  });
});

describe("the review guide: plain words for every reason and warning", () => {
  const credit = { key: "notice.quran_credit", en: "Quran text: Tanzil Project (tanzil.net)", ar: "نص القرآن: مشروع تنزيل (tanzil.net)" };
  const REVIEW = {
    id: "rv1",
    plugin: "tv.maktaba.review",
    version: "0.3.192",
    status: "in_review",
    first_version: true,
    reasons: ["first_version"],
    flags: ["C6:strings_link"],
    business_days: 1,
    over_sla: false,
    checks: { ...ok, warn: 1 },
    own: false,
    developer: { account: "m", name: "Maktaba" },
    first_party: true,
  };
  const detail = {
    submission: { ...REVIEW, first_version: 1, route_reasons: '["first_version"]', flags: '["C6:strings_link"]', created: "2026-12-20T10:00:00Z" },
    version: { notes_en: "Review your transcripts.", notes_ar: "راجع نصوصك.", manifest: 'id = "tv.maktaba.review"' },
    report: {
      checks: [
        { id: "C6", result: "warn", code: "strings_link", detail: "notice.quran_credit, ar:notice.quran_credit", strings: [credit] },
        { id: "C1", result: "pass" },
      ],
      capabilities: { required: ["transcript.read"], optional: [] },
    },
    flow_chart: "",
    developer: "Maktaba",
    capability_words: { "transcript.read": { en: "Read transcripts", ar: "قراءة النصوص المفرّغة", risk: "medium" } },
    source: null,
  };
  const routes = () => ({ ...base(["store_reviewer"], [REVIEW] as unknown as typeof ITEMS), "GET /v1/admin/submissions/rv1": () => [200, detail] as [number, unknown] });

  it("the queue shows a warning as its plain label, explained, never as its raw key", async () => {
    vi.stubGlobal("fetch", server(routes()));
    render(<Admin initialLang="en" path="/admin" />);
    await screen.findByText("tv.maktaba.review");
    const table = document.querySelector("table.queue") as HTMLElement;
    expect(within(table).queryByText(/C6:strings_link/)).toBeNull();
    const pill = within(table).getByRole("link", { name: "Text contains a link" });
    expect(pill.getAttribute("href")).toBe("/admin/guide#code-strings_link");
    expect(pill.getAttribute("title")).toBe(CODES.strings_link!.meaning.en);
    expect(document.getElementById(pill.getAttribute("aria-describedby")!)?.textContent).toContain(CODES.strings_link!.meaning.en);
    // its link is the guide's entry
    await act(async () => fireEvent.click(pill));
    expect(location.pathname + location.hash).toBe("/admin/guide#code-strings_link");
    expect(await screen.findByRole("heading", { name: W["guide.title"] })).toBeTruthy();
    expect(document.getElementById("code-strings_link")?.textContent).toContain(CODES.strings_link!.check.en);
  });

  for (const lang of ["en", "ar"] as const) {
    it(`${lang}: What to check gives each reason's guidance and the flagged text itself, its link marked`, async () => {
      vi.stubGlobal("fetch", server(routes()));
      render(<Admin initialLang={lang} path="/admin/submissions/rv1" />);
      const box = (await screen.findByRole("heading", { name: ADMIN_WORDS[lang]["wtc.title"] })).closest("section") as HTMLElement;
      const w = within(box);
      expect(w.getByRole("heading", { name: new RegExp(REASONS.first_version!.label[lang]) })).toBeTruthy();
      expect(w.getByRole("heading", { name: new RegExp(CODES.strings_link!.label[lang]) })).toBeTruthy();
      expect(w.getByText(CODES.strings_link!.check[lang])).toBeTruthy();
      expect(w.getByText(CODES.strings_link!.outcome[lang])).toBeTruthy();
      // the evidence: the key, the English and the Arabic text, the link marked in each
      expect(w.getByText(credit.key)).toBeTruthy();
      const marks = [...box.querySelectorAll("mark")].map((m) => m.textContent);
      expect(marks).toEqual(["tanzil.net", "tanzil.net"]);
      expect(box.querySelector('p[lang="en"]')?.textContent).toContain(credit.en);
      expect(box.querySelector('p[lang="ar"]')?.textContent).toContain(credit.ar);
      expect(w.getAllByRole("link", { name: new RegExp(ADMIN_WORDS[lang]["guide.learn_more"]) }).length).toBe(2);
      // the header's reasons are plain pills too, and the checks list names each check and code
      expect(screen.queryByText("C6:strings_link")).toBeNull();
      const list = document.querySelector("ul.checks") as HTMLElement;
      expect(within(list).getByText(new RegExp(CODES.strings_link!.label[lang]))).toBeTruthy();
    });
  }

  it("the Review guide lists every reason and every code, for a reviewer too", async () => {
    vi.stubGlobal("fetch", server(routes()));
    render(<Admin initialLang="ar" path="/admin/guide" />);
    await screen.findByRole("heading", { name: ADMIN_WORDS.ar["guide.title"] });
    expect(screen.getByRole("link", { name: ADMIN_WORDS.ar["nav.guide"] }).getAttribute("aria-current")).toBe("page");
    const entries = document.querySelectorAll(".guide-entry");
    expect(entries.length).toBe(Object.keys(REASONS).length + Object.keys(CODES).length + Object.keys(OUTCOMES).length);
    for (const [code, g] of Object.entries(CODES)) expect(document.getElementById(`code-${code}`)?.textContent, code).toContain(g.check.ar);
    for (const [r, g] of Object.entries(REASONS)) expect(document.getElementById(`reason-${r}`)?.textContent, r).toContain(g.meaning.ar);
  });
});

describe("one row per plugin (a newer version replaces an older one that waits)", () => {
  const row = (id: string, plugin: string, version: string, extra: object = {}) => ({ ...ITEMS[0]!, id, plugin, version, ...extra });

  it("orders versions by semver, not as text", () => {
    expect(compareVersions("0.3.9", "0.3.10")).toBeLessThan(0);
    expect(compareVersions("1.0.0-rc.1", "1.0.0")).toBeLessThan(0);
    expect(compareVersions("1.0.0-rc.2", "1.0.0-rc.10")).toBeLessThan(0);
    expect(compareVersions("0.3.193", "0.3.193")).toBe(0);
  });

  it("keeps the newest waiting version of each plugin, the older ones under it", () => {
    const g = groupQueue([row("a1", "p.a", "0.3.192"), row("b1", "p.b", "1.0.0"), row("a2", "p.a", "0.3.193"), row("a0", "p.a", "0.3.10")]);
    expect(g.map((i) => [i.id, (i.older ?? []).map((o) => o.id)])).toEqual([
      ["b1", []],
      ["a2", ["a1", "a0"]],
    ]);
  });

  it("shows one row with its older version as secondary text, and what the row replaced", async () => {
    const items = [
      row("old", "tv.maktaba.review", "0.3.192"),
      row("new", "tv.maktaba.review", "0.3.193", { replaced: ["0.3.191"] }),
      row("x", "dev.example.x", "1.0.0"),
    ];
    vi.stubGlobal("fetch", server(base(["store_admin"], items)));
    render(<Admin initialLang="en" path="/admin" />);
    await screen.findByText("dev.example.x");
    const rows = screen.getAllByRole("row").slice(1);
    expect(rows).toHaveLength(2);
    const r = rows.find((x) => within(x).queryByText("tv.maktaba.review"))!;
    expect(within(r).getByText("0.3.193")).toBeTruthy();
    expect(r.textContent).toContain(W["review.older_one"]);
    expect(within(r).getByRole("link", { name: "0.3.192" }).getAttribute("href")).toBe("/admin/submissions/old");
    expect(r.textContent).toContain(`${W["review.replaced"]} 0.3.191`);
    // the select-all approves the rows shown only
    expect(screen.getAllByRole("checkbox", { name: /^Select (tv|dev)\./ })).toHaveLength(2);
  });

  it("the guide explains a replaced version, in both languages", () => {
    expect(OUTCOMES.superseded!.label.en).toBe("Replaced by a newer version");
    expect(OUTCOMES.superseded!.meaning.ar).toMatch(/أحدث/);
  });
});
