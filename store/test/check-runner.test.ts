// C10 (story 54.16) fails closed: rebuild.py passes only when cargo really built the bytes in
// the package. cargo and rustc are stand-ins on PATH; selftest.sh runs the real ones on Linux.
import { spawnSync } from "node:child_process";
import { chmodSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { afterEach, beforeEach, describe, expect, it } from "vitest";

const RUNNER = resolve(__dirname, "../check-runner");
const PYTHON = spawnSync("python3", ["-c", "import sys; print(sys.executable)"], { encoding: "utf8" }).stdout.trim();
let dir: string;
beforeEach(() => {
  dir = mkdtempSync(join(tmpdir(), "c10-"));
  for (const d of ["bin", "src", "pkg"]) mkdirSync(join(dir, d));
  writeFileSync(join(dir, "src/Cargo.toml"), "[package]\n");
  writeFileSync(join(dir, "pkg/plugin.wasm"), "the component");
});
afterEach(() => rmSync(dir, { recursive: true, force: true }));

function tool(name: string, script: string) {
  writeFileSync(join(dir, "bin", name), `#!/bin/sh\n${script}\n`);
  chmodSync(join(dir, "bin", name), 0o755);
}
/** cargo: answers --version, writes its arguments down, then does `build` in $CARGO_TARGET_DIR. */
function toolchain(build: string) {
  tool("rustc", 'echo "rustc 1.2.3 (abc 2026-01-01)"');
  tool("cargo", `[ "$1" = --version ] && { echo cargo; exit 0; }\necho "$*" > "${dir}/args"\nout="$CARGO_TARGET_DIR/wasm32-wasip2/release"\n/bin/mkdir -p "$out"\n${build}`);
}
function rebuild(): Record<string, unknown> {
  const p = spawnSync(PYTHON, [join(RUNNER, "rebuild.py"), join(dir, "src"), join(dir, "pkg/plugin.wasm"), join(dir, "target")], {
    encoding: "utf8",
    env: { PATH: join(dir, "bin") },
  });
  expect(p.status, p.stderr).toBe(0);
  return JSON.parse(p.stdout) as Record<string, unknown>;
}

describe("C10, the rebuild", () => {
  it("passes on the same bytes, offline and locked, and names the toolchain", () => {
    toolchain('printf "the component" > "$out/p.wasm"');
    expect(rebuild()).toMatchObject({ result: "pass", reproducible: true, toolchain: "rustc 1.2.3 (abc 2026-01-01)" });
    expect(readFileSync(join(dir, "args"), "utf8")).toMatch(/^build --offline --locked --release --target wasm32-wasip2 --target-dir /);
  });

  it("flags other bytes", () => {
    toolchain('printf "something else" > "$out/p.wasm"');
    expect(rebuild()).toMatchObject({ result: "warn", code: "rebuild_differs", reproducible: false });
  });

  it("never passes with no toolchain, nothing built, or two empty files", () => {
    expect(rebuild()).toMatchObject({ result: "warn", code: "rebuild_no_toolchain", reproducible: false });
    toolchain("true");
    expect(rebuild()).toMatchObject({ result: "warn", code: "rebuild_failed", reproducible: false });
    rmSync(join(dir, "target"), { recursive: true });
    writeFileSync(join(dir, "pkg/plugin.wasm"), "");
    toolchain(': > "$out/p.wasm"');
    expect(rebuild()).toMatchObject({ result: "warn", code: "rebuild_failed", reproducible: false });
  });

  it("does not take a component the archive carries for what cargo built", () => {
    const planted = join(dir, "src/target/wasm32-wasip2/release");
    mkdirSync(planted, { recursive: true });
    writeFileSync(join(planted, "p.wasm"), "the component");
    toolchain("true");
    expect(rebuild()).toMatchObject({ result: "warn", code: "rebuild_failed" });
  });

  it("says when a dependency is not in the archive, and when the build fails", () => {
    toolchain('echo "error: no matching package named x found" >&2; exit 101');
    expect(rebuild()).toMatchObject({ result: "warn", code: "rebuild_offline", detail: expect.stringContaining("no matching package") });
    rmSync(join(dir, "target"), { recursive: true });
    toolchain('echo "error[E0425]" >&2; exit 101');
    expect(rebuild()).toMatchObject({ result: "warn", code: "rebuild_failed" });
  });

  it("skips a source that is not Rust", () => {
    rmSync(join(dir, "src/Cargo.toml"));
    expect(rebuild()).toMatchObject({ result: "skip", code: "rebuild_unsupported" });
  });
});

describe("the runner's setup", () => {
  it("reads the Rust release from the template every new plugin gets", () => {
    const pinned = readFileSync(resolve(RUNNER, "../../plugind/crates/mkp/template/rust/rust-toolchain.toml"), "utf8");
    const v = spawnSync("bash", [join(RUNNER, "rust-version.sh")], { encoding: "utf8" }).stdout.trim();
    expect(v).toMatch(/^\d+\.\d+\.\d+$/);
    expect(pinned).toContain(`channel = "${v}"`);
  });

  it("the generated events answer library/list, the plugin API's own call", () => {
    const p = spawnSync("python3", [join(RUNNER, "generate_fixtures.py"), join(dir, "generated.json")], { encoding: "utf8" });
    expect(p.status, p.stderr).toBe(0);
    const out = JSON.parse(readFileSync(join(dir, "generated.json"), "utf8")) as Record<string, { items: unknown[]; more: boolean }>;
    expect(out["library/list"]!.items).toHaveLength(50);
    expect(out["library/list"]!.more).toBe(false);
    expect(Object.keys(out)).not.toContain("library/videos");
  });
});
