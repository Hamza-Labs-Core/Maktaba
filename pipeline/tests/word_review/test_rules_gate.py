"""The correction rules follow the review switch (Epic 62, story 62.10).

The transcript commit (``transcribe`` and ``second_listen``) applies the correction rules only
while review is on at the home: ``review_on`` is ``_own`` over the home's ``review.words``
row, read by the worker and carried in the job's frame. Off, no rule is applied and, on
Postgres, the new transcript is marked ``rules_skipped``; the marks no automatic rule covers
are cleared in batches when review opens again. The gate itself is tested beside the
components (``tests/components/test_stage_groups.py``), the engine (``tests/engine/test_run.py``)
and the runner's frame (``tests/plugins/firstparty/test_runner_protocol.py``)."""

from __future__ import annotations

import uuid
from typing import Any

import pytest
from maktaba_fp_transcription.stages import second_listen as sl
from maktaba_fp_transcription.stages import transcribe as tr

from maktaba_pipeline.components.stages import REVIEW_COMPONENT
from maktaba_pipeline.engine.sql import is_pg
from maktaba_pipeline.engine.stages.component_catchup import clear_review_marks
from maktaba_pipeline.runtime import Database
from maktaba_pipeline.stt.settings import Sentence, Transcript, WhisperSettings
from maktaba_pipeline.transcript.rules import clear_uncovered_marks
from tests.stages.world import make_show

WRONG, RIGHT = "البخارى", "البخاري"


def _result(text: str = f"قال {WRONG} حديثا") -> Transcript:
    return Transcript(
        sentences=[Sentence(1.0, 3.5, text, -0.2, 0.01)],
        audio_sec=5.0,
        language="ar",
        model="whisper-test",
        gpu_sec=0.5,
        detected_language="ar",
        backend="mlx-batched",
    )


async def _video(db: Database) -> tuple[Any, Any]:
    w = await make_show(db, episodes=1, loose=0)
    vid = w.episodes[0]
    lib = await db.fetchval("SELECT library_id FROM videos WHERE id = $1", vid)
    return vid, lib


async def _rule(db: Database, lib: Any, *, action: str = "auto_apply", mode: str = "exact") -> str:
    rid = str(uuid.uuid4())
    await db.execute(
        "INSERT INTO correction_rules (id, scope, scope_id, language, wrong, wrong_key,"
        " right_text, match_mode, action, enabled)"
        " VALUES ($1, 'library', $2, 'ar', $3, $4, $5, $6, $7, true)",
        rid,
        lib,
        WRONG,
        RIGHT,
        RIGHT,
        mode,
        action,
    )
    return rid


async def _marked(db: Database, tid: Any) -> bool:
    meta = await db.fetchval("SELECT metadata FROM transcripts WHERE id = $1", tid)
    if isinstance(meta, str):
        import json

        meta = json.loads(meta)
    return bool((meta or {}).get("rules_skipped"))


async def _text(db: Database, tid: Any) -> str:
    return str(
        await db.fetchval(
            "SELECT text FROM transcript_segments WHERE transcript_id = $1 AND seq = 0", tid
        )
    )


async def _hits(db: Database, rid: str) -> int:
    return int(await db.fetchval("SELECT hits FROM correction_rules WHERE id = $1", rid))


@pytest.mark.integration
@pytest.mark.asyncio
@pytest.mark.parametrize("on", [True, False], ids=["review_on", "review_off"])
async def test_the_commit_applies_rules_only_while_review_is_on(db: Database, on: bool) -> None:
    vid, lib = await _video(db)
    auto = await _rule(db, lib)
    tid = await tr._store(db, vid, _result(), WhisperSettings(), review_on=on)
    flags = int(await db.fetchval("SELECT count(*) FROM word_flags WHERE transcript_id = $1", tid))
    edits = int(
        await db.fetchval("SELECT count(*) FROM transcript_edits WHERE transcript_id = $1", tid)
    )
    if on:
        assert RIGHT in await _text(db, tid)
        assert edits == 1 and await _hits(db, auto) == 1
        assert not await _marked(db, tid)
    else:
        assert WRONG in await _text(db, tid)
        assert edits == 0 and flags == 0 and await _hits(db, auto) == 0
        # marked only where a catch-up can use it (fix runs are Postgres-only)
        assert await _marked(db, tid) is is_pg(db)

    # the second listen's transcript: the same gate
    row = await db.fetchrow("SELECT * FROM transcripts WHERE id = $1", tid)
    tid2 = await sl._store(
        db,
        vid,
        row,
        {},
        _result(f"ثم قال {WRONG} حديثا"),
        {"model": "m", "source": "hf"},
        review_on=on,
    )
    if on:
        assert RIGHT in await _text(db, tid2) and not await _marked(db, tid2)
    else:
        assert WRONG in await _text(db, tid2)
        assert await _marked(db, tid2) is is_pg(db)


@pytest.mark.integration
@pytest.mark.asyncio
async def test_suggest_rules_write_no_flag_while_review_is_off(db: Database) -> None:
    vid, lib = await _video(db)
    await _rule(db, lib, action="suggest", mode="folded")
    tid = await tr._store(db, vid, _result(), WhisperSettings(), review_on=False)
    assert (
        int(await db.fetchval("SELECT count(*) FROM word_flags WHERE transcript_id = $1", tid)) == 0
    )
    tid = await tr._store(db, vid, _result(), WhisperSettings(), review_on=True)
    assert (
        int(await db.fetchval("SELECT count(*) FROM word_flags WHERE transcript_id = $1", tid)) == 1
    )


@pytest.mark.integration
@pytest.mark.asyncio
async def test_marks_no_rule_covers_are_cleared_in_batches_when_review_opens(
    db: Database,
) -> None:
    if not is_pg(db):
        assert await clear_uncovered_marks(db) == 0  # a SQLite home marks nothing
        return
    vid, lib = await _video(db)
    covered = await tr._store(db, vid, _result(), WhisperSettings(), review_on=False)
    w = await make_show(db, episodes=5, loose=0)
    bare = [
        await tr._store(db, v, _result(), WhisperSettings(), review_on=False) for v in w.episodes
    ]
    await _rule(db, lib)  # covers the first video's library only
    # a suggest rule and a folded automatic rule cover nothing
    other_lib = await db.fetchval("SELECT library_id FROM videos WHERE id = $1", w.episodes[0])
    await _rule(db, other_lib, action="suggest", mode="folded")
    assert await clear_review_marks(db, {"transcription": None}) is None
    assert await clear_uncovered_marks(db, batch=2) == len(bare)
    assert await _marked(db, covered)
    assert not any([await _marked(db, t) for t in bare])
    # no enabled automatic rule at all: every mark goes, through component_catchup
    await db.execute("UPDATE correction_rules SET enabled = false")
    assert await clear_review_marks(db, {REVIEW_COMPONENT: None}) == 1
    assert not await _marked(db, covered)
