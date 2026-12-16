// Settings → Account: this home's code (story 35.17), from GET /api/cluster/ca.json, in
// English and Arabic; nothing on a home without a CA.
import { describe, it, expect, vi, beforeEach } from "vitest";
import { render, screen, waitFor } from "@testing-library/react";
import { I18nProvider } from "../../lib/i18n";

const { get } = vi.hoisted(() => ({ get: vi.fn() }));
vi.mock("../../lib/api", async () => {
  const actual = await vi.importActual<typeof import("../../lib/api")>("../../lib/api");
  return { ...actual, api: { ...actual.api, get } };
});

import { HomeCodeSection } from "./HomeCodeSection";

const ca = { sha256: "ab".repeat(32), code: "22HB-YLOG-GPXP-PURU", url: "/api/cluster/ca.crt" };

function renderSection() {
  return render(
    <I18nProvider>
      <HomeCodeSection />
    </I18nProvider>
  );
}

describe("HomeCodeSection", () => {
  beforeEach(() => {
    localStorage.clear();
    get.mockReset();
  });

  it("shows the home's code and the certificate's download", async () => {
    get.mockResolvedValue(ca);
    renderSection();
    expect(await screen.findByText("22HB-YLOG-GPXP-PURU")).toBeInTheDocument();
    expect(get).toHaveBeenCalledWith("/api/cluster/ca.json");
    expect(screen.getByRole("heading", { name: "This home's code" })).toBeInTheDocument();
    expect(screen.getByRole("link")).toHaveAttribute("href", "/api/cluster/ca.crt");
  });

  it("shows it in Arabic, the code left to right", async () => {
    localStorage.setItem("mkt:locale", "ar");
    get.mockResolvedValue(ca);
    renderSection();
    const code = await screen.findByTestId("home-code");
    expect(code).toHaveAttribute("dir", "ltr");
    expect(screen.getByRole("heading", { name: "رمز هذا الجهاز الرئيسي" })).toBeInTheDocument();
  });

  it("shows nothing on a home without a CA", async () => {
    get.mockRejectedValue(new Error("404"));
    const { container } = renderSection();
    await waitFor(() => expect(get).toHaveBeenCalled());
    expect(container).toBeEmptyDOMElement();
  });
});
