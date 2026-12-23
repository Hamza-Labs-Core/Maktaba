// Approve selected as one request (POST /v1/admin/submissions/approve): one passkey check for
// the batch, each id decided as the single route decides it, each answering its own result, an
// id already approved answering approved, and the catalog regenerated once.
import { describe, expect, it } from "vitest";
import { context } from "../../web/auth";
import { runChecks } from "../../web/checks";
import type { Env } from "../../web/env";
import { APPROVE_BATCH_MAX, approveBatch } from "../../web/review";
import { type Dev, E, ORIGIN, account, addPasskey, ageFactor, buildPackage, call, component, developer, grant, submit } from "./helpers";

async function checked(dev: Dev, name: string, version = "1.0.0"): Promise<string> {
  const id = `${dev.prefix}.${name}`;
  const sid = await submit(
    dev,
    id,
    version,
    await buildPackage(id, version, dev.key, { capabilities: { optional: ["tags.write"] }, files: { "plugin.wasm": component("good") } }),
  );
  await runChecks(E, sid);
  return sid;
}

async function reviewer(role = "store_reviewer"): Promise<{ id: string; cookie: string }> {
  const r = await account();
  await grant(r.id, role);
  return { id: r.id, cookie: (await addPasskey(r.cookie)).cookie };
}

const statusOf = (sid: string) => E.DB_CATALOG.prepare("SELECT status FROM submissions WHERE id = ?").bind(sid).first<string>("status");

/** A check that failed in a waiting submission's report: the queue would not offer it. */
async function failCheck(sid: string): Promise<void> {
  const key = (await E.DB_CATALOG.prepare("SELECT report_key FROM submissions WHERE id = ?").bind(sid).first<string>("report_key"))!;
  const r = JSON.parse(await (await E.PRIVATE.get(key))!.text());
  r.checks.push({ id: "C8", result: "block", code: "plugin_trap" });
  await E.PRIVATE.put(key, JSON.stringify(r));
}

const batch = (cookie: string, ids: unknown) => call("POST", "/v1/admin/submissions/approve", { cookie, body: { ids } });

describe("approve selected, as one request", () => {
  it("decides each id on its own: approved, a failed check, unknown, already approved; one bad row sinks nothing", async () => {
    const dev = await developer();
    const rv = await reviewer();
    const a = await checked(dev, "ok-a");
    const b = await checked(dev, "ok-b");
    const bad = await checked(dev, "failed");
    await failCheck(bad);
    const done = await checked(dev, "done");
    expect((await call("POST", `/v1/admin/submissions/${done}/approve`, { cookie: rv.cookie })).status).toBe(200);
    const res = await batch(rv.cookie, [a, bad, "sub_nope", done, b]);
    expect(res.status).toBe(200);
    expect(res.body.results).toEqual([
      { id: a, result: "approved", approved: [a] },
      { id: bad, result: "refused", code: "checks_failed" },
      { id: "sub_nope", result: "refused", code: "not_found" },
      { id: done, result: "approved", approved: [done] },
      { id: b, result: "approved", approved: [b] },
    ]);
    expect(await statusOf(a)).toBe("approved");
    expect(await statusOf(b)).toBe("approved");
    expect(await statusOf(bad)).toBe("in_review");
    // one audit row per approved submission, as the single route writes, and one for the batch
    for (const sid of [a, b]) {
      const n = await E.DB_ACCOUNTS.prepare("SELECT count(*) AS n FROM audit WHERE action = 'review.approve' AND target LIKE ? AND actor = ?")
        .bind(`${sid}:%`, rv.id)
        .first<number>("n");
      expect(n).toBe(1);
    }
    expect(
      await E.DB_ACCOUNTS.prepare("SELECT target FROM audit WHERE action = 'review.approve_batch' AND actor = ?").bind(rv.id).first<string>("target"),
    ).toBe("3/5");
    // the same batch again (a retry after a dropped answer) is safe: each approved answers approved
    const again = await batch(rv.cookie, [a, b]);
    expect((again.body.results as { result: string }[]).map((x) => x.result)).toEqual(["approved", "approved"]);
  });

  it("refuses a reviewer's own submission in the batch, and approves the rest", async () => {
    const dev = await developer();
    await grant(dev.id, "store_reviewer");
    const cookie = (await addPasskey(dev.cookie)).cookie;
    const other = await developer();
    const mine = await checked(dev, "mine");
    const theirs = await checked(other, "theirs");
    const res = await batch(cookie, [mine, theirs]);
    expect(res.body.results).toEqual([
      { id: mine, result: "refused", code: "own_submission" },
      { id: theirs, result: "approved", approved: [theirs] },
    ]);
  });

  it("a store admin's own is approved, audited as self_approved", async () => {
    const dev = await developer();
    await grant(dev.id, "store_admin");
    const cookie = (await addPasskey(dev.cookie)).cookie;
    const mine = await checked(dev, "selfie");
    const res = await batch(cookie, [mine]);
    expect(res.body.results).toEqual([{ id: mine, result: "approved", approved: [mine] }]);
    const r = await E.DB_ACCOUNTS.prepare("SELECT result FROM audit WHERE action = 'review.approve' AND target LIKE ?").bind(`${mine}:%`).first<string>("result");
    expect(r).toBe("self_approved");
  });

  it("needs the passkey once for the whole batch: a stale one approves nothing", async () => {
    const dev = await developer();
    const rv = await reviewer();
    const a = await checked(dev, "stale-a");
    const b = await checked(dev, "stale-b");
    await ageFactor(rv.cookie, 6);
    const res = await batch(rv.cookie, [a, b]);
    expect(res).toMatchObject({ status: 401, body: { error: "reauth_required" } });
    expect(await statusOf(a)).toBe("in_review");
    expect(await statusOf(b)).toBe("in_review");
  });

  it("is staff only, and takes at most APPROVE_BATCH_MAX ids, each an id", async () => {
    const dev = await developer();
    expect((await batch(dev.cookie, ["x"])).status).toBe(403);
    const rv = await reviewer();
    const many = Array.from({ length: APPROVE_BATCH_MAX + 1 }, (_, n) => `sub_${n}`);
    expect(await batch(rv.cookie, many)).toMatchObject({ status: 400, body: { error: "too_many", max: APPROVE_BATCH_MAX } });
    expect(await batch(rv.cookie, [])).toMatchObject({ status: 400, body: { error: "field_invalid" } });
    expect(await batch(rv.cookie, [{ id: 1 }])).toMatchObject({ status: 400, body: { error: "field_invalid" } });
    expect(await batch(rv.cookie, "sub_1")).toMatchObject({ status: 400, body: { error: "field_invalid" } });
    // the cap itself is fine (each unknown)
    const cap = await batch(rv.cookie, many.slice(0, APPROVE_BATCH_MAX));
    expect(cap.status).toBe(200);
    expect((cap.body.results as unknown[]).length).toBe(APPROVE_BATCH_MAX);
  });

  it("regenerates the catalog once for the batch, not once per version", async () => {
    const dev = await developer();
    const rv = await reviewer();
    const ids = [await checked(dev, "cat-a"), await checked(dev, "cat-b"), await checked(dev, "cat-c")];
    let regenerations = 0;
    const writer = new Proxy(E.CATALOG_WRITER, {
      get(target, prop, receiver) {
        if (prop === "get")
          return (id: DurableObjectId) => {
            const stub = target.get(id);
            return new Proxy(stub, {
              get(s, p) {
                if (p === "regenerate")
                  return () => {
                    regenerations++;
                    return (s as unknown as { regenerate: () => Promise<unknown> }).regenerate();
                  };
                const v = Reflect.get(s, p);
                return typeof v === "function" ? v.bind(s) : v;
              },
            });
          };
        const v = Reflect.get(target, prop, receiver);
        return typeof v === "function" ? v.bind(target) : v;
      },
    });
    const env = { ...E, CATALOG_WRITER: writer } as Env;
    const req = new Request(`${ORIGIN}/v1/admin/submissions/approve`, {
      method: "POST",
      headers: { Origin: ORIGIN, "CF-Connecting-IP": "10.20.30.40", Cookie: `__Host-mks_session=${rv.cookie}`, "Content-Type": "application/json" },
      body: JSON.stringify({ ids }),
    });
    const res = await approveBatch(await context(env, req));
    const out = (await res.json()) as { results: { result: string }[]; catalog_version: number };
    expect(out.results.map((r) => r.result)).toEqual(["approved", "approved", "approved"]);
    expect(regenerations).toBe(1);
    expect(out.catalog_version).toBeGreaterThan(0);
    // nothing approved: no regeneration at all
    regenerations = 0;
    const none = new Request(req.url, { method: "POST", headers: req.headers, body: JSON.stringify({ ids: ["sub_none"] }) });
    await approveBatch(await context(env, none));
    expect(regenerations).toBe(0);
  });
});
