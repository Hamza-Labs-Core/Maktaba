"""tv.maktaba.core-media's tests run from the pipeline's environment, with its test fixtures."""

from __future__ import annotations

import sys
from pathlib import Path

import pytest

PIPELINE = Path(__file__).resolve().parents[4] / "pipeline"
if str(PIPELINE) not in sys.path:
    sys.path.insert(0, str(PIPELINE))

from tests.engine.fixtures_db import db, pg_template, sqlite_template  # noqa: E402,F401


@pytest.fixture(autouse=True)
def _no_copy_wait(monkeypatch: pytest.MonkeyPatch) -> None:
    """A scan waits for files that may still be being copied; a test's files are all new."""
    from maktaba_pipeline.scanner import service

    monkeypatch.setattr(service, "SETTLE_S", 0.0)
