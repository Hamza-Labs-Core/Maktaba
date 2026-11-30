// The Worker's bundle (store-deploy.yml, wrangler deploy): code outside store/ that the Worker
// imports, such as the plugin SDK's manifest reader (tools/plugin-sdk/js), resolves its
// packages from store/node_modules only through the config's aliases. A missing alias fails
// the deploy's build, never the tests, since vitest has its own (vitest.config.ts).
import { existsSync, readFileSync, readdirSync, statSync } from "node:fs";
import { join, resolve } from "node:path";
import { describe, expect, it } from "vitest";
// @ts-expect-error a plain ES module script
import { stripJsonc } from "../scripts/containers-config.mjs";

const STORE = resolve(__dirname, "..");
const config = JSON.parse(stripJsonc(readFileSync(join(STORE, "wrangler.jsonc"), "utf8")));

/** The bare package names that the plugin SDK's source imports. */
function sdkPackages(): string[] {
  const dir = join(STORE, "../tools/plugin-sdk/js/src");
  const names = new Set<string>();
  const walk = (d: string) => {
    for (const f of readdirSync(d)) {
      const p = join(d, f);
      if (statSync(p).isDirectory()) walk(p);
      else if (/\.ts$/.test(f) && !/\.test\.ts$/.test(f)) {
        for (const m of readFileSync(p, "utf8").matchAll(/from\s+["']([^"'.][^"']*)["']/g)) {
          const name = m[1] ?? "";
          if (!name.startsWith("node:")) names.add(name);
        }
      }
    }
  };
  walk(dir);
  return [...names].sort();
}

describe("the Worker's bundle config", () => {
  it("aliases every package the plugin SDK imports to a file in store/node_modules", () => {
    const packages = sdkPackages();
    expect(packages).toContain("smol-toml");
    for (const name of packages) {
      const target = config.alias?.[name];
      expect(target, `wrangler.jsonc alias for ${name}`).toMatch(/^\.\/node_modules\//);
      expect(existsSync(join(STORE, target)), `${target} exists`).toBe(true);
    }
  });
});
