"""C10 (story 54.16): the source archive builds, with no network, to the component in the
package; prints C10's JSON. Never a block: a pass is the "reproducible" badge, a warn sends the
version to a person.

    rebuild.py <source folder> <plugin.wasm> <empty target folder>

Rust only today: `cargo build --offline --locked --release --target wasm32-wasip2` with the
runner's pinned release, which the report names. --offline is on purpose: the runner has no
network, so every dependency must be in the archive (vendor/, which `mkp source` adds), and
--locked keeps the versions the developer built with. Two rules make a pass mean something:

- the build goes to a fresh folder outside the source, so a target/ or a .wasm the archive
  carries is never taken for what cargo built;
- both digests must be computed here from files that exist (a missing tool, an unreadable or
  empty file is a warn, never two empty values that are "the same").
"""

from __future__ import annotations

import hashlib
import json
import os
import subprocess
import sys
from pathlib import Path

TARGET = "wasm32-wasip2"
BUILD_SECONDS = 10 * 60
# what cargo says when a dependency is not in the archive and it may not download it
OFFLINE = ("--offline", "offline mode", "no matching package", "unable to update registry", "failed to load source")


def answer(result: str, code: str = "", detail: str = "", **more: object) -> None:
    out: dict[str, object] = {"result": result}
    if code:
        out["code"] = code
    print(json.dumps({**out, "detail": detail, **more}))
    sys.exit(0)


def sha256(path: Path) -> str:
    data = path.read_bytes()
    if not data:
        raise OSError(f"{path.name} is empty")
    return hashlib.sha256(data).hexdigest()


def release(tool: str) -> str:
    """`rustc 1.2.3 (hash date)`, or empty when the tool does not run."""
    try:
        p = subprocess.run([tool, "--version"], capture_output=True, text=True, timeout=60)
    except (OSError, subprocess.TimeoutExpired):
        return ""
    return p.stdout.strip() if p.returncode == 0 else ""


def main() -> None:
    src, packed, target = (Path(a) for a in sys.argv[1:4])
    if not (src / "Cargo.toml").is_file():
        answer("skip", "rebuild_unsupported", "no Cargo.toml at the archive's root: only Rust sources are rebuilt")
    toolchain = release("rustc")
    if not toolchain or not release("cargo"):
        # the runner's fault, not the developer's: said so, and a person looks
        answer("warn", "rebuild_no_toolchain", "the runner has no Rust toolchain", reproducible=False)
    said = {"reproducible": False, "toolchain": toolchain}
    if target.exists():
        answer("warn", "rebuild_failed", "the build folder is not new", **said)
    try:
        p = subprocess.run(
            ["cargo", "build", "--offline", "--locked", "--release", "--target", TARGET, "--target-dir", str(target)],
            cwd=src,
            env={**os.environ, "CARGO_TARGET_DIR": str(target), "CARGO_TERM_COLOR": "never"},
            stdin=subprocess.DEVNULL,
            stdout=subprocess.PIPE,
            stderr=subprocess.STDOUT,
            timeout=BUILD_SECONDS,
        )
    except subprocess.TimeoutExpired:
        answer("warn", "rebuild_failed", f"cargo build took over {BUILD_SECONDS // 60} minutes", **said)
    log = p.stdout.decode("utf-8", "replace")
    if p.returncode != 0:
        code = "rebuild_offline" if any(w in log for w in OFFLINE) else "rebuild_failed"
        answer("warn", code, log[-2000:], **said)
    built = sorted((target / TARGET / "release").glob("*.wasm"))
    if len(built) != 1:
        answer("warn", "rebuild_failed", f"the build made {len(built)} .wasm files, not one", **said)
    try:
        want, got = sha256(packed), sha256(built[0])
    except OSError as e:
        answer("warn", "rebuild_failed", f"could not read a component: {e}", **said)
    if want != got:
        answer("warn", "rebuild_differs", f"built {got}, the package has {want}", **said)
    answer("pass", "", f"the source builds to the same plugin.wasm ({got})", reproducible=True, toolchain=toolchain)


if __name__ == "__main__":
    main()
