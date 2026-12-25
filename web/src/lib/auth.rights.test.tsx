// Epic 62 story 62.03: the session carries its rights from /api/auth/me, and reads them again
// on `user.rights` from /ws/home, so what the review right opens shows or goes at once.
import { describe, it, expect, vi, beforeEach } from "vitest";
import { act, render, screen } from "@testing-library/react";
import type { ServerEvent } from "./ws";
import { I18nProvider } from "./i18n";

const { hub, get, post } = vi.hoisted(() => ({
  hub: new Set<(ev: ServerEvent) => void>(),
  get: vi.fn(),
  post: vi.fn(),
}));
vi.mock("./ws", () => ({
  subscribe: (channel: string, fn: (ev: ServerEvent) => void) => {
    if (channel !== "home") return () => {};
    hub.add(fn);
    return () => hub.delete(fn);
  },
}));
vi.mock("./api", async () => {
  const actual = await vi.importActual<typeof import("./api")>("./api");
  return { ...actual, api: { ...actual.api, get, post } };
});
vi.mock("./sw", () => ({ purgeApiCacheOnLogout: vi.fn().mockResolvedValue(undefined) }));

import { AuthProvider, hasRight, useAuth } from "./auth";

function Who() {
  const { user } = useAuth();
  if (!user) return <p>signed out</p>;
  return <p>{hasRight(user, "review") ? "reviews" : "does not review"}</p>;
}

function renderIt() {
  return render(
    <I18nProvider>
      <AuthProvider>
        <Who />
      </AuthProvider>
    </I18nProvider>
  );
}

const me = (rights: string[]) => ({
  user: { id: "u1", username: "rana", is_admin: false, rights },
  rights,
});

describe("the session's rights", () => {
  beforeEach(() => {
    hub.clear();
    get.mockReset();
    post.mockReset();
    post.mockResolvedValue({});
  });

  it("follows user.rights from the home", async () => {
    get.mockResolvedValueOnce(me(["review"]));
    renderIt();
    expect(await screen.findByText("reviews")).toBeInTheDocument();
    get.mockResolvedValueOnce(me([]));
    await act(async () => {
      hub.forEach((fn) => fn({ type: "user.rights", at: "" }));
    });
    expect(await screen.findByText("does not review")).toBeInTheDocument();
    // another home event reads nothing again
    await act(async () => {
      hub.forEach((fn) => fn({ type: "capabilities_changed", at: "", payload: { etag: "x" } }));
    });
    expect(get).toHaveBeenCalledTimes(2);
  });

  it("an admin holds every right and does not listen", async () => {
    get.mockResolvedValue({ user: { id: "a1", username: "amal", is_admin: true } });
    renderIt();
    expect(await screen.findByText("reviews")).toBeInTheDocument();
    expect(hub.size).toBe(0);
  });

  it("no rights field: no right", () => {
    expect(hasRight({ id: "x", username: "x", is_admin: false }, "review")).toBe(false);
    expect(hasRight(null, "review")).toBe(false);
  });
});
