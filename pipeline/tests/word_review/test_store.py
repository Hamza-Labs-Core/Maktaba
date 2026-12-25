"""``store.write`` (Epic 52, story 52.6): a transcript's flags go in one batch, and a flag a
person resolved is left alone. On a recording fake database (no SQL runs), and on a real
one for the writes that must stay within the run's transcript."""

from __future__ import annotations

from collections.abc import AsyncIterator
from contextlib import asynccontextmanager
from typing import Any
from uuid import uuid4

import pytest

from maktaba_pipeline.engine.sql import loads
from maktaba_pipeline.runtime import Database
from maktaba_pipeline.word_review import store
from maktaba_pipeline.word_review.db import array_param
from maktaba_pipeline.word_review.signals import Flag
from maktaba_pipeline.word_review.vocabulary import Vocabulary

pytestmark = pytest.mark.integration  # an event loop opens a socket pair


class _Db:
    dialect = "sqlite"

    def __init__(self, existing: list[dict[str, Any]]) -> None:
        self.existing = existing
        self.statements: list[str] = []
        self.batches: list[list[tuple[Any, ...]]] = []
        self.in_tx = False

    @asynccontextmanager
    async def transaction(self) -> AsyncIterator[None]:
        self.in_tx = True
        try:
            yield
        finally:
            self.in_tx = False

    async def fetchval(self, sql: str, *args: Any) -> Any:
        return 1

    async def fetch(self, sql: str, *args: Any) -> list[dict[str, Any]]:
        return self.existing

    async def execute(self, sql: str, *args: Any) -> None:
        self.statements.append(sql)

    async def executemany(self, sql: str, rows: list[tuple[Any, ...]]) -> None:
        assert self.in_tx, "the batch runs inside the flags transaction"
        self.statements.append(sql)
        self.batches.append(list(rows))


def _flag(seq: int, cs: int = 0) -> Flag:
    return Flag(kind="word", segment_seq=seq, word_index=0, word_count=1, char_start=cs,
                char_len=3, start_sec=0.0, end_sec=0.4, original="كتب", context="كتب",
                language="ar", reasons=["low_prob"], scores={}, priority=0.5,
                candidates=[], key="كتب", pack="lang.ar")  # fmt: skip


@pytest.mark.asyncio
async def test_the_flags_are_one_batch_and_a_resolved_one_is_kept() -> None:
    """2026-11-07: a statement per flag held the transaction for minutes on a busy home."""
    resolved = {"id": "r", "segment_seq": 1, "char_start": 0, "status": "accepted",
                "resolved_by": "someone", "reasons": "[]", "key": "كتب", "language": "ar",
                "scores": "{}"}  # fmt: skip
    db = _Db([resolved])
    transcript = {"id": str(uuid4()), "video_id": str(uuid4()), "library_id": str(uuid4()),
                  "audio_track_id": None}  # fmt: skip
    flags = [_flag(seq) for seq in range(200)]

    done = await store.write(db, transcript, flags, check_version=3)

    assert done == {"written": 199, "removed": 0, "accepted": 0, "kept": 1}
    assert len(db.batches) == 1 and len(db.batches[0]) == 199
    assert sum("INSERT INTO word_flags" in q for q in db.statements) == 1
    assert {row[6] for row in db.batches[0]} == set(range(200)) - {1}
    assert all(row[-1] == 3 and len(row) == 24 for row in db.batches[0])


@pytest.mark.asyncio
async def test_no_flags_runs_no_insert() -> None:
    db = _Db([])
    transcript = {"id": str(uuid4()), "video_id": str(uuid4()), "library_id": str(uuid4()),
                  "audio_track_id": None}  # fmt: skip
    assert (await store.write(db, transcript, [], check_version=1))["written"] == 0
    assert db.batches == []


async def _stored_flag(db: Database, tid: str, vid: Any, lib: Any, cs: int, word: str) -> str:
    fid = store.flag_id(tid, 0, cs)
    await db.execute(
        "INSERT INTO word_flags (id, transcript_id, video_id, library_id, segment_seq,"
        " char_start, char_len, original, language, key, status, reasons)"
        " VALUES ($1, $2, $3, $4, 0, $5, $6, $7, 'ar', $7, 'open', $8)",
        fid, tid, str(vid), str(lib), cs, len(word), word,
        array_param(db, ["not_in_dictionary"]),
    )  # fmt: skip
    return fid


@pytest.mark.asyncio
async def test_a_runs_update_and_delete_touch_only_its_own_transcripts_flags(
    db: Database,
) -> None:
    """Epic 62 story 62.07: the UPDATE (a flag the vocabulary now knows, accepted) and the
    DELETE (an open flag the run no longer finds) match the flag's transcript too, so a
    plugin's statement is tied to the job's transcript. They change exactly the rows they
    changed before: the run's transcript's, never those of another transcript of the same
    video at the same places."""
    from tests.engine.factory import make_library, make_video

    lib = await make_library(db, "دروس")
    vid = await make_video(db, lib, title="درس", duration=60.0)
    await db.execute("INSERT INTO audio_tracks (video_id, track_index) VALUES ($1, 0)", str(vid))
    track = await db.fetchval("SELECT id FROM audio_tracks WHERE video_id = $1", str(vid))
    tids = [str(uuid4()), str(uuid4())]
    for n, tid in enumerate(tids):
        await db.execute(
            "INSERT INTO transcripts (id, video_id, audio_track_id, language, backend, model,"
            " word_level, diarized, is_active, metadata)"
            " VALUES ($1, $2, $3, 'ar', 'mlx-batched', 'w', true, false, $4, '{}')",
            tid, str(vid), track, n == 0,
        )  # fmt: skip
    # each transcript: a flag on a word the vocabulary knows, and one the run will not find
    for tid in tids:
        await _stored_flag(db, tid, vid, lib, 0, "رب")
        await _stored_flag(db, tid, vid, lib, 4, "زيد")
    vocab = Vocabulary(terms={"ar": {"رب": "رب"}})
    run = {"id": tids[0], "video_id": str(vid), "library_id": str(lib), "audio_track_id": None}

    done = await store.write(db, run, [], check_version=1, vocabulary=vocab)

    assert done == {"written": 0, "removed": 1, "accepted": 1, "kept": 0}
    rows = await db.fetch(
        "SELECT transcript_id, char_start, status, scores FROM word_flags"
        " ORDER BY transcript_id, char_start"
    )
    got = {(str(r["transcript_id"]), int(r["char_start"])): r for r in rows}
    assert set(got) == {(tids[0], 0), (tids[1], 0), (tids[1], 4)}
    assert got[(tids[0], 0)]["status"] == "accepted"
    assert loads(got[(tids[0], 0)]["scores"]) == {"source": "vocabulary"}
    # the other transcript's flags at the same places are as they were
    assert got[(tids[1], 0)]["status"] == "open" and got[(tids[1], 4)]["status"] == "open"
