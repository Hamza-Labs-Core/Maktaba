// Story 54.53: the Resource use page: every program with its numbers and what it has loaded,
// every plugin with its kind, its work and its part of the database's work; what was not
// measured is not made up.
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { screen, within } from "@testing-library/react";

const { get } = vi.hoisted(() => ({ get: vi.fn() }));
vi.mock("../../lib/api", async () => {
  const actual = await vi.importActual<typeof import("../../lib/api")>("../../lib/api");
  return { ...actual, api: { ...actual.api, get } };
});

import en from "../../i18n/en.json";
import ar from "../../i18n/ar.json";
import type { PluginsUsage } from "../../lib/pluginsApi";
import { renderPage } from "../../test/pageHarness";
import { PluginUsage } from "./PluginUsage";

const EN = en as Record<string, string>;
const AR = ar as Record<string, string>;

const base = { machine: "home", stages: [], shared_with: [], shared_core: false };
const usage: PluginsUsage = {
  processes: [
    {
      ...base,
      process: "plugin-runner/ml",
      group: "ml",
      component: "transcription",
      response: "background",
      running: true,
      rss_mb: 512,
      cpu_pct: 150,
      gpu_pct: 60,
      models: [
        { name: "mlx-community/whisper", response: "background", loaded: true },
        { name: "org/cohere", response: "background", loaded: false },
      ],
      plugins: ["tv.maktaba.transcription"],
      core: false,
    },
    {
      ...base,
      process: "postgres/",
      group: "own",
      component: "core.postgres",
      response: "interactive",
      running: true,
      rss_mb: 11264,
      cpu_pct: 40,
      plugins: [],
      core: true,
    },
    {
      ...base,
      process: "plugin-runner/net",
      group: "net",
      component: "core.plugin_runners",
      response: "background",
      running: false,
      plugins: [],
      core: false,
    },
  ],
  plugins: [
    {
      id: "tv.maktaba.transcription",
      names: { name: { en: "Transcription", ar: "التفريغ" } },
      response: "background",
      work: "waiting",
      running: 0,
      pending: 3,
      processes: ["plugin-runner/ml"],
      db_pct: 12.3,
    },
    {
      id: "tv.maktaba.review",
      names: { name: { en: "Review", ar: "المراجعة" } },
      response: "interactive",
      work: "none",
      running: 0,
      pending: 0,
      processes: [],
      db_pct: 0,
    },
  ],
  database: { window_s: 900, busy_ms: 1000, maktaba_pct: 87.7 },
};

/** The page asks for the use, and for when background work runs (RunWhen.test.tsx). */
const answer = (u: PluginsUsage) =>
  get.mockImplementation((url: string) =>
    Promise.resolve(url === "/api/plugins/usage" ? u : { all: "any", watching: false, parts: [] })
  );

const at = { path: "/settings/plugins/usage", route: "/settings/plugins/usage" };

describe("Resource use", () => {
  beforeEach(() => get.mockReset());
  afterEach(() => localStorage.removeItem("mkt:locale"));

  it("shows every program, the biggest first, with what it has loaded", async () => {
    answer(usage);
    renderPage(<PluginUsage />, at);
    const rows = within(await screen.findByTestId("usage-programs")).getAllByRole("row");
    expect(get).toHaveBeenCalledWith("/api/plugins/usage");
    expect(rows[1]).toHaveTextContent(EN["components.core.postgres.title"]!);
    expect(rows[1]).toHaveTextContent("11 GB");
    expect(rows[1]).toHaveTextContent("40%");
    expect(rows[1]).toHaveTextContent(EN["plugins.usage.response.interactive"]!);
    expect(rows[2]).toHaveTextContent("150%");
    expect(rows[2]).toHaveTextContent("60%");
    expect(rows[2]).toHaveTextContent(/whisper: loaded/);
    expect(rows[2]).toHaveTextContent(/cohere: unloaded/);
    expect(rows[2]).toHaveTextContent("Transcription");
    expect(rows[3]).toHaveTextContent(EN["plugins.usage.stopped"]!);
  });

  it("shows each plugin's kind, work and part of the database's work", async () => {
    answer(usage);
    renderPage(<PluginUsage />, at);
    const rows = within(await screen.findByTestId("usage-plugins")).getAllByRole("row");
    expect(rows[1]).toHaveTextContent(EN["plugins.usage.response.background"]!);
    expect(rows[1]).toHaveTextContent("Waiting (0 running, 3 waiting)");
    expect(rows[1]).toHaveTextContent("12.3%");
    expect(rows[2]).toHaveTextContent(EN["plugins.usage.work.none"]!);
    expect(rows[3]).toHaveTextContent("87.7%");
  });

  it("says so when the database's work is not measured, in Arabic too", async () => {
    localStorage.setItem("mkt:locale", "ar");
    answer({
      ...usage,
      database: undefined,
      plugins: usage.plugins.map((p) => ({ ...p, db_pct: undefined })),
    });
    renderPage(<PluginUsage />, at);
    expect(await screen.findByText(AR["plugins.usage.db_none"]!)).toBeInTheDocument();
    expect(screen.getByTestId("usage-plugins")).toHaveTextContent("التفريغ");
    expect(screen.getByTestId("usage-plugins")).not.toHaveTextContent("٪");
  });
});
