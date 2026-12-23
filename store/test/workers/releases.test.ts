// Story 54.45 §2: a Maktaba release submits its plugins with requests signed by the publisher's
// developer key (web/releases.ts). Only that key, only a tv.maktaba.* id, only a submission; the
// checks run as for any developer, a person reviews a plugin's first version and any change of
// its rights, and a plain update is approved automatically.
import { afterEach, describe, expect, it } from "vitest";
import { CHECKS_TIMEOUT_MIN, REQUEUE_MIN, expireChecks, requeueStalled, runChecks } from "../../web/checks";
import { setClockOffset } from "../../web/env";
import { countersign } from "../../web/publish";
import { signedMessage } from "../../web/releases";
import { signedBy, signedFields } from "../../web/signed";
import { inspect, pack } from "../../web/wasm";
import { Signer } from "../../signing/sig";
import vector from "../../../shared/plugins/testdata/developer-request.json";
import { type Dev, E, account, addPasskey, buildPackage, call, developer, grant, putUploads, r2Down, releaseBody, released } from "./helpers";

const enc = new TextEncoder();
const PATH = "/v1/releases/submissions";

interface Opts {
  trusted?: string;
  extra?: string;
}

function manifest(id: string, version: string, o: Opts = {}): string {
  return `schema     = 1
id         = "${id}"
version    = "${version}"
plugin_api = "1.0"
maktaba    = "=${version}"
licence    = "AGPL-3.0-only"
runtime    = "native-python"

[strings]
name    = "fp.name"
summary = "fp.summary"

[trusted]
runner    = "files"
component = "media.thumbnails"
db.read   = ["videos"${o.trusted ?? ""}]
exec      = ["ffmpeg"]

[[stage]]
name        = "thumb_small"
subject     = "video"
export      = "thumb-small"
version     = 1
pool        = "cpu"
${o.extra ?? ""}`;
}

async function pkgOf(dev: Dev, id: string, version: string, o: Opts = {}, code = "PK the wheel's bytes"): Promise<Uint8Array> {
  const dist = `maktaba_fp_${id.replace("tv.maktaba.", "").replace(/-/g, "_")}`;
  const files = {
    "manifest.toml": enc.encode(manifest(id, version, o)),
    "i18n/en.json": enc.encode('{"fp.name":"Thumbnails","fp.summary":"Makes the small pictures."}'),
    "i18n/ar.json": enc.encode('{"fp.name":"الصور المصغّرة","fp.summary":"تصنع الصور الصغيرة."}'),
    "statements.json": enc.encode("[]"),
    [`wheels/${dist}-${version}-py3-none-any.whl`]: enc.encode(code),
  };
  const i = await inspect(await pack(files));
  const { filesSHA256, signFile } = await import("../../signing/sig");
  const sig = await signFile("developer", dev.key, { plugin_id: id, version, files_sha256: await filesSHA256(i.files_json) });
  return pack(files, { "signatures/developer.sig": sig });
}

let thePublisher: Promise<Dev> | undefined;
function publisher(): Promise<Dev> {
  thePublisher ??= (async () => {
    const dev = await developer();
    const admin = await account();
    await grant(admin.id, "store_admin");
    const cookie = (await addPasskey(admin.cookie)).cookie;
    const r = await call("POST", "/v1/admin/maktaba-publisher", { cookie, body: { account: dev.id } });
    if (r.status !== 200) throw new Error(`maktaba-publisher ${r.status} ${JSON.stringify(r.body)}`);
    return dev;
  })();
  return thePublisher;
}

let n = 0;
const freshId = (tag = "thumbs") => `tv.maktaba.${tag}${Date.now() % 1e7}${n++}`;

/** The release tool's three requests, then the checks: the submission's id. */
async function release(dev: Dev, id: string, version: string, pkg: Uint8Array): Promise<string> {
  const s = await released(dev, "POST", PATH, await releaseBody(id, version, pkg));
  expect(s).toMatchObject({ status: 201, body: { plugin_id: id, version, status: "uploading" } });
  await putUploads(s.body.upload as { package: string; source: string }, pkg);
  const u = await released(dev, "POST", `${PATH}/${s.body.id}/uploaded`);
  expect(u).toMatchObject({ status: 200, body: { status: "checking" } });
  await runChecks(E, s.body.id as string);
  return s.body.id as string;
}

const stateOf = async (dev: Dev, sid: string) => (await released(dev, "GET", `${PATH}/${sid}`)).body;

/** A plugin with an approved first version, as a reviewer's approval leaves it. */
async function approvedPlugin(dev: Dev, id: string, version = "0.9.0"): Promise<void> {
  const sid = await release(dev, id, version, await pkgOf(dev, id, version));
  await countersign(E, sid, "reviewed");
  await E.DB_CATALOG.prepare("UPDATE submissions SET status = 'approved' WHERE id = ?").bind(sid).run();
}

afterEach(() => {
  (E as { REVIEW_SAMPLE?: string }).REVIEW_SAMPLE = "0";
});

describe("a release's signed request", () => {
  it("is what the release tool writes (the shared vector)", async () => {
    const seed = new Uint8Array(await crypto.subtle.digest("SHA-256", enc.encode(`maktaba-plugins TEST KEY, never for production: ${vector.label}`)));
    const key = await Signer.fromSeed(seed);
    const f = signedFields(new Request(vector.store, { headers: { Authorization: vector.authorization } }), "MKS-Developer");
    if (!f || f === "invalid") throw new Error("the vector's header does not parse");
    expect(f.key).toBe(key.id);
    const said = (store: string) => signedMessage(store, vector.method, vector.path, f.ts, f.nonce, enc.encode(vector.body));
    expect(await signedBy(key.public, f.sig, await said(vector.store))).toBe(true);
    expect(await signedBy(key.public, f.sig, await said("https://staging.example"))).toBe(false);
  });

  it("is refused unsigned, badly signed, old, replayed, for another path, body or store, and changes nothing", async () => {
    const dev = await publisher();
    const id = freshId();
    const body = await releaseBody(id, "0.9.0", await pkgOf(dev, id, "0.9.0"));
    const nothing = async () =>
      expect((await E.DB_CATALOG.prepare("SELECT count(*) AS n FROM submissions WHERE plugin = ?").bind(id).first<{ n: number }>())!.n).toBe(0);

    expect(await call("POST", PATH, { body })).toMatchObject({ status: 401, body: { error: "developer_signature_invalid" } });
    // a session is no signature: the publisher's own cookie opens nothing here
    expect((await call("POST", PATH, { body, cookie: dev.cookie })).status).toBe(401);
    const other = { key: dev.key, seed: crypto.getRandomValues(new Uint8Array(32)) };
    expect((await released(other, "POST", PATH, body)).body.error).toBe("developer_signature_invalid");
    const at = Math.floor(Date.now() / 1000);
    for (const ts of [at - 301, at + 302]) expect((await released(dev, "POST", PATH, body, { ts })).body.error).toBe("developer_signature_stale");
    expect((await released(dev, "POST", PATH, body, { signedPath: `${PATH}/x/uploaded` })).status).toBe(401);
    expect((await released(dev, "POST", PATH, body, { host: "staging.example" })).status).toBe(401);
    expect((await released(dev, "POST", PATH, body, { sentBody: { ...body, version: "0.9.1" } })).status).toBe(401);
    await nothing();
    const nonce = "abcdefghijklmnop0123";
    expect((await released(dev, "GET", `${PATH}/s_none`, undefined, { nonce })).status).toBe(404);
    expect(await released(dev, "GET", `${PATH}/s_none`, undefined, { nonce })).toMatchObject({
      status: 401,
      body: { error: "developer_signature_replayed" },
    });
  });

  it("is refused by another developer's key, an unknown one and a revoked one", async () => {
    const dev = await publisher();
    const other = await developer();
    const id = freshId();
    const body = await releaseBody(id, "0.9.0", await pkgOf(dev, id, "0.9.0"));
    expect(await released(other, "POST", PATH, body)).toMatchObject({ status: 403, body: { error: "not_maktaba_publisher" } });
    const seed = crypto.getRandomValues(new Uint8Array(32));
    const unknown = { seed, key: await Signer.fromSeed(seed) };
    expect(await released(unknown, "POST", PATH, body)).toMatchObject({ status: 401, body: { error: "developer_key_inactive" } });
    expect((await call("POST", "/v1/developers/keys", { cookie: dev.cookie, body: { id: unknown.key.id, public: unknown.key.public } })).status).toBe(201);
    expect((await call("DELETE", `/v1/developers/keys/${unknown.key.id}`, { cookie: dev.cookie })).status).toBe(200);
    expect((await released(unknown, "POST", PATH, body)).body.error).toBe("developer_key_inactive");
  });

  it("opens only Maktaba's own ids, and only the release's submissions", async () => {
    const dev = await publisher();
    for (const id of [`${dev.prefix}.tool`, "tv.maktaba.community.x.tool", "dev.example.tool", "tv.maktaba"]) {
      const r = await released(dev, "POST", PATH, await releaseBody(id, "1.0.0", enc.encode("x")));
      expect(r, id).toMatchObject({ status: 403, body: { error: "not_maktaba_plugin" } });
    }
    const id = freshId();
    const body = await releaseBody(id, "0.9.0", enc.encode("x"));
    expect((await released(dev, "POST", PATH, { ...body, flow_submission: "f_1" })).body.error).toBe("field_invalid");
    // the account's other plugins are not read with it
    const mine = `${dev.prefix}.tool`;
    const pkg = await buildPackage(mine, "1.0.0", dev.key);
    const s = await call("POST", "/v1/submissions", { cookie: dev.cookie, body: await releaseBody(mine, "1.0.0", pkg) });
    expect(s.status).toBe(201);
    expect((await released(dev, "GET", `${PATH}/${s.body.id}`)).status).toBe(404);
    expect((await released(dev, "POST", `${PATH}/${s.body.id}/uploaded`)).status).toBe(404);
  });

  it("follows the store's switch and the agreement, as any submission", async () => {
    const dev = await publisher();
    const id = freshId();
    const body = await releaseBody(id, "0.9.0", enc.encode("x"));
    await E.DB_CATALOG.prepare("UPDATE developers SET agreement_version = 0 WHERE account = ?").bind(dev.id).run();
    try {
      expect(await released(dev, "POST", PATH, body)).toMatchObject({ status: 403, body: { error: "agreement_required" } });
    } finally {
      await E.DB_CATALOG.prepare("UPDATE developers SET agreement_version = 1 WHERE account = ?").bind(dev.id).run();
    }
  });
});

describe("a release's submission", () => {
  it("runs again: the upload resumes, a finished one answers its state, another package is version_exists", async () => {
    const dev = await publisher();
    const id = freshId();
    const pkg = await pkgOf(dev, id, "0.9.0");
    const body = await releaseBody(id, "0.9.0", pkg);
    const first = await released(dev, "POST", PATH, body);
    const again = await released(dev, "POST", PATH, body);
    expect(again).toMatchObject({ status: 200, body: { id: first.body.id, status: "uploading" } });
    await putUploads(again.body.upload as { package: string; source: string }, pkg);
    expect((await released(dev, "POST", `${PATH}/${first.body.id}/uploaded`)).body.status).toBe("checking");
    // the same call again is not an error, and starts nothing
    expect((await released(dev, "POST", `${PATH}/${first.body.id}/uploaded`)).body.status).toBe("checking");
    const third = await released(dev, "POST", PATH, body);
    expect(third).toMatchObject({ status: 200, body: { id: first.body.id, status: "checking" } });
    expect(third.body.upload).toBeUndefined();
    const other = await releaseBody(id, "0.9.0", await pkgOf(dev, id, "0.9.0", {}, "PK other code"));
    expect(await released(dev, "POST", PATH, other)).toMatchObject({ status: 409, body: { error: "version_exists" } });
  });

  it("sends a plugin's first version to a person", async () => {
    const dev = await publisher();
    const id = freshId();
    const sid = await release(dev, id, "0.9.0", await pkgOf(dev, id, "0.9.0"));
    expect(await stateOf(dev, sid)).toMatchObject({ status: "in_review", review_reasons: ["first_version"] });
  });

  it("the next release's version replaces the one still waiting: one in the queue, no mail (54.16 §3)", async () => {
    const dev = await publisher();
    const id = freshId();
    const old = await release(dev, id, "0.3.192", await pkgOf(dev, id, "0.3.192"));
    const newer = await release(dev, id, "0.3.193", await pkgOf(dev, id, "0.3.193"));
    expect(await stateOf(dev, old)).toMatchObject({ status: "superseded" });
    expect(await stateOf(dev, newer)).toMatchObject({ status: "in_review" });
    const r = await E.DB_CATALOG.prepare("SELECT superseded_by FROM submissions WHERE id = ?").bind(old).first<string>("superseded_by");
    expect(r).toBe(newer);
  });

  it("approves a plain update automatically, not sampled, and lists it", async () => {
    const dev = await publisher();
    const id = freshId();
    await approvedPlugin(dev, id);
    (E as { REVIEW_SAMPLE?: string }).REVIEW_SAMPLE = "1";
    const sid = await release(dev, id, "0.9.1", await pkgOf(dev, id, "0.9.1", {}, "PK the next code"));
    expect(await stateOf(dev, sid)).toMatchObject({ status: "approved", review_reasons: [] });
    const v = await E.DB_CATALOG.prepare("SELECT status, review_level, maktaba FROM versions WHERE plugin = ? AND version = '0.9.1'").bind(id).first();
    expect(v).toEqual({ status: "approved", review_level: "automated", maktaba: "=0.9.1" });
    const catalog = JSON.parse(await (await E.BUCKET.get("catalog-1.json"))!.text());
    const listed = catalog.signed.plugins.find((p: { id: string }) => p.id === id);
    expect(listed.versions.map((x: { version: string }) => x.version).sort()).toEqual(["0.9.0", "0.9.1"]);
  });

  it("sends an update that asks for more to a person: rights, a panel's stage, an open malware report", async () => {
    const dev = await publisher();
    const rights = freshId();
    await approvedPlugin(dev, rights);
    let sid = await release(dev, rights, "0.9.1", await pkgOf(dev, rights, "0.9.1", { trusted: ', "users"' }));
    expect(await stateOf(dev, sid)).toMatchObject({ status: "in_review", review_reasons: ["trusted_changed"] });

    const stage = freshId();
    await approvedPlugin(dev, stage);
    const extra = '\n[[stage]]\nname = "thumb_big"\nsubject = "video"\nexport = "thumb-big"\nversion = 1\npool = "cpu"\n';
    sid = await release(dev, stage, "0.9.1", await pkgOf(dev, stage, "0.9.1", { extra }));
    expect(await stateOf(dev, sid)).toMatchObject({ status: "in_review", review_reasons: ["flagged_c9"] });

    const reported = freshId();
    await approvedPlugin(dev, reported);
    await E.DB_CATALOG.prepare("INSERT INTO reports (id, plugin, reason, urgent, created) VALUES (?, ?, 'malware', 1, ?)")
      .bind(`r_${reported}`, reported, new Date().toISOString())
      .run();
    sid = await release(dev, reported, "0.9.1", await pkgOf(dev, reported, "0.9.1"));
    expect(await stateOf(dev, sid)).toMatchObject({ status: "in_review", review_reasons: ["open_report"] });
  });

  it("the same update from the console goes to a person: only the release's path is automatic", async () => {
    const dev = await publisher();
    const id = freshId();
    await approvedPlugin(dev, id);
    const pkg = await pkgOf(dev, id, "0.9.1");
    const s = await call("POST", "/v1/submissions", { cookie: dev.cookie, body: await releaseBody(id, "0.9.1", pkg) });
    await putUploads(s.body.upload as { package: string; source: string }, pkg);
    expect((await call("POST", `/v1/submissions/${s.body.id}/uploaded`, { cookie: dev.cookie })).status).toBe(200);
    await runChecks(E, s.body.id as string);
    expect(await stateOf(dev, s.body.id as string)).toMatchObject({ status: "in_review", review_reasons: ["runner_unavailable"] });
  });

  it("is checked and signed as submitted: a package put in its place after the upload is refused", async () => {
    const dev = await publisher();
    const id = freshId();
    const pkg = await pkgOf(dev, id, "0.9.0");
    const swapped = await pkgOf(dev, id, "0.9.0", {}, "PK swapped");
    const key = async (sid: string) =>
      (await E.DB_CATALOG.prepare("SELECT package_key FROM submissions WHERE id = ?").bind(sid).first<{ package_key: string }>())!.package_key;
    const sid = await release(dev, id, "0.9.0", pkg);
    await E.PRIVATE.put(await key(sid), swapped);
    await expect(countersign(E, sid, "reviewed")).rejects.toThrow(/package_changed/);

    const s = await released(dev, "POST", PATH, await releaseBody(id, "0.9.1", pkg));
    await putUploads(s.body.upload as { package: string; source: string }, pkg);
    await released(dev, "POST", `${PATH}/${s.body.id}/uploaded`);
    await E.PRIVATE.put(await key(s.body.id as string), swapped);
    await runChecks(E, s.body.id as string);
    expect(await stateOf(dev, s.body.id as string)).toMatchObject({ status: "rejected", reasons: ["package_changed"] });
  });
});

describe("an approval", () => {
  it("is told only once its package is published; a failed publication runs again", async () => {
    const dev = await publisher();
    const id = freshId();
    await approvedPlugin(dev, id);
    const pkg = await pkgOf(dev, id, "0.9.1");
    const body = await releaseBody(id, "0.9.1", pkg);
    const s = await released(dev, "POST", PATH, body);
    const sid = s.body.id as string;
    await putUploads(s.body.upload as { package: string; source: string }, pkg);
    await released(dev, "POST", `${PATH}/${sid}/uploaded`);
    await expect(runChecks(r2Down((k) => k.endsWith(".mkplugin")), sid)).rejects.toThrow("R2 is down");
    const version = () =>
      E.DB_CATALOG.prepare("SELECT status, released FROM versions WHERE plugin = ? AND version = '0.9.1'").bind(id).first<{ status: string; released: string | null }>();
    expect((await stateOf(dev, sid)).status).toBe("checking");
    expect((await released(dev, "POST", PATH, body)).body.status).toBe("checking");
    expect(await version()).toMatchObject({ status: "checking", released: null });
    // the queue delivers it again
    await runChecks(E, sid);
    expect((await stateOf(dev, sid)).status).toBe("approved");
    expect(await version()).toMatchObject({ status: "approved", released: expect.any(String) as string });
  });

  it("whose catalog was not written is not decided again: the catalog is", async () => {
    const dev = await publisher();
    const id = freshId();
    await approvedPlugin(dev, id);
    const sid = await release(dev, id, "0.9.1", await pkgOf(dev, id, "0.9.1"));
    const { decided_at } = (await E.DB_CATALOG.prepare("SELECT checked_at AS decided_at FROM submissions WHERE id = ?").bind(sid).first<{ decided_at: string }>())!;
    const catalog = async () => JSON.parse(await (await E.BUCKET.get("catalog-1.json"))!.text()) as { signed: { version: number } };
    const before = (await catalog()).signed.version;
    const again = await runChecks(E, sid);
    expect(again.checks.some((c) => c.result === "block")).toBe(false);
    expect((await catalog()).signed.version).toBeGreaterThan(before);
    expect(await E.DB_CATALOG.prepare("SELECT status, checked_at FROM submissions WHERE id = ?").bind(sid).first()).toEqual({ status: "approved", checked_at: decided_at });
  });
});

describe("a version the store freed", () => {
  it("is submitted again by the release's next run; one refused for its own fault is not", async () => {
    const dev = await publisher();
    const id = freshId();
    const pkg = await pkgOf(dev, id, "0.9.0");
    const body = await releaseBody(id, "0.9.0", pkg);
    const s = await released(dev, "POST", PATH, body);
    await E.DB_CATALOG.prepare("UPDATE submissions SET status = 'rejected' WHERE id = ?").bind(s.body.id).run();
    expect((await released(dev, "POST", PATH, body)).body).toMatchObject({ id: s.body.id, status: "rejected" });
    await E.DB_CATALOG.prepare("DELETE FROM versions WHERE plugin = ?").bind(id).run();
    const next = await released(dev, "POST", PATH, body);
    expect(next).toMatchObject({ status: 201, body: { status: "uploading" } });
    expect(next.body.id).not.toBe(s.body.id);
  });
});

describe("a fault of the store's own", () => {
  const MIN = 60_000;
  afterEach(() => setClockOffset(0));
  /** The submissions the sweep queues again now. */
  const requeued = async () => {
    const queued: string[] = [];
    await requeueStalled({ ...E, Q_CHECKS: { send: async (m: { submission: string }) => void queued.push(m.submission) } } as unknown as typeof E);
    return queued;
  };
  /** Its state as the store holds it (a request signed now is stale once the clock moves). */
  const state = async (sid: string) => {
    const r = (await E.DB_CATALOG.prepare("SELECT status, reasons, route_reasons FROM submissions WHERE id = ?").bind(sid).first<{ status: string; reasons: string; route_reasons: string }>())!;
    return { status: r.status, reasons: JSON.parse(r.reasons || "[]") as string[], review_reasons: JSON.parse(r.route_reasons || "[]") as string[] };
  };
  async function sent(dev: Dev, id: string) {
    const pkg = await pkgOf(dev, id, "0.9.0");
    const body = await releaseBody(id, "0.9.0", pkg);
    const s = await released(dev, "POST", PATH, body);
    await putUploads(s.body.upload as { package: string; source: string }, pkg);
    await released(dev, "POST", `${PATH}/${s.body.id as string}/uploaded`);
    return { sid: s.body.id as string, body, pkg };
  }

  it("does not refuse the version: its checks run again", async () => {
    const dev = await publisher();
    const { sid } = await sent(dev, freshId());
    const keys = await (await E.BUCKET.get("store-keys.json"))!.text();
    try {
      await E.BUCKET.delete("store-keys.json");
      await expect(runChecks(E, sid)).rejects.toThrow(/store-keys.json/);
    } finally {
      await E.BUCKET.put("store-keys.json", keys);
    }
    expect((await state(sid)).status).toBe("checking");
    // not while the queue may still be trying
    setClockOffset((REQUEUE_MIN - 1) * MIN);
    expect(await requeued()).not.toContain(sid);
    setClockOffset((REQUEUE_MIN + 1) * MIN);
    expect(await requeued()).toContain(sid);
    // once for each wait, not on every tick
    expect(await requeued()).not.toContain(sid);
    await runChecks(E, sid);
    expect(await state(sid)).toMatchObject({ status: "in_review", review_reasons: ["first_version"] });
    // finished, or waiting for the isolated runner: not queued again
    setClockOffset((2 * REQUEUE_MIN + 2) * MIN);
    expect(await requeued()).not.toContain(sid);
    await E.DB_CATALOG.prepare("UPDATE submissions SET status = 'checking', checked_at = NULL, flow_state = '', runner_state = 'dispatched' WHERE id = ?").bind(sid).run();
    expect(await requeued()).not.toContain(sid);
  });

  it("after the last check, in writing the report, is no different", async () => {
    const dev = await publisher();
    const { sid } = await sent(dev, freshId());
    // a native package has no isolated run: that is noted before its report is written
    await expect(runChecks(r2Down((k) => k.startsWith("reports/")), sid)).rejects.toThrow("R2 is down");
    expect(await E.DB_CATALOG.prepare("SELECT status, runner_state FROM submissions WHERE id = ?").bind(sid).first()).toEqual({ status: "checking", runner_state: "skipped" });
    setClockOffset((REQUEUE_MIN + 1) * MIN);
    expect(await requeued()).toContain(sid);
    await runChecks(E, sid);
    expect((await state(sid)).status).toBe("in_review");
  });

  it("that lasts ends the checks as any that never finish, and the release sends the version again", async () => {
    const dev = await publisher();
    const { sid, body, pkg } = await sent(dev, freshId());
    const down = r2Down((k) => k.startsWith("reports/"));
    await expect(runChecks(down, sid)).rejects.toThrow("R2 is down");
    setClockOffset((REQUEUE_MIN + 1) * MIN);
    expect(await requeued()).toContain(sid);
    setClockOffset((2 * REQUEUE_MIN + 2) * MIN);
    expect(await requeued()).toContain(sid);
    await expect(runChecks(down, sid)).rejects.toThrow("R2 is down");
    // the timeout's turn: one sweep takes it and the other leaves it
    setClockOffset((CHECKS_TIMEOUT_MIN + 4) * MIN);
    expect(await requeued()).not.toContain(sid);
    await expireChecks(E);
    expect(await state(sid)).toMatchObject({ status: "rejected", reasons: ["runner_timeout"] });
    expect(await requeued()).not.toContain(sid);
    setClockOffset(0);
    const next = await released(dev, "POST", PATH, body);
    expect(next).toMatchObject({ status: 201, body: { status: "uploading" } });
    await putUploads(next.body.upload as { package: string; source: string }, pkg);
    await released(dev, "POST", `${PATH}/${next.body.id as string}/uploaded`);
    await runChecks(E, next.body.id as string);
    expect((await state(next.body.id as string)).status).toBe("in_review");
  });

  it("checks the sweep ended while they ran publish nothing", async () => {
    const dev = await publisher();
    const id = freshId();
    await approvedPlugin(dev, id);
    const pkg = await pkgOf(dev, id, "0.9.1");
    const s = await released(dev, "POST", PATH, await releaseBody(id, "0.9.1", pkg));
    const sid = s.body.id as string;
    await putUploads(s.body.upload as { package: string; source: string }, pkg);
    await released(dev, "POST", `${PATH}/${sid}/uploaded`);
    // the sweep claims it while its last check is noted
    const DB_CATALOG = new Proxy(E.DB_CATALOG, {
      get: (d, k) => {
        if (k === "prepare") return (q: string) => d.prepare(q.replace("SET runner_state = 'skipped'", "SET runner_state = 'timed_out'"));
        const v = Reflect.get(d, k) as unknown;
        return typeof v === "function" ? (v as (...a: unknown[]) => unknown).bind(d) : v;
      },
    });
    await expect(runChecks({ ...E, DB_CATALOG } as typeof E, sid)).rejects.toThrow("timed out");
    expect(await E.DB_CATALOG.prepare("SELECT status, released FROM versions WHERE plugin = ? AND version = '0.9.1'").bind(id).first()).toEqual({ status: "checking", released: null });
  });
});
