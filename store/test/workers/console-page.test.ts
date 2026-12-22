// The console's pages come from the Worker with a policy that lets the browser upload to the
// store's own R2 endpoint (54.15 §8's presigned uploads) and to nothing else
// (test/console-csp.test.ts has the policy itself).
import { afterEach, describe, expect, it } from "vitest";
import { exports } from "cloudflare:workers";
import { E, account, addPasskey, grant } from "./helpers";

const ACCOUNT = "0123456789abcdef0123456789abcdef";
const fetchPage = (path: string, cookie?: string) =>
  (exports as unknown as { default: Fetcher }).default.fetch(`https://plugins.maktaba.tv${path}`, {
    redirect: "manual",
    headers: { "Sec-Fetch-Mode": "navigate", Accept: "text/html", ...(cookie ? { Cookie: `__Host-mks_session=${cookie}` } : {}) },
  });
const connect = (csp: string) => /connect-src ([^;]*)/.exec(csp)![1];

afterEach(() => {
  E.UPLOADS = "worker";
  delete E.R2_ACCOUNT_ID;
});

describe("the console's policy", () => {
  it("every console page carries it: the console moves between them without a load", async () => {
    E.UPLOADS = "presigned";
    E.R2_ACCOUNT_ID = ACCOUNT;
    for (const path of ["/signin", "/account", "/developers", "/developers/submit", "/developers/submissions/s_1"]) {
      const r = await fetchPage(path);
      expect(r.status, path).toBe(200);
      expect(await r.text(), path).toContain('id="root"');
      expect(connect(r.headers.get("Content-Security-Policy")!), path).toContain(`https://${ACCOUNT}.r2.cloudflarestorage.com`);
    }
  });

  it("a reviewer's /admin is the review page itself, and its policy stays its own", async () => {
    const a = await account();
    await grant(a.id, "store_reviewer");
    const { cookie } = await addPasskey(a.cookie);
    E.UPLOADS = "presigned";
    E.R2_ACCOUNT_ID = ACCOUNT;
    for (const path of ["/admin", "/admin/queue"]) {
      const r = await fetchPage(path, cookie);
      expect(r.status, path).toBe(200);
      expect(await r.text(), path).toContain("/assets/admin-");
      expect(connect(r.headers.get("Content-Security-Policy")!)).toBe("'self'");
    }
  });
});
