// Story 54.45: the packages a release really builds (tools/plugins/build.py) pass the store's
// checks, so a manifest the store refuses is found here and not at a release. The folder is
// STORE_TEST_FIRST_PARTY, its packages signed with the TEST key "maktaba-1" (_store.yml builds
// them); without it there is nothing to check.
import { describe, expect, it } from "vitest";
import { runChecks } from "../../web/checks";
import { inspect } from "../../web/wasm";
import { kindOfStored } from "../../checks/work";
import { E, account, addPasskey, call, developer, grant, putUploads, releaseBody, released } from "./helpers";

const PACKAGES = JSON.parse((E as unknown as { TEST_FIRST_PARTY: string }).TEST_FIRST_PARTY) as Record<string, string>;

describe.skipIf(Object.keys(PACKAGES).length === 0)("the release's own packages", () => {
  it("each pass every check; a first version waits only for a person", async () => {
    const label = new TextEncoder().encode("maktaba-plugins TEST KEY, never for production: maktaba-1");
    const dev = await developer({ seed: new Uint8Array(await crypto.subtle.digest("SHA-256", label)) });
    const admin = await account();
    await grant(admin.id, "store_admin");
    const { cookie } = await addPasskey(admin.cookie);
    expect((await call("POST", "/v1/admin/maktaba-publisher", { cookie, body: { account: dev.id } })).status).toBe(200);
    const got: Record<string, unknown> = {};
    for (const [file, b64] of Object.entries(PACKAGES)) {
      const pkg = Uint8Array.from(atob(b64), (c) => c.charCodeAt(0));
      const m = JSON.parse((await inspect(pkg)).manifest) as { id: string; version: string };
      const s = await released(dev, "POST", "/v1/releases/submissions", await releaseBody(m.id, m.version, pkg));
      expect(s.status, file).toBe(201);
      await putUploads(s.body.upload as { package: string; source: string }, pkg);
      await released(dev, "POST", `/v1/releases/submissions/${s.body.id}/uploaded`);
      const r = await runChecks(E, s.body.id as string);
      got[m.id] = { reasons: r.route_reasons, faults: r.checks.filter((c) => c.result === "block" || c.result === "warn").map((c) => `${c.id} ${c.code}: ${c.detail}`) };
      // its kind is its component's (54.54)
      expect(r.work?.response, file).toMatch(/^(interactive|background)$/);
      expect(kindOfStored((await inspect(pkg)).manifest), file).toBe(r.work?.response);
      // the reviewer reads the credit itself, in both languages (the review guide's evidence)
      if (m.id === "tv.maktaba.review")
        expect(r.checks.find((c) => c.code === "strings_link")?.strings).toEqual([
          { key: "notice.quran_credit", en: "Quran text: Tanzil Project (tanzil.net)", ar: "نص القرآن: مشروع تنزيل (tanzil.net)" },
        ]);
    }
    const want: Record<string, unknown> = Object.fromEntries(Object.keys(got).map((id) => [id, { reasons: ["first_version"], faults: [] }]));
    // the credit its licence asks for names the text's site: a warning, no reason for a release
    if (want["tv.maktaba.review"])
      want["tv.maktaba.review"] = { reasons: ["first_version"], faults: ["C6 strings_link: notice.quran_credit, ar:notice.quran_credit"] };
    expect(got).toEqual(want);
  });
});
