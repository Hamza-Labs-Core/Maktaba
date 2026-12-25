// The console's policy (web/http.ts, consoleCSP): the one origin added to `_headers`' own, and
// the paths wrangler sends to the Worker so that every page of the console carries it.
import { readFileSync } from "node:fs";
import { join, resolve } from "node:path";
import { describe, expect, it } from "vitest";
import { consoleCSP } from "../web/http";
// @ts-expect-error a plain ES module script
import { stripJsonc } from "../scripts/containers-config.mjs";

const STORE = resolve(__dirname, "..");
const ACCOUNT = "0123456789abcdef0123456789abcdef";
const connect = (csp: string) => /connect-src ([^;]*)/.exec(csp)![1];

describe("the console's policy", () => {
  it("names exactly the account's R2 endpoint, and only for presigned uploads", () => {
    expect(connect(consoleCSP({ UPLOADS: "presigned", R2_ACCOUNT_ID: ACCOUNT }))).toBe(`'self' https://${ACCOUNT}.r2.cloudflarestorage.com`);
    expect(connect(consoleCSP({ UPLOADS: "worker", R2_ACCOUNT_ID: ACCOUNT }))).toBe("'self'");
    // a value that is no account id never reaches the header
    expect(connect(consoleCSP({ UPLOADS: "presigned", R2_ACCOUNT_ID: "x; script-src *" }))).toBe("'self'");
  });

  it("is `_headers`' policy otherwise", () => {
    const headers = readFileSync(join(STORE, "console/public/_headers"), "utf8");
    expect(/Content-Security-Policy: (.*)/.exec(headers)![1]).toBe(consoleCSP({ UPLOADS: "presigned" }));
  });

  it("every page is the Worker's; the bundle's own files are not", () => {
    const cfg = JSON.parse(stripJsonc(readFileSync(join(STORE, "wrangler.jsonc"), "utf8")));
    expect(cfg.assets.run_worker_first).toEqual(["/*", "!/assets/*", "!/brand/*", "!/favicon.ico"]);
  });
});
