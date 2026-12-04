"""Tests for tools/ml/validate_notebooks.py and the checked-in Colab notebooks (Story 61.07)."""

from __future__ import annotations

import json
import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))

import validate_notebooks  # noqa: E402

NOTEBOOKS_DIR = Path(__file__).resolve().parent / "notebooks"


def test_checked_in_notebooks_are_valid() -> None:
    assert (NOTEBOOKS_DIR / "whisper_turbo_finetune.ipynb").exists()
    assert (NOTEBOOKS_DIR / "embedder_finetune.ipynb").exists()
    assert validate_notebooks.validate_directory(NOTEBOOKS_DIR) == []
    assert validate_notebooks.main([str(NOTEBOOKS_DIR)]) == 0


def test_validator_rejects_secrets_outputs_syntax_and_missing_markers(
    tmp_path: Path,
) -> None:
    bad_nb = {
        "nbformat": 4,
        "nbformat_minor": 5,
        "metadata": {},
        "cells": [
            {
                "cell_type": "code",
                "execution_count": 1,
                "metadata": {},
                "outputs": [{"output_type": "stream", "text": ["leaked"]}],
                "source": [
                    'API_KEY = "AIzaSyA123456789012345678901234567890"\n',
                    "def broken(:\n",
                ],
            }
        ],
    }
    p = tmp_path / "bad.ipynb"
    p.write_text(json.dumps(bad_nb), encoding="utf-8")
    errors = validate_notebooks.validate_notebook(p)
    joined = "\n".join(errors)
    assert "Google API key" in joined
    assert "empty outputs" in joined
    assert "execution_count=null" in joined
    assert "syntax error" in joined
    assert "leakage_check_passed" in joined
    assert "resume_from_checkpoint" in joined
    assert "maktaba-model.json" in joined
