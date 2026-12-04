"""Validator for checked-in Maktaba Colab training notebooks (Epic 61, Story 61.07).

Checks:
1. Valid nbformat 4 JSON structure with clean empty ``outputs`` and null
   ``execution_count`` on every code cell (no leaked runtime logs or paths).
2. Every Python code cell parses cleanly with ``ast.parse`` after neutralizing
   Colab/IPython line magics (``%...`` / ``!...``).
3. Zero committed secrets (API keys, HF tokens, private keys, or personal paths).
4. Required Maktaba training invariants: ``leakage_check_passed`` verification,
   Drive checkpoint auto-resume (``get_last_checkpoint`` / ``resume_from_checkpoint``),
   and ``maktaba-model.json`` SHA-256 manifest emission.
"""

from __future__ import annotations

import ast
import json
import re
import sys
from pathlib import Path
from typing import Any

FORBIDDEN_PATTERNS: tuple[tuple[str, re.Pattern[str]], ...] = (
    ("Google API key", re.compile(r"AIza[0-9A-Za-z\-_]{20,}")),
    ("Hugging Face token", re.compile(r"\bhf_[0-9A-Za-z]{20,}")),
    ("OpenAI-style key", re.compile(r"\bsk-[0-9A-Za-z\-_]{20,}")),
    ("Private key block", re.compile(r"-----BEGIN [A-Z ]*PRIVATE KEY-----")),
    ("Local macOS user path", re.compile(r"/Users/[A-Za-z0-9._-]+/")),
    ("Local macOS volume path", re.compile(r"/Volumes/[A-Za-z0-9._-]+/")),
)

REQUIRED_MARKERS: tuple[tuple[str, str], ...] = (
    ("leakage guard check", "leakage_check_passed"),
    ("Drive checkpoint auto-resume", "resume_from_checkpoint"),
    ("maktaba-model.json manifest writer", "maktaba-model.json"),
)


def _cell_source(cell: dict[str, Any]) -> str:
    src = cell.get("source", "")
    if isinstance(src, list):
        return "".join(str(x) for x in src)
    return str(src)


def _strip_ipython_magics(source: str) -> str:
    lines: list[str] = []
    for line in source.splitlines():
        stripped = line.lstrip()
        if stripped.startswith(("!", "%", "%%")):
            indent = line[: len(line) - len(stripped)]
            lines.append(f"{indent}pass  # ipython magic stripped for syntax check")
        else:
            lines.append(line)
    return "\n".join(lines) + "\n"


def validate_notebook(path: Path) -> list[str]:
    """Validate one ``.ipynb`` file and return a list of error strings (empty = valid)."""
    errors: list[str] = []
    try:
        nb = json.loads(path.read_text(encoding="utf-8"))
    except (OSError, json.JSONDecodeError) as exc:
        return [f"{path}: invalid JSON: {exc}"]

    if not isinstance(nb, dict):
        return [f"{path}: notebook root must be a JSON object"]

    if nb.get("nbformat") != 4:
        errors.append(f"{path}: nbformat must be 4, got {nb.get('nbformat')!r}")

    cells = nb.get("cells")
    if not isinstance(cells, list) or not cells:
        return [*errors, f"{path}: cells must be a non-empty list"]

    all_code_parts: list[str] = []
    for idx, cell in enumerate(cells):
        if not isinstance(cell, dict):
            errors.append(f"{path}: cell {idx} is not an object")
            continue
        ctype = cell.get("cell_type")
        src = _cell_source(cell)

        for label, pat in FORBIDDEN_PATTERNS:
            if pat.search(src) is not None:
                errors.append(f"{path.name}: cell {idx} contains forbidden {label}")

        if ctype == "code":
            if cell.get("outputs"):
                errors.append(f"{path}: code cell {idx} must have empty outputs")
            if cell.get("execution_count") is not None:
                errors.append(f"{path}: code cell {idx} must have execution_count=null")
            cleaned = _strip_ipython_magics(src)
            try:
                ast.parse(cleaned, filename=f"{path}#cell-{idx}")
            except SyntaxError as exc:
                errors.append(f"{path}: code cell {idx} syntax error: {exc}")
            all_code_parts.append(src)

    combined_code = "\n".join(all_code_parts)
    for label, marker in REQUIRED_MARKERS:
        if marker not in combined_code:
            errors.append(f"{path}: missing required {label} ({marker!r})")

    return errors


def validate_directory(notebooks_dir: Path) -> list[str]:
    """Validate every ``*.ipynb`` file under ``notebooks_dir``."""
    paths = sorted(notebooks_dir.glob("*.ipynb"))
    if not paths:
        return [f"{notebooks_dir}: no .ipynb notebooks found"]
    errors: list[str] = []
    for nb_path in paths:
        errors.extend(validate_notebook(nb_path))
    return errors


def main(argv: list[str] | None = None) -> int:
    args = argv if argv is not None else sys.argv[1:]
    target = Path(args[0]) if args else Path(__file__).resolve().parent / "notebooks"
    findings = (
        validate_notebook(target) if target.is_file() else validate_directory(target)
    )
    if findings:
        sys.stderr.write(
            f"FAILED: {len(findings)} notebook validation issue(s) found.\n"
        )
        for msg in findings:
            sys.stderr.write(f" - {msg}\n")
        return 1
    sys.stdout.write(f"OK: validated notebooks at {target}\n")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
