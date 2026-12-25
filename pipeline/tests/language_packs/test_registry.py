"""``language_packs.registry.load`` (Epic 52 story 52.15, Epic 62 story 62.07): the worker's
database builds the registry and writes its ``language_packs`` report; a first-party
plugin's database (``engine_hooks`` False: word_check in tv.maktaba.review's runner) builds
the same registry from the same packs and writes no report, which its role may not.

On a database: the integration tier (SQLite; Postgres with ``MAKTABA_TEST_PG_URL``)."""

from __future__ import annotations

from collections.abc import Iterator
from pathlib import Path

import pytest

from maktaba_pipeline.components import packs as component_packs
from maktaba_pipeline.language_packs import registry
from maktaba_pipeline.language_packs.ar import morphology
from maktaba_pipeline.runtime import Database

from .fixtures import install

pytestmark = pytest.mark.integration


@pytest.fixture(autouse=True)
def packs_here(tmp_path: Path, monkeypatch: pytest.MonkeyPatch) -> Iterator[Path]:
    root = install(tmp_path / "components", "lang.ar", "lang.en")
    monkeypatch.setenv(component_packs.ENV, str(root))
    monkeypatch.setattr(morphology, "available", lambda: True)
    monkeypatch.setattr(morphology, "analyse", lambda w: [(w, "noun", w, -1.0)])
    registry.forget()
    yield root
    registry.forget()


async def _reported(db: Database) -> dict[str, str]:
    rows = await db.fetch("SELECT code, state FROM language_packs")
    return {str(r["code"]): str(r["state"]) for r in rows}


@pytest.mark.asyncio
async def test_the_workers_database_writes_the_report(db: Database) -> None:
    reg = await registry.load(db)
    assert {"ar", "en"} <= set(reg.packs)
    reported = await _reported(db)
    assert reported.get("ar") == "loaded" and reported.get("en") == "loaded", reported
    assert reported.get("fallback") == "loaded"


@pytest.mark.asyncio
async def test_a_plugins_database_reads_the_packs_and_writes_no_report(
    db: Database, monkeypatch: pytest.MonkeyPatch
) -> None:
    monkeypatch.setattr(db, "engine_hooks", False)
    reg = await registry.load(db)
    # the same packs, read from the same folders
    assert {"ar", "en"} <= set(reg.packs)
    assert {r.code: r.state for r in reg.rows}["ar"] == "loaded"
    assert await _reported(db) == {}
    # the worker's next load (a new revision of the folders is not needed: the report is
    # written whenever the worker builds the registry) still reports
    registry.forget()
    monkeypatch.setattr(db, "engine_hooks", True)
    await registry.load(db)
    assert (await _reported(db)).get("ar") == "loaded"
