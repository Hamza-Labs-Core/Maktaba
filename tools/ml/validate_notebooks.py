"""Validator for checked-in Maktaba Colab training notebooks (Epic 61, Story 61.07).

Checks:
1. Valid nbformat 4 JSON structure with clean empty ``outputs`` and null
   ``execution_count`` on every code cell (no leaked runtime logs or paths).
2. Every Python code cell parses cleanly with ``ast.parse`` after neutralizing
   Colab/IPython line magics (``%...`` / ``!...``).
3. Zero committed secrets (API keys, HF tokens, private keys, or personal paths).
4. Common Maktaba training invariants: ``leakage_check_passed`` verification,
   Drive checkpoint auto-resume (``resume_from_checkpoint``), safetensors export,
   and ``maktaba-model.json`` SHA-256 manifest emission.
5. Whisper notebook invariants (``whisper_turbo_finetune.ipynb``):
   - Master weights loaded in ``torch.float32`` (never fp16 weights with ``fp16=True``).
   - Mixed precision (``bf16`` and ``fp16``) and ``label_names=["labels"]`` in
     ``Seq2SeqTrainingArguments`` (required for PEFT/LoRA eval).
   - 30-second audio limit and 448-token label limit filtering.
   - MLX export remaps HF Whisper keys to OpenAI/mlx-whisper keys (``.blocks``,
     ``.query``, ``.mlp1``, ``.swapaxes(1, 2)`` for Conv1d, drops ``proj_out.weight``
     and ``encoder.positional_embedding``, writes OpenAI ``ModelDimensions`` keys in
     ``config.json``).
6. Embedder notebook invariants (``embedder_finetune.ipynb``):
   - Fixed-width non-null negative columns (no ragged ``Dataset.from_list`` rows).
   - ``BatchSamplers.NO_DUPLICATES`` passed as ``batch_sampler`` in
     ``SentenceTransformerTrainingArguments``.
   - Production E5 prefixes (``"query: "`` / ``"passage: "``).
   - ``embedding_dim`` verified as 384 and ``safe_serialization=True``.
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
    ("safetensors serialization", "safetensors"),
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


def _call_name(node: ast.Call) -> str:
    func = node.func
    if isinstance(func, ast.Name):
        return func.id
    if isinstance(func, ast.Attribute):
        return func.attr
    return ""


def _kw_arg(call: ast.Call, name: str) -> ast.expr | None:
    for kw in call.keywords:
        if kw.arg == name:
            return kw.value
    return None


def _is_attr_chain(node: ast.expr | None, *parts: str) -> bool:
    cur = node
    for part in reversed(parts[1:]):
        if not isinstance(cur, ast.Attribute) or cur.attr != part:
            return False
        cur = cur.value
    return isinstance(cur, ast.Name) and cur.id == parts[0]


def _validate_whisper_invariants(
    path: Path, combined_code: str, trees: list[ast.Module]
) -> list[str]:
    errors: list[str] = []

    from_pretrained_calls: list[ast.Call] = []
    seq2seq_args_calls: list[ast.Call] = []
    for tree in trees:
        for node in ast.walk(tree):
            if isinstance(node, ast.Call):
                cname = _call_name(node)
                if cname == "from_pretrained" and isinstance(node.func, ast.Attribute):
                    if (
                        isinstance(node.func.value, ast.Name)
                        and node.func.value.id == "WhisperForConditionalGeneration"
                    ):
                        from_pretrained_calls.append(node)
                elif cname == "Seq2SeqTrainingArguments":
                    seq2seq_args_calls.append(node)

    if not from_pretrained_calls:
        errors.append(f"{path}: missing WhisperForConditionalGeneration.from_pretrained call")
    else:
        for call in from_pretrained_calls:
            dtype_expr = _kw_arg(call, "torch_dtype")
            if not _is_attr_chain(dtype_expr, "torch", "float32"):
                errors.append(
                    f"{path}: WhisperForConditionalGeneration.from_pretrained must pass "
                    "torch_dtype=torch.float32 (avoids GradScaler fp16 unscale crash)"
                )

    if not seq2seq_args_calls:
        errors.append(f"{path}: missing Seq2SeqTrainingArguments call")
    else:
        for call in seq2seq_args_calls:
            label_names = _kw_arg(call, "label_names")
            valid_labels = (
                isinstance(label_names, (ast.List, ast.Tuple))
                and len(label_names.elts) == 1
                and isinstance(label_names.elts[0], ast.Constant)
                and label_names.elts[0].value == "labels"
            )
            if not valid_labels:
                errors.append(
                    f"{path}: Seq2SeqTrainingArguments must set label_names=['labels'] "
                    "for PEFT/LoRA evaluation"
                )
            if _kw_arg(call, "bf16") is None or _kw_arg(call, "fp16") is None:
                errors.append(f"{path}: Seq2SeqTrainingArguments must set both bf16 and fp16 flags")

    whisper_markers: tuple[tuple[str, str], ...] = (
        ("30-second audio limit filter", "30.0"),
        ("448-token label limit filter", "448"),
        ("MLX HF->OpenAI block remap", ".blocks"),
        ("MLX HF->OpenAI attention remap", ".query"),
        ("MLX HF->OpenAI MLP remap", ".mlp1"),
        ("MLX Conv1d axis transpose", "swapaxes(1, 2)"),
        ("MLX tied proj_out exclusion", "proj_out.weight"),
        ("MLX sinusoidal positional embedding exclusion", "encoder.positional_embedding"),
        ("MLX ModelDimensions config keys", "n_audio_ctx"),
        ("MLX safetensors weights file", "weights.safetensors"),
    )
    for label, marker in whisper_markers:
        if marker not in combined_code:
            errors.append(f"{path}: Whisper notebook missing {label} ({marker!r})")

    return errors


def _validate_embedder_invariants(
    path: Path, combined_code: str, trees: list[ast.Module]
) -> list[str]:
    errors: list[str] = []

    st_args_calls: list[ast.Call] = []
    save_calls: list[ast.Call] = []
    for tree in trees:
        for node in ast.walk(tree):
            if isinstance(node, ast.Call):
                cname = _call_name(node)
                if cname == "SentenceTransformerTrainingArguments":
                    st_args_calls.append(node)
                elif cname == "save_pretrained":
                    save_calls.append(node)

    if not st_args_calls:
        errors.append(f"{path}: missing SentenceTransformerTrainingArguments call")
    else:
        for call in st_args_calls:
            sampler = _kw_arg(call, "batch_sampler")
            if not _is_attr_chain(sampler, "BatchSamplers", "NO_DUPLICATES"):
                errors.append(
                    f"{path}: SentenceTransformerTrainingArguments must set "
                    "batch_sampler=BatchSamplers.NO_DUPLICATES"
                )

    if not any(
        isinstance(_kw_arg(c, "safe_serialization"), ast.Constant)
        and _kw_arg(c, "safe_serialization").value is True  # type: ignore[union-attr]
        for c in save_calls
    ):
        errors.append(f"{path}: model.save_pretrained must set safe_serialization=True")

    if "if idx < len(negs):" in combined_code:
        errors.append(
            f"{path}: ragged negative column construction ('if idx < len(negs):') "
            "produces None cells in Dataset.from_list"
        )

    embedder_markers: tuple[tuple[str, str], ...] = (
        ("E5 query prefix", '"query: "'),
        ("E5 passage prefix", '"passage: "'),
        ("384-d embedding_dim check", "embedding_dim"),
        ("384 halfvec dimension guard", "384"),
        ("safetensors output verification", "model.safetensors"),
    )
    for label, marker in embedder_markers:
        if marker not in combined_code:
            errors.append(f"{path}: Embedder notebook missing {label} ({marker!r})")

    return errors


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
    parsed_trees: list[ast.Module] = []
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
                parsed_trees.append(ast.parse(cleaned, filename=f"{path}#cell-{idx}"))
            except SyntaxError as exc:
                errors.append(f"{path}: code cell {idx} syntax error: {exc}")
            all_code_parts.append(src)

    combined_code = "\n".join(all_code_parts)
    for label, marker in REQUIRED_MARKERS:
        if marker not in combined_code:
            errors.append(f"{path}: missing required {label} ({marker!r})")

    name = path.name.lower()
    if "whisper" in name:
        errors.extend(_validate_whisper_invariants(path, combined_code, parsed_trees))
    elif "embedder" in name:
        errors.extend(_validate_embedder_invariants(path, combined_code, parsed_trees))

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
    findings = validate_notebook(target) if target.is_file() else validate_directory(target)
    if findings:
        sys.stderr.write(f"FAILED: {len(findings)} notebook validation issue(s) found.\n")
        for msg in findings:
            sys.stderr.write(f" - {msg}\n")
        return 1
    sys.stdout.write(f"OK: validated notebooks at {target}\n")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
