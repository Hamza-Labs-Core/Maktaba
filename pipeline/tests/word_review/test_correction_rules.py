"""Unit and integration tests for scoped learned correction rules (Epic 61, story 61.03)."""

from __future__ import annotations

import json
import os
from pathlib import Path
from typing import Any
from uuid import uuid4

import pytest
from maktaba_fp_transcription.stages import transcribe as tr

from maktaba_pipeline.runtime import Database
from maktaba_pipeline.stt.settings import Sentence, Transcript, WhisperSettings, Word
from maktaba_pipeline.text.arabic import fold
from maktaba_pipeline.transcript.rules import (
    CorrectionRule,
    apply_rules,
    find_rule_spans,
    load_rules,
)
from tests.stages.world import make_show

_ROOT = Path(__file__).resolve().parents[3]


class _FakeDB:
    dialect = "sqlite"

    def __init__(self) -> None:
        self.rules: list[dict[str, Any]] = []
        self.segments: list[dict[str, Any]] = []
        self.existing_edits: list[dict[str, Any]] = []
        self.undone_edits: list[dict[str, Any]] = []
        self.existing_flags: list[dict[str, Any]] = []
        self.edits: list[tuple[Any, ...]] = []
        self.flags: list[tuple[Any, ...]] = []
        self.hits: dict[str, int] = {}
        self.revisions = 0
        self.video_id = str(uuid4())

    async def fetch(self, sql: str, *args: Any) -> list[dict[str, Any]]:
        if "FROM correction_rules" in sql:
            return [r for r in self.rules if r["enabled"] and r["language"] == args[0]]
        if "FROM transcript_segments" in sql:
            return list(self.segments)
        if "FROM transcript_edits" in sql and "undone_at IS NOT NULL" in sql:
            return list(self.undone_edits)
        if "FROM transcript_edits" in sql:
            return list(self.existing_edits)
        if "FROM word_flags" in sql:
            return list(self.existing_flags)
        return []

    async def fetchrow(self, sql: str, *args: Any) -> dict[str, Any] | None:
        if "FROM transcripts" in sql:
            return {"video_id": self.video_id, "audio_track_id": 1}
        return None

    async def execute(self, sql: str, *args: Any) -> None:
        if "INSERT INTO transcript_edits" in sql:
            self.edits.append(args)
        elif "INSERT INTO word_flags" in sql:
            self.flags.append(args)
        elif "UPDATE transcript_segments" in sql:
            for s in self.segments:
                if s["seq"] == args[1]:
                    s["text"] = args[2]
                    s["word_data"] = args[3]
        elif "UPDATE transcripts SET revision" in sql:
            self.revisions += 1
        elif "UPDATE correction_rules SET hits" in sql:
            rid = str(args[0])
            self.hits[rid] = self.hits.get(rid, 0) + int(args[1])


def test_shared_fold_and_punctuation_fixture() -> None:
    fixture = json.loads((_ROOT / "shared" / "testdata" / "review_fold.json").read_text("utf-8"))
    for case in fixture["fold_cases"]:
        assert fold(case["input"]).replace(" ", "") == case["key"], case
    for sc in fixture["span_cases"]:
        rule = CorrectionRule(
            "r",
            "global",
            None,
            "ar",
            sc["query"],
            fold(sc["query"]).replace(" ", ""),
            sc["replacement"],
            sc["mode"],
            "auto_apply",
        )
        got = find_rule_spans(sc["text"], rule)
        want = [(s["char_start"], s["char_len"]) for s in sc["expected_spans"]]
        assert got == want, sc
        out = sc["text"]
        for cs, cl in reversed(got):
            out = out[:cs] + sc["replacement"] + out[cs + cl :]
        assert out == sc["expected_after"], sc


def test_find_rule_spans_exact_and_folded() -> None:
    text = "روى الامام «البُخاري»، عن البخارى!"
    exact = CorrectionRule("r1", "global", None, "ar", "البُخاري", "البخاري", "البخاري", "exact")
    folded = CorrectionRule("r2", "global", None, "ar", "البخاري", "البخاري", "البخاري", "folded")
    ex = find_rule_spans(text, exact)
    assert len(ex) == 1
    assert text[ex[0][0] : ex[0][0] + ex[0][1]] == "البُخاري"
    fl = find_rule_spans(text, folded)
    assert len(fl) == 2
    assert text[fl[1][0] : fl[1][0] + fl[1][1]] == "البخارى"


@pytest.mark.asyncio
async def test_scope_precedence_speaker_beats_library_and_global() -> None:
    db = _FakeDB()
    lib_id, spk_id = str(uuid4()), str(uuid4())
    db.rules = [
        {
            "id": str(uuid4()),
            "scope": "global",
            "scope_id": None,
            "language": "ar",
            "wrong": "الصلوة",
            "wrong_key": "الصلوه",
            "right_text": "الصلاة-عام",
            "match_mode": "exact",
            "action": "auto_apply",
            "enabled": True,
        },
        {
            "id": str(uuid4()),
            "scope": "library",
            "scope_id": lib_id,
            "language": "ar",
            "wrong": "الصلوة",
            "wrong_key": "الصلوه",
            "right_text": "الصلاة-مكتبة",
            "match_mode": "exact",
            "action": "auto_apply",
            "enabled": True,
        },
        {
            "id": str(uuid4()),
            "scope": "speaker",
            "scope_id": spk_id,
            "language": "ar",
            "wrong": "الصلوة",
            "wrong_key": "الصلوه",
            "right_text": "الصلاة",
            "match_mode": "exact",
            "action": "auto_apply",
            "enabled": True,
        },
    ]
    loaded = await load_rules(db, library_id=lib_id, speaker_ids=[spk_id], language="ar")
    assert len(loaded) == 1
    assert loaded[0].scope == "speaker"
    assert loaded[0].right_text == "الصلاة"


@pytest.mark.asyncio
async def test_apply_rules_exact_auto_apply_downgrades_folded_and_preserves_punctuation() -> None:
    db = _FakeDB()
    tid, lib_id = str(uuid4()), str(uuid4())
    r_exact_id, r_folded_auto_id, r_sug_id = str(uuid4()), str(uuid4()), str(uuid4())
    db.segments = [
        {
            "seq": 0,
            "start_sec": 1.0,
            "end_sec": 5.0,
            "text": "قال «البخارى»، عن علي في الصلوة",
            "word_data": None,
        }
    ]
    rules = [
        CorrectionRule(
            r_exact_id, "global", None, "ar", "البخارى", "البخاري", "البخاري", "exact", "auto_apply"
        ),
        # Folded auto_apply must be downgraded to suggest (never rewrite علي -> على).
        CorrectionRule(
            r_folded_auto_id, "global", None, "ar", "على", "علي", "على", "folded", "auto_apply"
        ),
        CorrectionRule(
            r_sug_id, "library", lib_id, "ar", "الصلوة", "الصلوه", "الصلاة", "folded", "suggest"
        ),
    ]
    res = await apply_rules(
        db, tid, library_id=lib_id, language="ar", rules=rules, enqueue_followups=False
    )
    assert res.auto_applied == 1
    assert res.suggested == 2
    assert res.batch_id is not None
    # Leading « and trailing »، preserved; علي NOT rewritten by folded auto_apply!
    assert db.segments[0]["text"] == "قال «البخاري»، عن علي في الصلوة"
    assert len(db.edits) == 1
    assert db.edits[0][-1] == 1  # monotonic batch_seq
    assert len(db.flags) == 2
    assert db.revisions == 1
    assert db.hits[r_exact_id] == 1


@pytest.mark.integration
@pytest.mark.asyncio
async def test_commit_transcript_applies_rules_queues_followups_and_no_double_apply_on_retranscribe(
    db: Database,
) -> None:
    w = await make_show(db, episodes=1, loose=0)
    vid = w.episodes[0]
    lib_id = await db.fetchval("SELECT library_id FROM videos WHERE id = $1", vid)

    rule_id = str(uuid4())
    await db.execute(
        "INSERT INTO correction_rules"
        " (id, scope, scope_id, language, wrong, wrong_key,"
        "  right_text, match_mode, action, enabled)"
        " VALUES ($1, 'library', $2, 'ar', 'البخارى', 'البخاري',"
        "  'البخاري', 'exact', 'auto_apply', true)",
        rule_id,
        lib_id,
    )

    def _result() -> Transcript:
        text = "قال «البخارى»، حديثا"
        words = [
            Word(1.0, 1.5, "قال", 0.9),
            Word(1.5, 2.5, "«البخارى»،", 0.8),
            Word(2.5, 3.2, "حديثا", 0.9),
        ]
        return Transcript(
            sentences=[Sentence(1.0, 3.5, text, -0.2, 0.01, words=words)],
            audio_sec=5.0,
            language="ar",
            model="whisper-test",
            gpu_sec=0.5,
            detected_language="ar",
            backend="mlx-batched",
        )

    settings = WhisperSettings(word_timestamps=True)
    tid1 = await tr._store(db, vid, _result(), settings)

    seg1 = await db.fetchval(
        "SELECT text FROM transcript_segments WHERE transcript_id = $1 AND seq = 0", tid1
    )
    assert seg1 == "قال «البخاري»، حديثا"
    edit1 = await db.fetchrow(
        "SELECT id, batch_id, batch_seq, before, after"
        " FROM transcript_edits WHERE transcript_id = $1",
        tid1,
    )
    assert edit1 is not None
    assert edit1["batch_id"] is not None and int(edit1["batch_seq"]) == 1
    assert edit1["before"] == "البخارى" and edit1["after"] == "البخاري"
    assert int(await db.fetchval("SELECT hits FROM correction_rules WHERE id = $1", rule_id)) == 1

    # Follow-up jobs (subtitle_gen + index with seqs=[0]) were queued just like Go's followUps.
    jobs = await db.fetch(
        "SELECT stage, payload FROM processing_jobs"
        " WHERE subject_id = $1 AND stage IN ('subtitle_gen', 'index')",
        str(vid),
    )
    stages = {r["stage"] for r in jobs}
    assert stages == {"subtitle_gen", "index"}
    idx_job = next(r for r in jobs if r["stage"] == "index")
    assert '"seqs"' in str(idx_job["payload"]) and "0" in str(idx_job["payload"])

    # Re-transcribe the same video: carry_over re-applies the edit (carrying batch_id + batch_seq)
    # and apply_rules skips the already-edited span so hits stays 1 with no duplicate edit.
    tid2 = await tr._store(db, vid, _result(), settings)
    seg2 = await db.fetchval(
        "SELECT text FROM transcript_segments WHERE transcript_id = $1 AND seq = 0", tid2
    )
    assert seg2 == "قال «البخاري»، حديثا"
    edits2 = list(
        await db.fetch(
            "SELECT batch_id, batch_seq, carried_from"
            " FROM transcript_edits WHERE transcript_id = $1",
            tid2,
        )
    )
    assert len(edits2) == 1
    assert str(edits2[0]["carried_from"]) == str(edit1["id"])
    assert str(edits2[0]["batch_id"]) == str(edit1["batch_id"])
    assert int(edits2[0]["batch_seq"]) == 1
    assert int(await db.fetchval("SELECT hits FROM correction_rules WHERE id = $1", rule_id)) == 1


@pytest.mark.asyncio
async def test_load_rules_propagates_db_errors() -> None:
    class _BrokenDB:
        async def fetch(self, sql: str, *args: Any) -> list[Any]:
            raise RuntimeError("permission denied for table correction_rules")

    with pytest.raises(RuntimeError, match="permission denied"):
        await load_rules(_BrokenDB(), library_id=str(uuid4()), language="ar")


@pytest.mark.asyncio
async def test_suggest_flag_offsets_shifted_after_left_auto_apply() -> None:
    db = _FakeDB()
    tid, lib_id = str(uuid4()), str(uuid4())
    r_sug_id, r_auto_id = str(uuid4()), str(uuid4())
    # Suggest rule is listed FIRST (higher scope), auto_apply rule SECOND to the LEFT of the
    # suggested span and changes length from 3 chars ("روى") to 9 chars ("حدثنا به").
    db.segments = [
        {
            "seq": 0,
            "start_sec": 1.0,
            "end_sec": 5.0,
            "text": "روى الامام الصلوة هنا",
            "word_data": None,
        }
    ]
    rules = [
        CorrectionRule(
            r_sug_id,
            "speaker",
            str(uuid4()),
            "ar",
            "الصلوة",
            "الصلوه",
            "الصلاة",
            "folded",
            "suggest",
        ),
        CorrectionRule(
            r_auto_id, "global", None, "ar", "روى", "روي", "حدثنا به", "exact", "auto_apply"
        ),
    ]
    res = await apply_rules(
        db, tid, library_id=lib_id, language="ar", rules=rules, enqueue_followups=False
    )
    assert res.auto_applied == 1
    assert res.suggested == 1
    final_text = db.segments[0]["text"]
    assert final_text == "حدثنا به الامام الصلوة هنا"
    # word_flags args: (id, tid, vid, lib, track, seq, cs, cl, start, end, orig, context, ...)
    flag_args = db.flags[0]
    cs, cl = int(flag_args[6]), int(flag_args[7])
    orig, ctx_text = str(flag_args[10]), str(flag_args[11])
    assert ctx_text == final_text
    assert orig == "الصلوة"
    assert final_text[cs : cs + cl] == "الصلوة"


@pytest.mark.integration
@pytest.mark.asyncio
async def test_retranscribe_skips_undone_auto_rule_and_does_not_recount_suggest_hits(
    db: Database,
) -> None:
    w = await make_show(db, episodes=1, loose=0)
    vid = w.episodes[0]
    lib_id = await db.fetchval("SELECT library_id FROM videos WHERE id = $1", vid)

    auto_id, sug_id = str(uuid4()), str(uuid4())
    await db.execute(
        "INSERT INTO correction_rules"
        " (id, scope, scope_id, language, wrong, wrong_key,"
        "  right_text, match_mode, action, enabled)"
        " VALUES ($1, 'library', $2, 'ar', 'البخارى', 'البخاري',"
        "  'البخاري', 'exact', 'auto_apply', true)",
        auto_id,
        lib_id,
    )
    await db.execute(
        "INSERT INTO correction_rules"
        " (id, scope, scope_id, language, wrong, wrong_key,"
        "  right_text, match_mode, action, enabled)"
        " VALUES ($1, 'library', $2, 'ar', 'الصلوة', 'الصلوه',"
        "  'الصلاة', 'folded', 'suggest', true)",
        sug_id,
        lib_id,
    )

    def _result() -> Transcript:
        return Transcript(
            sentences=[Sentence(1.0, 4.0, "قال البخارى في الصلوة", -0.2, 0.01)],
            audio_sec=5.0,
            language="ar",
            model="whisper-test",
            gpu_sec=0.5,
            detected_language="ar",
            backend="mlx-batched",
        )

    settings = WhisperSettings(word_timestamps=False)
    tid1 = await tr._store(db, vid, _result(), settings)
    assert (
        await db.fetchval(
            "SELECT text FROM transcript_segments WHERE transcript_id = $1 AND seq = 0", tid1
        )
        == "قال البخاري في الصلوة"
    )
    assert int(await db.fetchval("SELECT hits FROM correction_rules WHERE id = $1", auto_id)) == 1
    assert int(await db.fetchval("SELECT hits FROM correction_rules WHERE id = $1", sug_id)) == 1

    # Reviewer undoes the auto-applied edit on tid1.
    await db.execute(
        "UPDATE transcript_edits SET undone_at = CURRENT_TIMESTAMP WHERE transcript_id = $1", tid1
    )
    await db.execute(
        "UPDATE transcript_segments SET text = 'قال البخارى في الصلوة'"
        " WHERE transcript_id = $1 AND seq = 0",
        tid1,
    )

    # Re-transcribe: auto_apply must NOT re-apply the undone edit, and suggest hits stay 1.
    tid2 = await tr._store(db, vid, _result(), settings)
    assert (
        await db.fetchval(
            "SELECT text FROM transcript_segments WHERE transcript_id = $1 AND seq = 0", tid2
        )
        == "قال البخارى في الصلوة"
    )
    assert int(await db.fetchval("SELECT hits FROM correction_rules WHERE id = $1", auto_id)) == 1
    assert int(await db.fetchval("SELECT hits FROM correction_rules WHERE id = $1", sug_id)) == 1


@pytest.mark.integration
@pytest.mark.asyncio
async def test_rules_failure_isolated_by_savepoint_does_not_abort_commit(
    db: Database, monkeypatch: pytest.MonkeyPatch
) -> None:
    w = await make_show(db, episodes=1, loose=0)
    vid = w.episodes[0]

    async def boom(*_a: Any, **_kw: Any) -> Any:
        # Execute invalid SQL inside the savepoint on Postgres so asyncpg aborts the
        # subtransaction unless the savepoint catches and rolls it back cleanly.
        await db.fetch("SELECT * FROM nonexistent_table_for_rules_savepoint_test")
        return None

    monkeypatch.setattr("maktaba_pipeline.transcript.rules.apply_rules", boom)

    result = Transcript(
        sentences=[Sentence(1.0, 3.0, "قال البخارى حديثا", -0.2, 0.01)],
        audio_sec=4.0,
        language="ar",
        model="whisper-test",
        gpu_sec=0.3,
        detected_language="ar",
        backend="mlx-batched",
    )
    tid = await tr._store(db, vid, result, WhisperSettings(word_timestamps=False))
    active = await db.fetchval("SELECT is_active FROM transcripts WHERE id = $1", tid)
    assert bool(active) is True


@pytest.mark.integration
@pytest.mark.asyncio
async def test_rules_midway_failure_rolls_back_partial_writes(
    db: Database, monkeypatch: pytest.MonkeyPatch
) -> None:
    """A rules failure after partial writes must roll back edits, flags, segment text,
    and rule hit counts via SAVEPOINT on both SQLite and Postgres without aborting the
    surrounding transcript commit."""
    w = await make_show(db, episodes=1, loose=0)
    vid = w.episodes[0]
    lib_id = await db.fetchval("SELECT library_id FROM videos WHERE id = $1", vid)

    auto_id, sug_id = str(uuid4()), str(uuid4())
    await db.execute(
        "INSERT INTO correction_rules"
        " (id, scope, scope_id, language, wrong, wrong_key,"
        "  right_text, match_mode, action, enabled)"
        " VALUES ($1, 'library', $2, 'ar', 'البخارى', 'البخاري',"
        "  'البخاري', 'exact', 'auto_apply', true)",
        auto_id,
        lib_id,
    )
    await db.execute(
        "INSERT INTO correction_rules"
        " (id, scope, scope_id, language, wrong, wrong_key,"
        "  right_text, match_mode, action, enabled)"
        " VALUES ($1, 'library', $2, 'ar', 'الصلوة', 'الصلوه',"
        "  'الصلاة', 'folded', 'suggest', true)",
        sug_id,
        lib_id,
    )

    real_apply = apply_rules

    async def partial_then_fail(*args: Any, **kwargs: Any) -> Any:
        res = await real_apply(*args, **kwargs)
        assert res.auto_applied == 1 and res.suggested == 1
        raise RuntimeError("simulated rules failure after partial writes")

    monkeypatch.setattr("maktaba_pipeline.transcript.rules.apply_rules", partial_then_fail)

    result = Transcript(
        sentences=[Sentence(1.0, 4.0, "قال البخارى في الصلوة", -0.2, 0.01)],
        audio_sec=5.0,
        language="ar",
        model="whisper-test",
        gpu_sec=0.5,
        detected_language="ar",
        backend="mlx-batched",
    )
    tid = await tr._store(db, vid, result, WhisperSettings(word_timestamps=False))
    assert bool(await db.fetchval("SELECT is_active FROM transcripts WHERE id = $1", tid)) is True
    assert (
        await db.fetchval(
            "SELECT text FROM transcript_segments WHERE transcript_id = $1 AND seq = 0", tid
        )
        == "قال البخارى في الصلوة"
    )
    assert (
        int(
            await db.fetchval("SELECT COUNT(*) FROM transcript_edits WHERE transcript_id = $1", tid)
        )
        == 0
    )
    assert (
        int(await db.fetchval("SELECT COUNT(*) FROM word_flags WHERE transcript_id = $1", tid)) == 0
    )
    assert int(await db.fetchval("SELECT hits FROM correction_rules WHERE id = $1", auto_id)) == 0
    assert int(await db.fetchval("SELECT hits FROM correction_rules WHERE id = $1", sug_id)) == 0


@pytest.mark.asyncio
async def test_sqlite_nested_transaction_uses_real_savepoint() -> None:
    db = await Database.connect("sqlite:///:memory:")
    try:
        await db.execute("CREATE TABLE t (id INTEGER PRIMARY KEY, val TEXT)")
        async with db.transaction():
            await db.execute("INSERT INTO t (id, val) VALUES ($1, $2)", 1, "outer")
            with pytest.raises(RuntimeError, match="inner boom"):
                async with db.transaction():
                    await db.execute("INSERT INTO t (id, val) VALUES ($1, $2)", 2, "inner")
                    async with db.transaction():
                        await db.execute("INSERT INTO t (id, val) VALUES ($1, $2)", 3, "deep")
                    raise RuntimeError("inner boom")
            async with db.transaction():
                await db.execute("INSERT INTO t (id, val) VALUES ($1, $2)", 4, "kept")
        rows = await db.fetch("SELECT id, val FROM t ORDER BY id")
        assert [(int(r["id"]), str(r["val"])) for r in rows] == [(1, "outer"), (4, "kept")]
    finally:
        await db.close()


@pytest.mark.integration
@pytest.mark.asyncio
async def test_apply_correction_rules_under_real_plugin_role(
    db: Database, monkeypatch: pytest.MonkeyPatch
) -> None:
    if db.dialect != "postgres" or not os.environ.get("MAKTABA_TEST_PG_URL"):
        pytest.skip("Postgres role test requires MAKTABA_TEST_PG_URL")
    has_role = await db.fetchval(
        "SELECT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'maktaba_fp_transcription')"
    )
    if not has_role:
        pytest.skip("maktaba_fp_transcription role not present")

    w = await make_show(db, episodes=1, loose=0)
    vid = w.episodes[0]
    lib_id = await db.fetchval("SELECT library_id FROM videos WHERE id = $1", vid)
    rule_id = str(uuid4())
    await db.execute(
        "INSERT INTO correction_rules"
        " (id, scope, scope_id, language, wrong, wrong_key,"
        "  right_text, match_mode, action, enabled)"
        " VALUES ($1, 'library', $2, 'ar', 'البخارى', 'البخاري',"
        "  'البخاري', 'exact', 'auto_apply', true)",
        rule_id,
        lib_id,
    )

    result = Transcript(
        sentences=[Sentence(1.0, 3.5, "قال البخارى حديثا", -0.2, 0.01)],
        audio_sec=5.0,
        language="ar",
        model="whisper-test",
        gpu_sec=0.5,
        detected_language="ar",
        backend="mlx-batched",
    )
    tid = str(uuid4())
    seg_rows, _ = tr.segment_rows(result.sentences)
    # In the plugin runner, downstream graph edges schedule follow-ups (engine_relay is set).
    monkeypatch.setattr(db, "engine_relay", object(), raising=False)

    async with db.transaction():
        await db.execute("SET LOCAL ROLE maktaba_fp_transcription")
        track_id = await tr._first_audio_track(db, vid)
        await db.execute(
            "INSERT INTO transcripts (id, video_id, audio_track_id, language, backend, model,"
            " word_level, diarized, is_active)"
            " VALUES ($1, $2, $3, 'ar', 'test', 'm', false, false, true)",
            tid,
            vid,
            track_id,
        )
        await tr.insert_segments(db, tid, seg_rows)
        await tr.apply_correction_rules(db, vid, tid, "ar")
        # Verify least-privilege: INSERT and DELETE on correction_rules are refused.
        with pytest.raises(Exception, match="permission denied"):
            async with db.transaction():
                await db.execute(
                    "INSERT INTO correction_rules"
                    " (id, scope, language, wrong, wrong_key, right_text, match_mode, action)"
                    " VALUES ($1, 'global', 'ar', 'x', 'x', 'y', 'exact', 'suggest')",
                    str(uuid4()),
                )
        with pytest.raises(Exception, match="permission denied"):
            async with db.transaction():
                await db.execute("DELETE FROM correction_rules WHERE id = $1", rule_id)

    assert (
        await db.fetchval(
            "SELECT text FROM transcript_segments WHERE transcript_id = $1 AND seq = 0", tid
        )
        == "قال البخاري حديثا"
    )
    assert int(await db.fetchval("SELECT hits FROM correction_rules WHERE id = $1", rule_id)) == 1
