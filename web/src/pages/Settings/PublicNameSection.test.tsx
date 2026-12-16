// Settings → Storage & discovery: a secure name for this home (Epic 50, story 50.37, T10).
import { describe, it, expect, vi, beforeEach } from "vitest";
import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";

const { get, patch } = vi.hoisted(() => ({ get: vi.fn(), patch: vi.fn() }));
vi.mock("../../lib/api", async () => {
  const actual = await vi.importActual<typeof import("../../lib/api")>("../../lib/api");
  return { ...actual, api: { ...actual.api, get, patch } };
});

import { ApiError } from "../../lib/api";
import { PublicNameSection, publicNameKey, type PublicNameStatus } from "./PublicNameSection";
import { renderPage } from "../../test/pageHarness";
import { routeGet } from "../../test/queueHarness";
import en from "../../i18n/en.json";
import ar from "../../i18n/ar.json";

const rules = (enabled: boolean) => ({
  sections: [
    { key: "public_name", title: "", what: "", fields: [{ name: "enabled", value: enabled }] },
  ],
});

const status = (over: Partial<PublicNameStatus> = {}): PublicNameStatus => ({
  enabled: true,
  state: "ok",
  name: "*.hid.direct-a.example",
  not_after: "2027-03-01T00:00:00Z",
  ...over,
});

beforeEach(() => {
  get.mockReset();
  patch.mockReset();
});

describe("a secure name for this home", () => {
  it("says the state in the story's words", () => {
    expect(publicNameKey(status())).toBe("direct.publicName.ok");
    expect(publicNameKey(status({ state: "pending" }))).toBe("direct.publicName.pending");
    expect(publicNameKey(status({ state: "failed" }))).toBe("direct.publicName.failed");
    expect(publicNameKey(status({ state: "busy" }))).toBe("direct.publicName.busy");
    expect(publicNameKey(status({ state: "asking" }))).toBeNull();
    expect(publicNameKey(status({ enabled: false, state: "off" }))).toBe("direct.publicName.off");
  });

  it("shows it on and ready, and what it sends", async () => {
    routeGet(get, { "/api/public-name": status(), "/api/rules": rules(true) });
    renderPage(<PublicNameSection pollMs={60_000} />, { path: "/settings/storage" });
    expect(await screen.findByText(/Secure name ready until/)).toBeInTheDocument();
    expect(
      screen.getByText(/its public key and a certificate request, with no account/)
    ).toBeInTheDocument();
    await waitFor(() =>
      expect(screen.getByRole("switch", { name: /Get a secure name for this home/ })).toBeChecked()
    );
  });

  it("turns it off through rules.public_name", async () => {
    let on = true;
    routeGet(get, {
      "/api/public-name": () => status(on ? {} : { enabled: false, state: "off" }),
      "/api/rules": () => rules(on),
    });
    patch.mockImplementation(() => {
      on = false;
      return Promise.resolve({ section: "public_name", changed: ["enabled"] });
    });
    renderPage(<PublicNameSection pollMs={60_000} />, { path: "/settings/storage" });
    const u = userEvent.setup();
    const sw = await screen.findByRole("switch", { name: /Get a secure name for this home/ });
    await waitFor(() => expect(sw).toBeChecked());
    await u.click(sw);
    expect(patch).toHaveBeenCalledWith("/api/rules/public_name", {
      set: { enabled: false },
      reset: [],
    });
    expect(await screen.findByText(/TVs that can't check this home's code/)).toBeInTheDocument();
  });

  it("says the router blocks the name when no LAN name answers from the LAN", async () => {
    routeGet(get, {
      "/api/public-name": status({ lan_urls: ["https://192-168-1-20.hid.direct-a.example:8088"] }),
      "/api/rules": rules(true),
    });
    const probe = vi.fn().mockResolvedValue(false);
    renderPage(<PublicNameSection pollMs={60_000} probe={probe} here="192.168.1.20" />, {
      path: "/settings/storage",
    });
    expect(await screen.findByTestId("public-name-rebinding")).toBeInTheDocument();
    expect(probe).toHaveBeenCalledWith("https://192-168-1-20.hid.direct-a.example:8088");
  });

  it("is hidden where there is no public name (404)", async () => {
    get.mockImplementation((url: string) =>
      url.startsWith("/api/public-name")
        ? Promise.reject(new ApiError({ type: "about:blank", title: "not found", status: 404 }))
        : Promise.resolve(rules(true))
    );
    renderPage(<PublicNameSection pollMs={60_000} />, { path: "/settings/storage" });
    await waitFor(() => expect(get).toHaveBeenCalled());
    await waitFor(() => expect(screen.queryByTestId("public-name")).not.toBeInTheDocument());
  });

  it("has every string in English and Arabic", () => {
    for (const k of Object.keys(en).filter((k) => k.startsWith("direct.publicName.")))
      expect((ar as Record<string, string>)[k], k).toBeTruthy();
    expect(Object.keys(en).filter((k) => k.startsWith("direct.publicName.")).length).toBe(8);
  });
});
