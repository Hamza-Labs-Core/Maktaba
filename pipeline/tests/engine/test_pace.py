"""When background work runs (story 54.54): any time, or only while nobody is watching.

Both dialects run every test (``db`` fixture).
"""

from __future__ import annotations

import json
import tomllib
from datetime import timedelta
from pathlib import Path
from typing import Any

import pytest

from maktaba_pipeline.components import catalog
from maktaba_pipeline.engine import pace
from maktaba_pipeline.engine.sql import dumps, is_pg, now, to_ts
from maktaba_pipeline.runtime import Database
from tests.engine.factory import make_library, make_video

STAGES = ["content_screen", "word_check", "scan", "transcribe"]


async def _choose(db: Database, every: str, **parts: str) -> None:
    value = dumps({"all": every, "parts": {k.replace("_", "."): v for k, v in parts.items()}})
    cast = "$2::jsonb" if is_pg(db) else "$2"
    await db.execute("DELETE FROM app_settings WHERE key = $1", pace.KEY)
    await db.execute(f"INSERT INTO app_settings (key, value) VALUES ($1, {cast})", pace.KEY, value)


@pytest.fixture
def watching(monkeypatch: pytest.MonkeyPatch) -> None:
    async def yes(_db: Any) -> bool:
        return True

    monkeypatch.setattr(pace, "someone_watching", yes)


@pytest.mark.asyncio
async def test_only_background_parts_wait_and_a_parts_own_choice_wins(
    db: Database, watching: None
) -> None:
    assert await pace.held_stages(db, STAGES) == []  # nothing chosen
    await _choose(db, "quiet")
    # a person waits on review.words, and core.pipeline must always run
    assert await pace.held_stages(db, STAGES) == ["content_screen", "transcribe"]
    await _choose(db, "quiet", transcription="any")
    assert await pace.held_stages(db, STAGES) == ["content_screen"]
    await _choose(db, "any", parental_detect="quiet", review_words="quiet")
    assert await pace.held_stages(db, STAGES) == ["content_screen"]


@pytest.mark.asyncio
async def test_an_installed_plugins_stage_waits_too(db: Database, watching: None) -> None:
    await _choose(db, "quiet")
    row = await db.fetchrow("SELECT stage FROM job_stages WHERE stage = 'enrich'")
    assert row is not None
    await db.execute("UPDATE job_stages SET extension = 'plugin:dev.x' WHERE stage = 'enrich'")
    assert await pace.held_stages(db, ["enrich"]) == ["enrich"]
    # but never the job that brings its data up to date: it can do nothing before that
    await db.execute("UPDATE job_stages SET stage = 'p_1__migrate' WHERE stage = 'enrich'")
    assert await pace.held_stages(db, ["p_1__migrate"]) == []
    # a stage of the manifest whose name only ends the same waits
    own = "p_1_data__migrate"
    await db.execute("UPDATE job_stages SET stage = $1 WHERE stage = 'p_1__migrate'", own)
    assert await pace.held_stages(db, [own]) == [own]
    await db.execute("UPDATE job_stages SET stage = 'enrich' WHERE stage = $1", own)
    await db.execute("DELETE FROM app_settings WHERE key = $1", pace.KEY)
    value = dumps({"all": "quiet", "parts": {"plugin.dev.x": "any"}})
    cast = "$2::jsonb" if is_pg(db) else "$2"
    await db.execute(f"INSERT INTO app_settings (key, value) VALUES ($1, {cast})", pace.KEY, value)
    assert await pace.held_stages(db, ["enrich"]) == []


@pytest.mark.asyncio
async def test_watching_is_the_last_ten_minutes(db: Database) -> None:
    assert not await pace.someone_watching(db)
    v = await make_video(db, await make_library(db))
    user = "00000000-0000-0000-0000-0000000000a1"
    await db.execute(
        "INSERT INTO users (id, username, pw_hash, is_admin) VALUES ($1, 'o', 'x', true)", user
    )
    await db.execute(
        "INSERT INTO playback_state (user_id, video_id, position_sec, updated_at)"
        " VALUES ($1, $2, 5, $3)",
        user,
        v if is_pg(db) else str(v),
        to_ts(db, now() - timedelta(minutes=11)),
    )
    assert not await pace.someone_watching(db)
    await db.execute(
        "UPDATE playback_state SET updated_at = $1", to_ts(db, now() - timedelta(minutes=9))
    )
    assert await pace.someone_watching(db)


@pytest.mark.asyncio
async def test_the_claim_loops_answer_is_kept_and_an_error_holds_nothing(
    monkeypatch: pytest.MonkeyPatch,
) -> None:
    asked = 0

    async def answer(_db: Any, stages: Any) -> list[str]:
        nonlocal asked
        asked += 1
        if asked > 1:
            raise RuntimeError("down")
        return list(stages)

    monkeypatch.setattr(pace, "held_stages", answer)
    p = pace.Pace()
    assert await p.held(None, ["a"]) == ["a"] and await p.held(None, ["a"]) == ["a"]
    assert asked == 1
    p._at -= pace.FRESH_S
    assert await p.held(None, ["a"]) == [] and asked == 2


def test_the_catalog_says_what_the_manifests_do() -> None:
    """What each of Maktaba's plugins starts from and gives is not only declared: its
    manifest's screens, stages and rights have to agree."""
    root = Path(__file__).resolve().parents[3]
    doc = json.loads((root / "shared/plugins/firstparty.json").read_text())
    cat = catalog.default()
    for p in doc["plugins"]:
        m = tomllib.loads(p["manifest"])
        c = cat.get(m["trusted"]["component"])
        assert c is not None, p["id"]
        if "screen" in m:
            assert "person" in c.starts, f"{p['id']} has a page that a person waits on"
        if {s["lane"] for s in m.get("stage", [])} == {"channels"}:
            assert {"air", "service"} & set(c.gives), f"{p['id']} works for live TV"
