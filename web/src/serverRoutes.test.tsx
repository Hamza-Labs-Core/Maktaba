// Epic 62 story 62.01 §3: the core paths of the signed-in server routes, exported to
// shared/plugins/core-routes.json. The four manifest validators read that file: a plugin
// screen may take a path a core route uses only when screen-routes.json lists it under the
// plugin's replaces_core. UPDATE_CORE_ROUTES=1 rewrites the file; otherwise a stale copy
// fails here.
import { Children, isValidElement, type ReactElement, type ReactNode } from "react";
import { describe, expect, it } from "vitest";
import { PluginScreenOrNotFound, serverRoutes } from "./serverRoutes";

// read from disk, as posters.test.ts reads its styles (vitest runs in web/)
const FS = "node:fs";
const { existsSync, readFileSync, writeFileSync } = (await import(/* @vite-ignore */ FS)) as {
  existsSync: (path: string) => boolean;
  readFileSync: (path: string, encoding: "utf8") => string;
  writeFileSync: (path: string, data: string) => void;
};
const env = (globalThis as { process?: { env: Record<string, string | undefined> } }).process?.env;
const out = "../shared/plugins/core-routes.json";

function paths(node: ReactNode): string[] {
  const found: string[] = [];
  Children.forEach(node, (child) => {
    if (!isValidElement(child)) return;
    const props = (child as ReactElement<{ path?: string; children?: ReactNode }>).props;
    if (typeof props.path === "string") found.push(props.path);
    if (props.children) found.push(...paths(props.children));
  });
  return found;
}

function document(routes: string[]): string {
  const unique = [...new Set(routes)].sort();
  return (
    JSON.stringify({ schema: 1, source: "web/src/serverRoutes.tsx", routes: unique }, null, 2) +
    "\n"
  );
}

describe("core routes (shared/plugins/core-routes.json)", () => {
  const routes = paths(serverRoutes());

  it("finds the server routes, the review pages among them", () => {
    expect(routes).toContain("/review");
    expect(routes).toContain("/review/similar");
    expect(routes).toContain("/review/studio/:videoId");
    expect(routes.every((p) => p.startsWith("/"))).toBe(true);
  });

  it("lets a plugin screen take each path screen-routes.json says it may replace (story 62.04)", () => {
    const allowed = (
      JSON.parse(readFileSync("../shared/plugins/screen-routes.json", "utf8")) as Record<
        string,
        { replaces_core?: string[] }
      >
    )["tv.maktaba.review"]!.replaces_core!;
    const wrapped = new Map<string, string>();
    const walk = (node: ReactNode) =>
      Children.forEach(node, (child) => {
        if (!isValidElement(child)) return;
        const props = (
          child as ReactElement<{ path?: string; element?: ReactNode; children?: ReactNode }>
        ).props;
        const el = props.element;
        if (typeof props.path === "string" && isValidElement(el)) {
          const inner = (el as ReactElement<{ path?: unknown }>).props.path;
          if (typeof inner === "string") wrapped.set(props.path, inner);
        }
        if (props.children) walk(props.children);
      });
    walk(serverRoutes());
    expect([...wrapped.keys()].sort()).toEqual([...allowed].sort());
    for (const [path, inner] of wrapped) expect(inner, path).toBe(path);
  });

  // story 62.11: the hand-written review pages are retired. Each replaced path opens the
  // plugin's screen, or, with no screen there, what the catch-all opens (off for an admin,
  // else the 404); /review/languages goes to the language packs under Settings → Components.
  it("keeps no hand-written review page, and sends /review/languages to Settings", () => {
    const elements = new Map<string, ReactElement>();
    const walk = (node: ReactNode) =>
      Children.forEach(node, (child) => {
        if (!isValidElement(child)) return;
        const props = (
          child as ReactElement<{ path?: string; element?: ReactNode; children?: ReactNode }>
        ).props;
        if (typeof props.path === "string" && isValidElement(props.element))
          elements.set(props.path, props.element);
        if (props.children) walk(props.children);
      });
    walk(serverRoutes());
    const review = [...elements.keys()].filter(
      (p) => p.startsWith("/review") && p !== "/review/languages"
    );
    expect(review.length).toBe(8);
    for (const p of review) {
      const inner = (elements.get(p)!.props as { children?: ReactNode }).children;
      expect(isValidElement(inner), p).toBe(true);
      expect((inner as ReactElement).type, p).toBe(PluginScreenOrNotFound);
    }
    const languages = elements.get("/review/languages")!;
    expect((languages.props as { to?: string }).to).toBe("/settings/components/languages");
  });

  it("is the committed export", () => {
    const want = document(routes);
    if (env?.UPDATE_CORE_ROUTES === "1") writeFileSync(out, want);
    expect(existsSync(out)).toBe(true);
    expect(readFileSync(out, "utf8")).toBe(want);
  });
});
