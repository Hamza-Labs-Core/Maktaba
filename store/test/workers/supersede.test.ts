// Story 54.16 §3, superseding (web/supersede.ts): a newer version of a plugin past its checks
// replaces an older one that still waits; the queue shows the newer one only.
import { describe, expect, it } from "vitest";
import { runChecks } from "../../web/checks";
import { newId } from "../../web/crypto";
import { olderThan, supersede, supersedeWaiting } from "../../web/supersede";
import { type Dev, E, account, addPasskey, buildPackage, call, component, developer, grant, submit } from "./helpers";


async function sent(dev: Dev, name: string, version: string, opts: Parameters<typeof buildPackage>[3] = {}): Promise<string> {
  const id = `${dev.prefix}.${name}`;
  return submit(
    dev,
    id,
    version,
    await buildPackage(id, version, dev.key, {
      capabilities: { optional: ["tags.write"] },
      ...opts,
      files: { "plugin.wasm": component("good"), ...(opts.files ?? {}) },
    }),
  );
}

async function checked(dev: Dev, name: string, version: string, opts: Parameters<typeof buildPackage>[3] = {}): Promise<string> {
  const sid = await sent(dev, name, version, opts);
  await runChecks(E, sid);
  return sid;
}

const row = (sid: string) =>
  E.DB_CATALOG.prepare("SELECT status, decision, superseded_by, decided_at, plugin, version FROM submissions WHERE id = ?")
    .bind(sid)
    .first<{ status: string; decision: string; superseded_by: string | null; decided_at: string | null; plugin: string; version: string }>();

const versionOf = (plugin: string, version: string) =>
  E.DB_CATALOG.prepare("SELECT status FROM versions WHERE plugin = ? AND version = ?").bind(plugin, version).first<string>("status");

async function reviewer(): Promise<{ id: string; cookie: string }> {
  const r = await account();
  await grant(r.id, "store_reviewer");
  return { id: r.id, cookie: (await addPasskey(r.cookie)).cookie };
}

async function mailsTo(to: string): Promise<{ template: string; params: Record<string, string> }[]> {
  const out = [];
  for (const o of (await E.PRIVATE.list({ prefix: "mail-outbox/" })).objects) {
    const m = JSON.parse(await (await E.PRIVATE.get(o.key))!.text());
    if (m.to === to) out.push(m);
  }
  return out;
}

describe("semver order", () => {
  it("is semver, not text: 0.3.10 is newer than 0.3.9, a pre-release older than its release", () => {
    expect(olderThan("0.3.9", "0.3.10")).toBe(true);
    expect(olderThan("0.3.10", "0.3.9")).toBe(false);
    expect(olderThan("1.0.0-rc.1", "1.0.0")).toBe(true);
    expect(olderThan("0.3.193", "0.3.193")).toBe(false);
  });
});

describe("a newer version past its checks", () => {
  it("supersedes the older one waiting: its status, decided_at, the newer id, an audit row, the version withdrawn, no mail", async () => {
    const dev = await developer();
    const old = await checked(dev, "two", "0.3.192");
    expect((await row(old))!.status).toBe("in_review");
    const before = (await mailsTo(dev.email)).length;
    const newer = await checked(dev, "two", "0.3.193");
    const o = (await row(old))!;
    expect(o).toMatchObject({ status: "superseded", decision: "superseded", superseded_by: newer });
    expect(o.decided_at).toBeTruthy();
    expect((await row(newer))!.status).toBe("in_review");
    expect(await versionOf(o.plugin, "0.3.192")).toBe("withdrawn");
    const a = await E.DB_ACCOUNTS.prepare("SELECT actor, result FROM audit WHERE action = 'review.superseded' AND target = ?")
      .bind(`${old}:${newer}`)
      .first();
    expect(a).toEqual({ actor: "system", result: "ok" });
    // the developer is told nothing about the old one
    const after = await mailsTo(dev.email);
    expect(after.length).toBe(before);
    expect(after.some((m) => JSON.stringify(m).includes("0.3.192") && JSON.stringify(m).includes("supersed"))).toBe(false);
  });

  it("the queue shows the newer one only, which names the version it replaced; the details show both ways", async () => {
    const dev = await developer();
    const rv = await reviewer();
    const old = await checked(dev, "queue", "1.0.0");
    const newer = await checked(dev, "queue", "1.1.0");
    const q = await call("GET", "/v1/admin/queue", { cookie: rv.cookie });
    const mine = (q.body.items as { id: string; replaced: string[] }[]).filter((x) => x.id === old || x.id === newer);
    expect(mine).toEqual([expect.objectContaining({ id: newer, replaced: ["1.0.0"] })]);
    const d = await call("GET", `/v1/admin/submissions/${newer}`, { cookie: rv.cookie });
    expect(d.body.replaced).toEqual([expect.objectContaining({ id: old, version: "1.0.0" })]);
    const od = await call("GET", `/v1/admin/submissions/${old}`, { cookie: rv.cookie });
    expect(od.body.superseded_by).toEqual({ id: newer, version: "1.1.0", status: "in_review" });
    // the developer's list: the old one names its replacement
    const me = await call("GET", "/v1/developers/me", { cookie: dev.cookie });
    const it = (me.body.submissions as { id: string; status: string; superseded_by_version: string | null }[]).find((x) => x.id === old);
    expect(it).toMatchObject({ status: "superseded", superseded_by_version: "1.1.0" });
    const gd = await call("GET", `/v1/submissions/${newer}`, { cookie: dev.cookie });
    expect(gd.body.replaced).toEqual([expect.objectContaining({ id: old, version: "1.0.0" })]);
  });

  it("a broken newer upload replaces nothing: the older one still waits", async () => {
    const dev = await developer();
    const old = await checked(dev, "broken", "1.0.0");
    const bad = await checked(dev, "broken", "1.1.0", { files: { "plugin.wasm": component("forbidden-http") } });
    expect((await row(bad))!.status).toBe("rejected");
    expect((await row(old))!.status).toBe("in_review");
  });

  it("an older version arriving late never supersedes the newer one: it is superseded itself", async () => {
    const dev = await developer();
    const newer = await checked(dev, "late", "2.0.0");
    const old = await checked(dev, "late", "1.9.0");
    expect((await row(newer))!.status).toBe("in_review");
    expect((await row(old))!).toMatchObject({ status: "superseded", superseded_by: newer });
  });

  it("an older one still in its checks is superseded, and its checks finishing do not bring it back", async () => {
    const dev = await developer();
    const old = await sent(dev, "racing", "1.0.0");
    const newer = await checked(dev, "racing", "1.1.0");
    expect((await row(old))!).toMatchObject({ status: "superseded", superseded_by: newer });
    await runChecks(E, old);
    const o = (await row(old))!;
    expect(o.status).toBe("superseded");
    expect(await versionOf(o.plugin, "1.0.0")).toBe("withdrawn");
  });

  it("never an approved or published version", async () => {
    const dev = await developer();
    const rv = await reviewer();
    const first = await checked(dev, "kept", "1.0.0");
    expect((await call("POST", `/v1/admin/submissions/${first}/approve`, { cookie: rv.cookie })).status).toBe(200);
    await checked(dev, "kept", "1.1.0", { capabilities: { optional: ["tags.write", "transcript.read"] } });
    expect((await row(first))!.status).toBe("approved");
    expect(await versionOf(`${dev.prefix}.kept`, "1.0.0")).toBe("approved");
  });

  it("an approval of the newer one supersedes what it replaced, as the reviewer", async () => {
    const dev = await developer();
    const rv = await reviewer();
    const newer = await checked(dev, "byhand", "1.1.0");
    // a row from before the rule: both wait
    const old = await checked(dev, "byhand", "1.0.0");
    await E.DB_CATALOG.prepare("UPDATE submissions SET status = 'in_review', decision = '', superseded_by = NULL WHERE id = ?").bind(old).run();
    expect((await call("POST", `/v1/admin/submissions/${newer}/approve`, { cookie: rv.cookie })).status).toBe(200);
    expect((await row(old))!).toMatchObject({ status: "superseded", superseded_by: newer });
    const a = await E.DB_ACCOUNTS.prepare("SELECT count(*) AS n FROM audit WHERE action = 'review.superseded' AND target = ? AND actor = ?")
      .bind(`${old}:${newer}`, rv.id)
      .first<number>("n");
    expect(a).toBe(1);
  });

  it("an asked one: its question shows on the newer one, and its answer is refused", async () => {
    const dev = await developer();
    const rv = await reviewer();
    const old = await checked(dev, "asked", "1.0.0");
    expect(
      (await call("POST", `/v1/admin/submissions/${old}/ask`, { cookie: rv.cookie, body: { question: "Why tags.write?" } })).status,
    ).toBe(200);
    const newer = await checked(dev, "asked", "1.0.1");
    expect((await row(old))!.status).toBe("superseded");
    const d = await call("GET", `/v1/admin/submissions/${newer}`, { cookie: rv.cookie });
    expect(d.body.replaced).toEqual([expect.objectContaining({ id: old, question: "Why tags.write?" })]);
    const gd = await call("GET", `/v1/submissions/${newer}`, { cookie: dev.cookie });
    expect(gd.body.replaced).toEqual([expect.objectContaining({ id: old, question: "Why tags.write?" })]);
    const ans = await call("POST", `/v1/submissions/${old}/answer`, { cookie: dev.cookie, body: { answer: "To tag." } });
    expect(ans).toMatchObject({ status: 409, body: { error: "submission_state", status: "superseded" } });
  });
});

describe("a flow's members", () => {
  // rows as a flow leaves them: two members of one flow submission, waiting together
  async function waiting(plugin: string, version: string, status: string, flow: string | null = null): Promise<string> {
    const id = newId("sub");
    await E.DB_CATALOG.prepare(
      `INSERT INTO submissions (id, plugin, version, uploaded_by, package_key, source_key, package_sha256, package_size, source_size, status, created, flow_submission)
       VALUES (?, ?, ?, 'acc_test', '', '', '', 0, 0, ?, ?, ?)`,
    )
      .bind(id, plugin, version, status, new Date().toISOString(), flow)
      .run();
    return id;
  }
  const n = () => `dev.flow${Date.now() % 1e8}${Math.floor(Math.random() * 1e4)}`;

  it("are superseded only together: one member's newer version alone replaces nothing", async () => {
    const a = n();
    const b = n();
    const flow = newId("fs");
    const oa = await waiting(a, "1.0.0", "in_review", flow);
    const ob = await waiting(b, "1.0.0", "in_review", flow);
    const na = await waiting(a, "1.1.0", "in_review");
    expect(await supersede(E, a)).toEqual([]);
    expect((await row(oa))!.status).toBe("in_review");
    const nb = await waiting(b, "1.1.0", "in_review");
    expect((await supersede(E, b)).sort()).toEqual([oa, ob].sort());
    expect((await row(oa))!.superseded_by).toBe(na);
    expect((await row(ob))!.superseded_by).toBe(nb);
  });

  it("a newer version in the same flow submission replaces nothing of it", async () => {
    const a = n();
    const flow = newId("fs");
    const old = await waiting(a, "1.0.0", "in_review", flow);
    await waiting(a, "1.1.0", "in_review", flow);
    expect(await supersede(E, a)).toEqual([]);
    expect((await row(old))!.status).toBe("in_review");
  });
});

describe("the Cron Trigger's sweep", () => {
  it("supersedes a backlog from before the rule (a release's 0.3.192 behind its 0.3.193), once", async () => {
    const ids = [0, 1, 2].map(() => `tv.maktaba.sweep${Date.now() % 1e8}${Math.floor(Math.random() * 1e6)}`);
    const pairs: [string, string][] = [];
    for (const plugin of ids) {
      const old = newId("sub");
      const newer = newId("sub");
      for (const [id, version] of [
        [old, "0.3.192"],
        [newer, "0.3.193"],
      ])
        await E.DB_CATALOG.prepare(
          `INSERT INTO submissions (id, plugin, version, uploaded_by, package_key, source_key, package_sha256, package_size, source_size, status, created, channel)
           VALUES (?, ?, ?, 'acc_test', '', '', '', 0, 0, 'in_review', ?, 'release')`,
        )
          .bind(id, plugin, version, new Date().toISOString())
          .run();
      pairs.push([old, newer]);
    }
    expect(await supersedeWaiting(E)).toBeGreaterThanOrEqual(3);
    for (const [old, newer] of pairs) {
      expect((await row(old))!).toMatchObject({ status: "superseded", superseded_by: newer });
      expect((await row(newer))!.status).toBe("in_review");
      expect(
        await E.DB_ACCOUNTS.prepare("SELECT count(*) AS n FROM audit WHERE action = 'review.superseded' AND target = ?")
          .bind(`${old}:${newer}`)
          .first<number>("n"),
      ).toBe(1);
    }
    // a second sweep finds nothing of theirs
    await supersedeWaiting(E);
    for (const [old, newer] of pairs)
      expect(
        await E.DB_ACCOUNTS.prepare("SELECT count(*) AS n FROM audit WHERE action = 'review.superseded' AND target = ?")
          .bind(`${old}:${newer}`)
          .first<number>("n"),
      ).toBe(1);
  });
});

describe("the migration", () => {
  it("allows 'superseded' and keeps the table's other checks", async () => {
    const id = newId("sub");
    await expect(
      E.DB_CATALOG.prepare(
        `INSERT INTO submissions (id, plugin, version, uploaded_by, package_key, source_key, package_sha256, package_size, source_size, status, created)
         VALUES (?, 'dev.m.x', '1.0.0', 'a', '', '', '', 0, 0, 'superseded', ?)`,
      )
        .bind(id, new Date().toISOString())
        .run(),
    ).resolves.toBeTruthy();
    await expect(
      E.DB_CATALOG.prepare(
        `INSERT INTO submissions (id, plugin, version, uploaded_by, package_key, source_key, package_sha256, package_size, source_size, status, created)
         VALUES (?, 'dev.m.x', '1.0.1', 'a', '', '', '', 0, 0, 'gone', ?)`,
      )
        .bind(newId("sub"), new Date().toISOString())
        .run(),
    ).rejects.toThrow(/CHECK/);
    await expect(
      E.DB_CATALOG.prepare(
        `INSERT INTO submissions (id, plugin, version, uploaded_by, package_key, source_key, package_sha256, package_size, source_size, status, created, channel)
         VALUES (?, 'dev.m.x', '1.0.2', 'a', '', '', '', 0, 0, 'checking', ?, 'mail')`,
      )
        .bind(newId("sub"), new Date().toISOString())
        .run(),
    ).rejects.toThrow(/CHECK/);
  });
});

