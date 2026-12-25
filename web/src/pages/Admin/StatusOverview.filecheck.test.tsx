// System health lists the video files that may be damaged (story 24.7), in English and Arabic,
// with a Help entry.
import { describe, expect, it } from "vitest";
import { render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { Tile, itemName, itemReason } from "./StatusOverview";
import { I18nProvider, lookupMessage, type Locale } from "../../lib/i18n";
import type { Fmt } from "../../components/queue/format";
import type { StatusItem } from "../../lib/systemStatus";
import { SYSTEM_HEALTH_KINDS } from "../../help/registry";
import enHelp from "../../help/content/en/system-health.md?raw";
import arHelp from "../../help/content/ar/system-health.md?raw";

const tFor = (locale: Locale) => (key: string, vars?: Record<string, string | number>) =>
  (lookupMessage(locale, key) ?? key).replace(/\{(\w+)\}/g, (m, k) =>
    vars && k in vars ? String(vars[k]) : m
  );
const fmt = { dur: (s: number) => `${s}s` } as unknown as Fmt;
const n = (v: number) => String(v);
const item = (code: string, params?: Record<string, unknown>): StatusItem => ({
  id: "file_check",
  group: "dependencies",
  kind: "file_check",
  name: "server English name",
  status: "ok",
  code,
  params,
  reason: "server English",
  last_checked: new Date().toISOString(),
  help: "file_check",
  attention: code === "file_check_damaged",
});

describe("System health: the video files", () => {
  it("names the files that may be damaged", () => {
    const damaged = item("file_check_damaged", { total: 2, names: "a.mp4, b.mp4" });
    expect(itemName(damaged, tFor("en"))).toBe("Video files");
    expect(itemReason(damaged, tFor("en"), fmt, n)).toBe(
      "2 video files may be damaged: a.mp4, b.mp4."
    );
    const ar = itemReason(damaged, tFor("ar"), fmt, n);
    expect(ar).toMatch(/تالفة/);
    expect(ar).toContain("a.mp4, b.mp4");
    expect(itemName(damaged, tFor("ar"))).toBe("ملفات الفيديو");
  });

  it("words every state in both languages", () => {
    for (const locale of ["en", "ar"] as const)
      for (const code of ["file_check_ok", "file_check_unreadable"])
        expect(itemReason(item(code, { detail: "x" }), tFor(locale), fmt, n)).not.toBe(
          "server English"
        );
  });

  it("lists every file with its whole path, each opening its video", () => {
    const files = ["/lib/a/x.mp4", "/lib/b/x.mp4"].map((path, i) => ({ video_id: `v${i}`, path }));
    const it = {
      ...item("file_check_damaged", { total: 2, names: "x.mp4, x.mp4" }),
      details: { files },
    };
    render(
      <MemoryRouter>
        <I18nProvider>
          <ul>
            <Tile it={it} />
          </ul>
        </I18nProvider>
      </MemoryRouter>
    );
    expect(screen.getByText("Files to look at (2)")).toBeInTheDocument();
    for (const f of files)
      expect(screen.getByText(f.path).closest("a")).toHaveAttribute(
        "href",
        `/videos/${f.video_id}`
      );
  });

  it("has its Help entry in both languages", () => {
    expect(SYSTEM_HEALTH_KINDS).toContain("file_check");
    expect(enHelp).toContain("{#item-file-check}");
    expect(arHelp).toContain("{#item-file-check}");
  });
});
