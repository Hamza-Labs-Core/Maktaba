// Settings → Components → Language packs (Epic 62 story 62.11, moved from /review/languages):
// each language heard in the transcripts with its pack, a way back to Components, and the
// pack's install through Epic 51's route. The page is the core's, so it needs no plugin.
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router-dom";

const { get, post, del } = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn(), del: vi.fn() }));
vi.mock("../../lib/api", async () => {
  const actual = await vi.importActual<typeof import("../../lib/api")>("../../lib/api");
  return { ...actual, api: { ...actual.api, get, post, delete: del } };
});

import { I18nProvider } from "../../lib/i18n";
import { COMPONENTS_PATH } from "../../lib/capabilities";
import { LanguagePacks, packComponent } from "./LanguagePacks";

const VIEW = {
  heard: { ar: 120, "en-US": 4 },
  packs: [{ code: "ar", state: "loaded", version: "3" }],
  components: [
    { id: "lang.ar", phase: "on" },
    { id: "lang.en", phase: "off" },
  ],
};

function show(lang: "en" | "ar" = "en") {
  localStorage.setItem("mkt:locale", lang);
  return render(
    <I18nProvider>
      <MemoryRouter>
        <LanguagePacks />
      </MemoryRouter>
    </I18nProvider>
  );
}

beforeEach(() => {
  for (const f of [get, post, del]) f.mockReset();
  get.mockResolvedValue(VIEW);
});
afterEach(() => localStorage.clear());

describe("LanguagePacks under Settings → Components", () => {
  it("lists each language heard with its pack, and links back to Components", async () => {
    show();
    expect(await screen.findByRole("heading", { name: "Language packs" })).toBeInTheDocument();
    expect(get).toHaveBeenCalledWith("/api/language-packs");
    expect(screen.getByRole("link", { name: "Back to Components" })).toHaveAttribute(
      "href",
      COMPONENTS_PATH
    );
    expect(await screen.findByText("In use (3)")).toBeInTheDocument();
    expect(screen.getByText("Not installed")).toBeInTheDocument();
  });

  it("installs a missing pack through its component", async () => {
    post.mockResolvedValue({});
    show();
    await userEvent.click(await screen.findByRole("button", { name: "Install" }));
    expect(post).toHaveBeenCalledWith("/api/components/lang.en/install");
  });

  it("is in Arabic too", async () => {
    show("ar");
    expect(await screen.findByRole("heading", { name: "حزم اللغات" })).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "العودة إلى المكوّنات" })).toBeInTheDocument();
  });

  it("names each language's pack component", () => {
    expect(packComponent("ar")).toBe("lang.ar");
    expect(packComponent("fr")).toBe("lang.hunspell.fr");
  });
});
