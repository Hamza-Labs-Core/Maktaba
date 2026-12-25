"""Tests for stratified held-out eval sampler (Epic 61, story 61.04)."""

from __future__ import annotations

import json
import sqlite3
from pathlib import Path
from uuid import uuid4

import pytest

from maktaba_pipeline.ml.db import connect_ml_db
from maktaba_pipeline.ml.eval_sample import (
    CandidateSegment,
    SampleConfig,
    persist_eval_set,
    sample_from_db,
    sample_stratified,
)

_REPO_ROOT = Path(__file__).resolve().parents[3]
_MIGRATION_0242_SQLITE = _REPO_ROOT / "shared/db/migrations/0242_ml_training.sqlite.sql"


def _apply_goose_up_sqlite(conn: sqlite3.Connection, sql_path: Path) -> None:
    text = sql_path.read_text(encoding="utf-8")
    up_section = text.split("-- +goose Down", 1)[0]
    for block in up_section.split("-- +goose StatementBegin")[1:]:
        stmt = block.split("-- +goose StatementEnd", 1)[0].strip()
        if stmt:
            conn.executescript(stmt)


def _init_sample_sqlite(db_path: Path) -> None:
    conn = sqlite3.connect(db_path)
    conn.executescript(
        """
        CREATE TABLE libraries (
            id TEXT PRIMARY KEY,
            name TEXT NOT NULL UNIQUE
        );
        CREATE TABLE videos (
            id TEXT PRIMARY KEY,
            library_id TEXT NOT NULL,
            duration_sec REAL,
            metadata TEXT NOT NULL DEFAULT '{}',
            deleted_at TEXT
        );
        CREATE TABLE transcripts (
            id TEXT PRIMARY KEY,
            video_id TEXT NOT NULL,
            language TEXT NOT NULL DEFAULT 'ar',
            is_active INTEGER NOT NULL DEFAULT 1
        );
        CREATE TABLE transcript_segments (
            id INTEGER PRIMARY KEY AUTOINCREMENT,
            transcript_id TEXT NOT NULL,
            seq INTEGER NOT NULL,
            start_sec REAL NOT NULL,
            end_sec REAL NOT NULL,
            text TEXT NOT NULL,
            metadata TEXT NOT NULL DEFAULT '{}'
        );
        CREATE TABLE speakers (
            id TEXT PRIMARY KEY,
            video_id TEXT,
            library_id TEXT,
            name TEXT NOT NULL,
            voiceprint BLOB
        );
        CREATE TABLE segment_speakers (
            segment_id INTEGER NOT NULL,
            speaker_id TEXT NOT NULL,
            confidence REAL,
            PRIMARY KEY (segment_id, speaker_id)
        );
        """
    )
    _apply_goose_up_sqlite(conn, _MIGRATION_0242_SQLITE)
    conn.commit()
    conn.close()


def _make_candidates() -> list[CandidateSegment]:
    out: list[CandidateSegment] = []
    # Dominant voiceprint speaker: 20 videos x 10 segments x 10s = 2000s
    for v in range(20):
        for s in range(10):
            out.append(
                CandidateSegment(
                    video_id=f"dom-v{v}",
                    transcript_id=f"dom-t{v}",
                    segment_seq=s,
                    start_sec=s * 10.0,
                    end_sec=(s + 1) * 10.0,
                    library_id="lib-1",
                    speaker_id=f"per-video-dom-{v}",
                    voiceprint_speaker_id="vp-dom",
                    text="قال الشيخ رحمه الله",
                )
            )
    # 4 smaller cross-video strata (2 voiceprint, 1 channel, 1 library fallback)
    for k in range(4):
        for v in range(5):
            for s in range(6):
                out.append(
                    CandidateSegment(
                        video_id=f"s{k}-v{v}",
                        transcript_id=f"s{k}-t{v}",
                        segment_seq=s,
                        start_sec=s * 10.0,
                        end_sec=(s + 1) * 10.0,
                        library_id=f"lib-{k + 2}",
                        speaker_id=f"per-video-{k}-{v}",
                        voiceprint_speaker_id=f"vp-{k}" if k < 2 else None,
                        channel_id=f"ch-{k}" if k == 2 else None,
                        text="الحمد لله رب العالمين",
                    )
                )
    # Ineligible segments (too short, too long, high no_speech, empty)
    out.append(CandidateSegment("bad1", "bt1", 0, 0.0, 1.0, "lib-1", "قصير"))
    out.append(CandidateSegment("bad2", "bt2", 0, 0.0, 40.0, "lib-1", "طويل جدا"))
    out.append(CandidateSegment("bad3", "bt3", 0, 0.0, 10.0, "lib-1", "صمت", no_speech_prob=0.9))
    out.append(CandidateSegment("bad4", "bt4", 0, 0.0, 10.0, "lib-1", "   "))
    return out


def test_sample_stratified_deterministic_balanced_and_cross_video_holdout() -> None:
    cands = _make_candidates()
    cfg = SampleConfig(target_hours=0.2, max_per_stratum_share=0.25, seed=7, speaker_disjoint=True)
    a = sample_stratified(cands, cfg)
    b = sample_stratified(list(reversed(cands)), cfg)
    assert a.items == b.items
    assert len(a.items) > 0
    assert not any(v.startswith("bad") for v in a.video_ids)
    assert len(a.per_stratum_sec) == 5
    assert a.per_stratum_sec["voiceprint:vp-dom"] <= a.total_sec * 0.45
    # Only cross-video voiceprint speakers belong in speaker_ids (never per-video IDs).
    assert set(a.speaker_ids) == {"vp-dom", "vp-0", "vp-1"}
    assert not any(s.startswith("per-video-") for s in a.speaker_ids)
    # All cross-video holdout units (voiceprint, channel, library) are recorded.
    assert set(a.holdout_units) == {
        "voiceprint:vp-dom",
        "voiceprint:vp-0",
        "voiceprint:vp-1",
        "channel:ch-2",
        "library:lib-5",
    }


def test_sample_stratified_stable_when_stratum_added() -> None:
    """Adding an earlier stratum must not perturb selection order in existing strata."""
    base: list[CandidateSegment] = []
    # Dominant stratum capped by max_per_stratum_share plus 11 smaller strata so
    # len(strata) * max_per_stratum_share > 1.0 and the dominant stratum's quota stays constant.
    for v in range(40):
        for s in range(6):
            base.append(
                CandidateSegment(
                    video_id=f"dom-v{v}",
                    transcript_id=f"dom-t{v}",
                    segment_seq=s,
                    start_sec=s * 10.0,
                    end_sec=(s + 1) * 10.0,
                    library_id="mmm-dom",
                    text="إنما الأعمال بالنيات",
                )
            )
    for st_idx in range(11):
        for v in range(8):
            for s in range(6):
                base.append(
                    CandidateSegment(
                        video_id=f"m{st_idx}-v{v}",
                        transcript_id=f"m{st_idx}-t{v}",
                        segment_seq=s,
                        start_sec=s * 10.0,
                        end_sec=(s + 1) * 10.0,
                        library_id=f"mmm-{st_idx:02d}",
                        text="إنما الأعمال بالنيات",
                    )
                )

    cfg = SampleConfig(target_hours=0.5, max_per_stratum_share=0.10, seed=99)
    before = sample_stratified(base, cfg)

    extra = [
        CandidateSegment(
            video_id=f"aaa-v{v}",
            transcript_id=f"aaa-t{v}",
            segment_seq=s,
            start_sec=s * 10.0,
            end_sec=(s + 1) * 10.0,
            library_id="aaa-new",
            text="سبحان الله وبحمده",
        )
        for v in range(8)
        for s in range(6)
    ]
    after = sample_stratified(base + extra, cfg)

    # Capped dominant stratum keeps identical quota and therefore identical selected items.
    dom_before = [
        (s.video_id, s.segment_seq) for s in before.items if s.stratum == "library:mmm-dom"
    ]
    dom_after = [(s.video_id, s.segment_seq) for s in after.items if s.stratum == "library:mmm-dom"]
    assert dom_before == dom_after and len(dom_before) > 0

    # Even for strata whose quota shrank slightly, every chosen item is a strict subset
    # (stable prefix under per-stratum/video seeded order, never a reshuffle).
    for st in {s.stratum for s in base}:
        before_set = {(s.video_id, s.segment_seq) for s in before.items if s.stratum == st}
        after_set = {(s.video_id, s.segment_seq) for s in after.items if s.stratum == st}
        assert after_set <= before_set


@pytest.mark.asyncio
async def test_sample_from_db_two_pass_filters_no_speech_and_is_deterministic(
    tmp_path: Path,
) -> None:
    db_path = tmp_path / "sample.sqlite"
    _init_sample_sqlite(db_path)

    conn = sqlite3.connect(db_path)
    lib1, lib2 = str(uuid4()), str(uuid4())
    vp_spk = str(uuid4())
    pv_spk_a, pv_spk_b = str(uuid4()), str(uuid4())
    conn.execute("INSERT INTO libraries (id, name) VALUES (?, ?), (?, ?)", (lib1, "L1", lib2, "L2"))
    # Voiceprint-backed cross-video speaker vs two per-video speakers
    conn.execute(
        "INSERT INTO speakers (id, video_id, library_id, name, voiceprint)"
        " VALUES (?, NULL, ?, ?, ?)",
        (vp_spk, lib1, "Sheikh VP", b"\x00\x00\x80\x3f"),
    )

    for idx in range(6):
        vid = str(uuid4())
        tid = str(uuid4())
        lib = lib1 if idx < 3 else lib2
        meta = json.dumps({"channel_id": "ch-lib2"}) if idx >= 3 else "{}"
        conn.execute(
            "INSERT INTO videos (id, library_id, duration_sec, metadata) VALUES (?, ?, ?, ?)",
            (vid, lib, 120.0, meta),
        )
        conn.execute(
            "INSERT INTO transcripts (id, video_id, language, is_active) VALUES (?, ?, 'ar', 1)",
            (tid, vid),
        )
        if idx == 3:
            # Per-video speakers only on video 3 to verify deterministic tie-breaking
            conn.execute(
                "INSERT INTO speakers (id, video_id, name) VALUES (?, ?, ?), (?, ?, ?)",
                (pv_spk_a, vid, "Local A", pv_spk_b, vid, "Local B"),
            )
        for seq in range(5):
            # seq == 4 has high no_speech in metadata and must be filtered out on DB path
            seg_meta = json.dumps({"no_speech": 0.92 if seq == 4 else 0.05})
            cur = conn.execute(
                "INSERT INTO transcript_segments"
                " (transcript_id, seq, start_sec, end_sec, text, metadata)"
                " VALUES (?, ?, ?, ?, ?, ?)",
                (tid, seq, seq * 10.0, (seq + 1) * 10.0, f"نص عربي رقم {seq}", seg_meta),
            )
            seg_id = cur.lastrowid
            if idx < 3:
                conn.execute(
                    "INSERT INTO segment_speakers (segment_id, speaker_id, confidence)"
                    " VALUES (?, ?, ?)",
                    (seg_id, vp_spk, 0.95),
                )
            elif idx == 3:
                # Two speakers with different confidence -> higher confidence wins deterministically
                conn.execute(
                    "INSERT INTO segment_speakers (segment_id, speaker_id, confidence)"
                    " VALUES (?, ?, ?), (?, ?, ?)",
                    (seg_id, pv_spk_a, 0.4, seg_id, pv_spk_b, 0.9),
                )
    conn.commit()
    conn.close()

    ro_db = await connect_ml_db(f"sqlite:///{db_path}", read_only=True)
    try:
        # Read-only connection must refuse writes
        with pytest.raises(sqlite3.OperationalError):
            await ro_db.execute(
                "INSERT INTO libraries (id, name) VALUES ($1, $2)", str(uuid4()), "X"
            )

        cfg = SampleConfig(
            target_hours=0.05,
            max_no_speech=0.5,
            max_per_stratum_share=0.6,
            seed=11,
            speaker_disjoint=True,
        )
        first = await sample_from_db(ro_db, cfg, batch_size=2)
        second = await sample_from_db(ro_db, cfg, batch_size=2)
        assert first.items == second.items
        assert len(first.items) > 0
        # seq == 4 had no_speech=0.92 and must never appear
        assert all(it.segment_seq != 4 for it in first.items)
        # Voiceprint speaker is in speaker_ids; per-video speakers are not
        assert vp_spk in first.speaker_ids
        assert pv_spk_a not in first.speaker_ids
        assert pv_spk_b not in first.speaker_ids
        assert f"voiceprint:{vp_spk}" in first.holdout_units
        assert "channel:ch-lib2" in first.holdout_units
        # Multi-speaker segment picked pv_spk_b (confidence 0.9 > 0.4)
        for it in first.items:
            if it.speaker_id in {pv_spk_a, pv_spk_b}:
                assert it.speaker_id == pv_spk_b
    finally:
        await ro_db.close()

    # Now persist against the REAL 0242 schema in a single transaction via executemany
    rw_db = await connect_ml_db(f"sqlite:///{db_path}", read_only=False)
    try:
        set_id = await persist_eval_set(rw_db, "ar-eval-real-0242", first)
        row = await rw_db.fetchrow(
            "SELECT name, kind, language, status, video_ids, speaker_ids"
            " FROM eval_sets WHERE id = $1",
            set_id,
        )
        assert row is not None
        assert row["name"] == "ar-eval-real-0242"
        assert row["kind"] == "asr"
        assert json.loads(row["speaker_ids"]) == list(first.speaker_ids)
        cnt = await rw_db.fetchval("SELECT COUNT(*) FROM eval_items WHERE eval_set_id = $1", set_id)
        assert int(cnt) == len(first.items)
    finally:
        await rw_db.close()


@pytest.mark.asyncio
async def test_sample_from_db_bounds_voiceprint_query_to_pass2_batch(
    tmp_path: Path, monkeypatch: pytest.MonkeyPatch
) -> None:
    """Voiceprint speaker lookup must only query chosen pass-2 transcript batches,
    never GROUP BY across the whole database."""
    from maktaba_pipeline.ml import eval_sample

    db_path = tmp_path / "bounded_vp.sqlite"
    _init_sample_sqlite(db_path)

    conn = sqlite3.connect(db_path)
    lib1 = str(uuid4())
    vp_spk = str(uuid4())
    conn.execute("INSERT INTO libraries (id, name) VALUES (?, ?)", (lib1, "L1"))
    conn.execute(
        "INSERT INTO speakers (id, video_id, library_id, name, voiceprint)"
        " VALUES (?, NULL, ?, ?, ?)",
        (vp_spk, lib1, "Sheikh VP", b"\x00\x00\x80\x3f"),
    )
    for idx in range(10):
        vid, tid = str(uuid4()), str(uuid4())
        conn.execute(
            "INSERT INTO videos (id, library_id, duration_sec, metadata)"
            " VALUES (?, ?, 120.0, '{}')",
            (vid, lib1),
        )
        conn.execute(
            "INSERT INTO transcripts (id, video_id, language, is_active) VALUES (?, ?, 'ar', 1)",
            (tid, vid),
        )
        for seq in range(4):
            cur = conn.execute(
                "INSERT INTO transcript_segments"
                " (transcript_id, seq, start_sec, end_sec, text, metadata)"
                " VALUES (?, ?, ?, ?, ?, '{}')",
                (tid, seq, seq * 10.0, (seq + 1) * 10.0, f"نص {idx}-{seq}"),
            )
            conn.execute(
                "INSERT INTO segment_speakers (segment_id, speaker_id, confidence)"
                " VALUES (?, ?, 0.9)",
                (cur.lastrowid, vp_spk),
            )
    conn.commit()
    conn.close()

    seen_batches: list[list[str]] = []
    orig_loader = eval_sample._load_voiceprint_speakers_by_transcript

    async def spy_loader(db: object, transcript_ids: list[str]) -> dict[str, str]:
        seen_batches.append(list(transcript_ids))
        return await orig_loader(db, transcript_ids)

    monkeypatch.setattr(eval_sample, "_load_voiceprint_speakers_by_transcript", spy_loader)

    ro_db = await connect_ml_db(f"sqlite:///{db_path}", read_only=True)
    try:
        cfg = SampleConfig(target_hours=0.01, seed=3, speaker_disjoint=True)
        res = await sample_from_db(ro_db, cfg, batch_size=2)
        assert len(res.items) > 0
        assert vp_spk in res.speaker_ids
        # Every voiceprint lookup was bounded by batch_size=2 and stopped far below all 10 videos
        assert seen_batches
        assert all(len(b) <= 2 for b in seen_batches)
        assert sum(len(b) for b in seen_batches) < 10
    finally:
        await ro_db.close()
