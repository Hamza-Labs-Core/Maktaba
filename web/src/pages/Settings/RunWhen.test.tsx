// Story 54.54: when background work runs: one choice for all, one for each part.
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, screen, waitFor, within } from "@testing-library/react";

const { get, put } = vi.hoisted(() => ({ get: vi.fn(), put: vi.fn() }));
vi.mock("../../lib/api", async () => {
  const actual = await vi.importActual<typeof import("../../lib/api")>("../../lib/api");
  return { ...actual, api: { ...actual.api, get, put } };
});

import en from "../../i18n/en.json";
import ar from "../../i18n/ar.json";
import type { RunWhen } from "../../lib/pluginsApi";
import { renderPage } from "../../test/pageHarness";
import { RunWhenSection } from "./RunWhen";

const EN = en as Record<string, string>;
const AR = ar as Record<string, string>;
const at = { path: "/settings/plugins/usage", route: "/settings/plugins/usage" };
const answer: RunWhen = {
  all: "any",
  watching: false,
  parts: [
    {
      id: "parental.detect",
      title_key: "components.parental.detect.title",
      choice: "all",
      starts: ["work"],
      gives: ["metadata"],
    },
    {
      id: "plugin.dev.example.x",
      title_key: "plugin.dev.example.x.name",
      names: { en: "Example", ar: "مثال" },
      choice: "quiet",
      starts: ["work"],
      gives: ["metadata", "files"],
    },
  ],
};

describe("When background work runs", () => {
  beforeEach(() => {
    get.mockReset().mockResolvedValue(answer);
    put.mockReset().mockResolvedValue({ ...answer, all: "quiet", watching: true });
  });
  afterEach(() => localStorage.removeItem("mkt:locale"));

  it("lists each part with what it does and its choice", async () => {
    renderPage(<RunWhenSection />, at);
    const rows = within(await screen.findByTestId("run-when")).getAllByRole("row");
    expect(get).toHaveBeenCalledWith("/api/plugins/run-when");
    expect(rows[1]).toHaveTextContent(EN["components.parental.detect.title"]!);
    expect(rows[1]).toHaveTextContent(EN["plugins.gives.metadata"]!);
    expect(within(rows[1]!).getByRole("combobox")).toHaveValue("all");
    expect(rows[2]).toHaveTextContent("Example");
    expect(within(rows[2]!).getByRole("combobox")).toHaveValue("quiet");
  });

  it("saves the choice for all and for one", async () => {
    renderPage(<RunWhenSection />, at);
    fireEvent.change(await screen.findByLabelText(EN["plugins.when.all"]!), {
      target: { value: "quiet" },
    });
    expect(put).toHaveBeenCalledWith("/api/plugins/run-when", { part: "", choice: "quiet" });
    expect(await screen.findByText(EN["plugins.when.watching"]!)).toBeInTheDocument();
    const one = screen.getByLabelText(EN["plugins.when.of"]!.replace("{name}", "Example"));
    await waitFor(() => expect(one).toBeEnabled());
    fireEvent.change(one, { target: { value: "any" } });
    expect(put).toHaveBeenLastCalledWith("/api/plugins/run-when", {
      part: "plugin.dev.example.x",
      choice: "any",
    });
    expect(await screen.findByText(EN["plugins.when.saved"]!)).toBeInTheDocument();
  });

  it("speaks Arabic", async () => {
    localStorage.setItem("mkt:locale", "ar");
    renderPage(<RunWhenSection />, at);
    expect(await screen.findByText(AR["plugins.when.title"]!)).toBeInTheDocument();
    expect(await screen.findByTestId("run-when")).toHaveTextContent("مثال");
  });
});
