// Story 54.16 §1: checks whose report never comes end after CHECKS_TIMEOUT_MIN with
// `runner_timeout`, the developer is emailed in both languages and may send the same version
// again; an upload never finished is withdrawn; a late report changes nothing.
import { afterEach, describe, expect, it } from "vitest";
import { CHECKS_TIMEOUT_MIN, type Report, UPLOAD_TIMEOUT_MIN, expireChecks, runChecks } from "../../web/checks";
import { setClockOffset } from "../../web/env";
import worker from "../../web/index";
import { type Dev, E, buildPackage, call, component, developer, mailTo, submit } from "./helpers";

const MIN = 60_000;
const realFetch = globalThis.fetch;
afterEach(() => {
  setClockOffset(0);
  globalThis.fetch = realFetch;
  E.RUNNER = "none";
  delete E.RUNNER_DISPATCH_TOKEN;
});

const pkgOf = (dev: Dev, id: string) =>
  buildPackage(id, "1.0.0", dev.key, { capabilities: { optional: ["tags.write"] }, files: { "plugin.wasm": component("good") } });
const row = (sid: string) =>
  E.DB_CATALOG.prepare("SELECT status, runner_state, reasons FROM submissions WHERE id = ?")
    .bind(sid)
    .first<{ status: string; runner_state: string; reasons: string }>();

/** A submission whose runner was started: its report URL. */
async function dispatched(name: string) {
  const dev = await developer();
  const id = `${dev.prefix}.${name}`;
  const pkg = await pkgOf(dev, id);
  const sid = await submit(dev, id, "1.0.0", pkg);
  E.RUNNER = "github";
  E.RUNNER_DISPATCH_TOKEN = "test";
  let reportURL = "";
  globalThis.fetch = (async (_u: string, init: RequestInit) => {
    reportURL = JSON.parse(String(init.body)).inputs.report_url;
    return new Response(null, { status: 204 });
  }) as typeof fetch;
  await runChecks(E, sid);
  globalThis.fetch = realFetch;
  return { dev, id, pkg, sid, reportPath: new URL(reportURL).pathname };
}

describe("checks that never end", () => {
  it("a runner that never reports: rejected with runner_timeout, an email, and the version may be sent again", async () => {
    const { dev, id, pkg, sid, reportPath } = await dispatched("silent");
    setClockOffset((CHECKS_TIMEOUT_MIN - 1) * MIN);
    await expireChecks(E);
    expect(await row(sid)).toMatchObject({ status: "checking", runner_state: "dispatched" });

    setClockOffset((CHECKS_TIMEOUT_MIN + 1) * MIN);
    await worker.scheduled({ cron: "*/10 * * * *" } as ScheduledController, E);
    expect(await row(sid)).toMatchObject({ status: "rejected", runner_state: "timed_out", reasons: '["runner_timeout"]' });
    const got = await call("GET", `/v1/submissions/${sid}`, { cookie: dev.cookie });
    const checks = (got.body.report as Report).checks;
    // the checks that ran keep their results; none is left pending
    expect(checks.find((c) => c.id === "C4")).toMatchObject({ result: "pass" });
    expect(checks.filter((c) => c.result === "pending")).toEqual([]);
    const c8 = checks.find((c) => c.id === "C8")!;
    expect(c8).toMatchObject({ result: "block", code: "runner_timeout" });
    expect(c8.detail_ar).toMatch(/دقيقة/);
    const m = await mailTo(dev.email, "checks_unfinished");
    expect(m!.subject).toContain("the checks did not finish");
    expect(m!.text).toContain("أرسل الإصدار نفسه مرة أخرى");

    // a report that comes after is refused, and changes nothing
    const late = await call("POST", reportPath, { raw: JSON.stringify({ c7: { result: "pass" }, c8: { result: "pass" }, c10: { result: "pass" } }) });
    expect(late.status).not.toBe(200);
    expect((await row(sid))!.status).toBe("rejected");
    setClockOffset(0);
    expect(await submit(dev, id, "1.0.0", pkg)).not.toBe(sid);
  });

  it("checks that died before the runner started (no report at all) end too", async () => {
    const dev = await developer();
    const id = `${dev.prefix}.undelivered`;
    const sid = await submit(dev, id, "1.0.0", await pkgOf(dev, id));
    setClockOffset((CHECKS_TIMEOUT_MIN + 1) * MIN);
    await expireChecks(E);
    expect(await row(sid)).toMatchObject({ status: "rejected", reasons: '["runner_timeout"]' });
    // the queue delivers it at last: it is over
    await expect(runChecks(E, sid)).rejects.toThrow("timed out");
  });

  it("a flow's member that waits for the other members is not late", async () => {
    const { sid } = await dispatched("waiting");
    await E.DB_CATALOG.prepare("UPDATE submissions SET flow_state = 'waiting', runner_state = 'reported' WHERE id = ?").bind(sid).run();
    setClockOffset(24 * 60 * MIN);
    await expireChecks(E);
    expect((await row(sid))!.status).toBe("checking");
    await E.DB_CATALOG.prepare("UPDATE submissions SET status = 'withdrawn' WHERE id = ?").bind(sid).run();
  });

  it("an upload never finished is withdrawn once its URLs are dead, and its version is free", async () => {
    const dev = await developer();
    const id = `${dev.prefix}.half`;
    const start = () =>
      call("POST", "/v1/submissions", {
        cookie: dev.cookie,
        body: { plugin_id: id, version: "1.0.0", package_sha256: "a".repeat(64), package_size: 5, source_size: 5, notes_en: "x", notes_ar: "س" },
      });
    const first = await start();
    expect(first.status).toBe(201);
    expect((await start()).body.error).toBe("version_exists");
    setClockOffset((UPLOAD_TIMEOUT_MIN + 1) * MIN);
    await expireChecks(E);
    setClockOffset(0);
    expect((await row(first.body.id as string))!.status).toBe("withdrawn");
    expect((await start()).status).toBe(201);
  });
});
