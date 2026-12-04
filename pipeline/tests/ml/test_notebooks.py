"""CI test validating checked-in Google Colab training notebooks under tools/ml/ (Story 61.07)."""

from __future__ import annotations

import importlib.util
from pathlib import Path
from typing import Any

REPO_ROOT = Path(__file__).resolve().parents[3]
VALIDATOR_PATH = REPO_ROOT / "tools" / "ml" / "validate_notebooks.py"
NOTEBOOKS_DIR = REPO_ROOT / "tools" / "ml" / "notebooks"


def _load_validator() -> Any:
    spec = importlib.util.spec_from_file_location("maktaba_validate_notebooks", VALIDATOR_PATH)
    assert spec is not None and spec.loader is not None
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    return mod


def test_colab_notebooks_pass_schema_syntax_secret_and_resume_checks() -> None:
    mod = _load_validator()
    errors = mod.validate_directory(NOTEBOOKS_DIR)
    assert errors == [], "\n".join(errors)
