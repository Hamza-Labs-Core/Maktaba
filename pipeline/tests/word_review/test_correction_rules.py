"""Unit tests for scoped learned correction rules (Epic 61, story 61.03)."""

from __future__ import annotations

from typing import Any
from uuid import uuid4

import pytest

from maktaba_pipeline.transcript.rules import (
    CorrectionRule,
    apply_rules,
    find_rule_spans,
    load_rules,
)


class _FakeDB:
    dialect = "sqlite"

    def __init__(self) -> None:
        self.rules: list[dict[str, Any]] = []
        self.segments: list[dict[str, Any]] = []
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


def test_find_rule_spans_exact_and_folded() -> None:
    text = "روى الامام البُخاري عن البخارى"
    exact = CorrectionRule("r1", "global", None, "ar", "البُخاري", "البخاري", "البخاري", "exact")
    folded = CorrectionRule("r2", "global", None, "ar", "البخاري", "البخاري", "البخاري", "folded")
    assert len(find_rule_spans(text, exact)) == 1
    assert len(find_rule_spans(text, folded)) == 2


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
            "match_mode": "folded",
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
            "match_mode": "folded",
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
            "match_mode": "folded",
            "action": "auto_apply",
            "enabled": True,
        },
    ]
    loaded = await load_rules(db, library_id=lib_id, speaker_ids=[spk_id], language="ar")
    assert len(loaded) == 1
    assert loaded[0].scope == "speaker"
    assert loaded[0].right_text == "الصلاة"


@pytest.mark.asyncio
async def test_apply_rules_auto_apply_and_suggest() -> None:
    db = _FakeDB()
    tid, lib_id = str(uuid4()), str(uuid4())
    r_auto_id, r_sug_id = str(uuid4()), str(uuid4())
    db.segments = [
        {
            "seq": 0,
            "start_sec": 1.0,
            "end_sec": 5.0,
            "text": "قال البخارى في الصلوة",
            "word_data": None,
        }
    ]
    rules = [
        CorrectionRule(
            r_auto_id, "global", None, "ar", "البخارى", "البخاري", "البخاري", "folded", "auto_apply"
        ),
        CorrectionRule(
            r_sug_id, "library", lib_id, "ar", "الصلوة", "الصلوه", "الصلاة", "folded", "suggest"
        ),
    ]
    res = await apply_rules(db, tid, library_id=lib_id, language="ar", rules=rules)
    assert res.auto_applied == 1
    assert res.suggested == 1
    assert res.batch_id is not None
    assert db.segments[0]["text"] == "قال البخاري في الصلوة"
    assert len(db.edits) == 1
    assert len(db.flags) == 1
    assert db.revisions == 1
    assert db.hits[r_auto_id] == 1
    assert db.hits[r_sug_id] == 1
