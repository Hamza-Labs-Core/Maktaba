// Story 62.04: the screens API as the web app calls it: paths, the CSV upload, the home's
// own download route only, and a refusal named in the app's words.
import { afterEach, describe, expect, it, vi } from "vitest";
import { ApiError } from "../../lib/api";
import {
  SCREEN_CODES,
  downloadPath,
  isPluginOff,
  screenErrorText,
  screenProblemCode,
  screensApi,
} from "./api";
import en from "../../i18n/en.json";
import ar from "../../i18n/ar.json";

const ok = (body: unknown) =>
  new Response(JSON.stringify(body), { headers: { "Content-Type": "application/json" } });
const problem = (status: number, code: string) =>
  new ApiError({ type: "about:blank", title: code, status, code } as never);

afterEach(() => vi.restoreAllMocks());

describe("screensApi", () => {
  it("calls the routes with the plugin's id and the language", async () => {
    const f = vi.spyOn(globalThis, "fetch").mockImplementation(async () => ok({ screens: null }));
    expect(await screensApi.list("ar")).toEqual([]);
    await screensApi.screen("tv.maktaba.review", "queue", "ar");
    await screensApi.action("tv.maktaba.review", "flags.resolve", { flag: "f1" });
    const urls = f.mock.calls.map((c) => String(c[0]));
    expect(urls[0]).toContain("/api/plugin-screens?lang=ar");
    expect(urls[1]).toContain("/api/plugins/tv.maktaba.review/screens/queue?lang=ar");
    expect(urls[2]).toContain("/api/plugins/tv.maktaba.review/actions/flags.resolve");
    expect(f.mock.calls[2]![1]!.method).toBe("POST");
    expect(JSON.parse(String(f.mock.calls[2]![1]!.body))).toEqual({ flag: "f1" });
  });

  it("uploads a CSV as text/csv in the field `file`", async () => {
    const f = vi.spyOn(globalThis, "fetch").mockImplementation(async () => ok({ upload_id: "u1" }));
    const id = await screensApi.upload(
      "p",
      new File(["a,b"], "words.CSV", { type: "application/vnd.ms-excel" })
    );
    expect(id).toBe("u1");
    const body = f.mock.calls[0]![1]!.body as FormData;
    expect((body.get("file") as File).type).toBe("text/csv");
  });
});

describe("downloadPath", () => {
  const tok = "a".repeat(40);
  it("follows the plugin's own download route only", () => {
    expect(downloadPath("p", `/api/plugins/p/downloads/${tok}`)).toBe(
      `/api/plugins/p/downloads/${tok}`
    );
    expect(downloadPath("p", `/api/plugins/other/downloads/${tok}`)).toBeNull();
    expect(downloadPath("p", `https://evil.example/api/plugins/p/downloads/${tok}`)).toBeNull();
    expect(downloadPath("p", `/api/plugins/p/downloads/xyz`)).toBeNull();
    expect(downloadPath("p", 5)).toBeNull();
  });
});

describe("refusals", () => {
  it("knows the six codes, each worded in English and Arabic", () => {
    for (const c of SCREEN_CODES) {
      const k = `plugins.error.${c}`;
      expect((en as Record<string, string>)[k], k).toBeTruthy();
      expect((ar as Record<string, string>)[k], k).toBeTruthy();
      expect((ar as Record<string, string>)[k]).not.toBe((en as Record<string, string>)[k]);
    }
  });
  it("reads a refusal's code and says it in the app's words", () => {
    const off = problem(409, "plugin_off");
    expect(isPluginOff(off)).toBe(true);
    expect(isPluginOff(problem(403, "plugin_off"))).toBe(false);
    expect(screenProblemCode(problem(403, "plugin_action_library"))).toBe("plugin_action_library");
    expect(screenProblemCode(problem(400, "other"))).toBeNull();
    expect(screenProblemCode(new Error("x"))).toBeNull();
    const t = (k: string) => `t:${k}`;
    expect(screenErrorText(problem(400, "plugin_action_invalid"), t, false)).toBe(
      "t:plugins.error.plugin_action_invalid"
    );
  });
});
