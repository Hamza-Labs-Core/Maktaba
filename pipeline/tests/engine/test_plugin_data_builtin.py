"""``plugin_data_delete``'s built-in categories (Epic 62, story 62.06; README §6.4): what
the core keeps for every plugin, third-party ones included, counted exactly and deleted as
the worker, whether the plugin is installed or removed.

Stored data by kind and key, suggestions open or decided, the records of undone and changed
writes (never a revertible one's), health but a live job's token, the declared settings
sections and nothing else, grants only once removed, and the files no live row uses.
"""

from __future__ import annotations

import uuid
from datetime import UTC, datetime, timedelta
from pathlib import Path
from typing import Any

import pytest

from maktaba_pipeline.engine.sql import dumps, is_pg, loads, to_ts
from maktaba_pipeline.engine.stages import plugin_data_builtin as builtin
from maktaba_pipeline.engine.stages import plugin_data_delete as pdd
from maktaba_pipeline.plugins.firstparty import FirstParty
from maktaba_pipeline.runtime import Database
from tests.engine.factory import make_library, make_video

THIRD = "dev.example.tagger"
FIRST = "tv.maktaba.builtintest"
USER = "2b8f8a52-61a4-4d0a-9d8a-9a3f4bd2d001"
ROOT = Path(__file__).resolve().parents[3]


def _first() -> FirstParty:
    return FirstParty(
        id=FIRST,
        folder="builtintest",
        version="1.0.0",
        digest="d",
        manifest={
            "id": FIRST,
            "trusted": {"component": "review.words", "settings": ["word_review"], "data": []},
        },
        strings={},
    )


@pytest.fixture(autouse=True)
def _bundle(monkeypatch: pytest.MonkeyPatch, tmp_path: Path) -> None:
    monkeypatch.setattr(pdd, "_plugin", {FIRST: _first()}.get)
    monkeypatch.setenv("MAKTABA_DATA_DIR", str(tmp_path / "data"))


async def request(db: Database, plugin: str, items: list[dict[str, Any]]) -> str:
    did = str(uuid.uuid4())
    await db.execute(
        "INSERT INTO plugin_data_deletions (id, plugin_id, items, state, requested_by,"
        " requested_at) VALUES ($1, $2, $3, 'counting', $4, $5)",
        did,
        plugin,
        dumps(items),
        USER,
        to_ts(db, datetime.now(UTC)),
    )
    return did


async def deletion(db: Database, did: str) -> dict[str, Any]:
    row = await db.fetchrow("SELECT * FROM plugin_data_deletions WHERE id = $1", did)
    assert row is not None
    out = {k: row[k] for k in row.keys()}  # noqa: SIM118 - a sqlite3.Row iterates values
    for k in ("items", "counted", "deleted", "cursor"):
        out[k] = loads(out[k])
    return out


async def run(db: Database, plugin: str, items: list[dict[str, Any]]) -> dict[str, Any]:
    """A preview counted, confirmed and run: the finished row."""
    did = await request(db, plugin, items)
    await pdd.drain(db)
    d = await deletion(db, did)
    assert d["state"] == "previewed", d
    await db.execute("UPDATE plugin_data_deletions SET state = 'queued' WHERE id = $1", did)
    await pdd.drain(db)
    return await deletion(db, did)


async def n(db: Database, sql: str, *args: Any) -> int:
    return int(await db.fetchval(sql, *args) or 0)


async def stored(db: Database, plugin: str, kind: str, subject: str, key: str) -> None:
    await db.execute(
        "INSERT INTO plugin_data (plugin_id, subject_kind, subject_id, key, value, bytes)"
        " VALUES ($1, $2, $3, $4, $5, 2)",
        plugin,
        kind,
        subject,
        key,
        "1",
    )


# ---- stored data, suggestions --------------------------------------------------------------


@pytest.mark.asyncio
async def test_stored_data_by_kind_and_key(db: Database) -> None:
    for i in range(30):
        await stored(db, THIRD, "video", f"v{i}", "tags")
        await stored(db, THIRD, "video", f"v{i}", "score")
    for i in range(5):
        await stored(db, THIRD, "library", f"l{i}", "tags")
    await stored(db, "dev.example.other", "video", "v1", "tags")

    d = await run(db, THIRD, [{"category": "stored_data", "group": "key:video:tags"}])
    assert d["counted"] == {"stored_data:key:video:tags": {"plugin_data": 30}}
    assert d["state"] == "done" and d["deleted"] == d["counted"]
    assert await n(db, "SELECT count(*) FROM plugin_data WHERE plugin_id = $1", THIRD) == 35

    d = await run(db, THIRD, [{"category": "stored_data", "group": "kind:library"}])
    assert d["deleted"] == {"stored_data:kind:library": {"plugin_data": 5}}
    d = await run(db, THIRD, [{"category": "stored_data", "group": None}])
    assert d["deleted"] == {"stored_data": {"plugin_data": 30}}
    assert await n(db, "SELECT count(*) FROM plugin_data WHERE plugin_id = $1", THIRD) == 0
    # another plugin's rows are its own
    assert await n(db, "SELECT count(*) FROM plugin_data") == 1


@pytest.mark.asyncio
async def test_stored_data_goes_in_batches(db: Database, monkeypatch: pytest.MonkeyPatch) -> None:
    monkeypatch.setattr(builtin, "BATCH", 7)
    for i in range(30):
        await stored(db, THIRD, "video", f"v{i}", "k")
    d = await run(db, THIRD, [{"category": "stored_data"}])
    assert d["deleted"] == {"stored_data": {"plugin_data": 30}}
    assert d["cursor"] is None and d["finished_at"] is not None


@pytest.mark.asyncio
async def test_open_suggestions_alone(db: Database) -> None:
    for status in ("open", "open", "accepted", "declined"):
        await db.execute(
            "INSERT INTO plugin_suggestions (plugin_id, version, subject_kind, subject_id, field,"
            " value, status) VALUES ($1, '1.0.0', 'video', 'v', 'title', 'x', $2)",
            THIRD,
            status,
        )
    d = await run(db, THIRD, [{"category": "suggestions", "group": "open"}])
    assert d["deleted"] == {"suggestions:open": {"plugin_suggestions": 2}}
    left = await db.fetch(
        "SELECT status FROM plugin_suggestions WHERE plugin_id = $1 ORDER BY status", THIRD
    )
    assert [r[0] for r in left] == ["accepted", "declined"]


# ---- writes ----------------------------------------------------------------------------------


@pytest.mark.asyncio
async def test_only_undone_and_changed_records_go(db: Database) -> None:
    """40 writes of the description, 7 changed since by a person, 2 undone: the changed and
    undone records go, the 31 revertible ones stay (Postgres classifies; SQLite counts
    every write not undone as changed, as the API does)."""
    lib = await make_library(db)
    vids = [await make_video(db, lib) for _ in range(40)]
    for i, v in enumerate(vids):
        await db.execute(
            "UPDATE videos SET description = $2 WHERE id = $1", str(v), f"from the plugin {i}"
        )
        await db.execute(
            "INSERT INTO plugin_writes (plugin_id, version, target, subject_id, field, before,"
            " after, reverted_at) VALUES ($1, '1.0.0', 'videos', $2, 'description', $3, $4, $5)",
            THIRD,
            str(v),
            dumps("mine"),
            dumps(f"from the plugin {i}"),
            to_ts(db, datetime.now(UTC)) if i >= 38 else None,
        )
    for v in vids[:7]:
        await db.execute("UPDATE videos SET description = 'a person' WHERE id = $1", str(v))
    d = await run(db, THIRD, [{"category": "writes", "group": None}])
    if is_pg(db):
        assert d["deleted"] == {"writes": {"plugin_writes": 9}}
        assert await n(db, "SELECT count(*) FROM plugin_writes WHERE plugin_id = $1", THIRD) == 31
    else:
        assert d["deleted"] == {"writes": {"plugin_writes": 40}}


@pytest.mark.asyncio
async def test_writes_by_group(db: Database) -> None:
    lib = await make_library(db)
    v = await make_video(db, lib)
    for undone in (True, False):
        await db.execute(
            "INSERT INTO plugin_writes (plugin_id, version, target, subject_id, field, before,"
            " after, reverted_at) VALUES ($1, '1.0.0', 'video_tags', $2, 'gone', NULL, NULL, $3)",
            THIRD,
            str(v),
            to_ts(db, datetime.now(UTC)) if undone else None,
        )
    d = await run(db, THIRD, [{"category": "writes", "group": "undone"}])
    assert d["deleted"] == {"writes:undone": {"plugin_writes": 1}}
    # the tag is not on the video: the other write was changed since
    d = await run(db, THIRD, [{"category": "writes", "group": "changed"}])
    assert d["deleted"] == {"writes:changed": {"plugin_writes": 1}}


def test_the_revertible_test_is_the_shared_one() -> None:
    copy = ROOT / "pipeline/src/maktaba_pipeline/plugins/data/write_revertible.sql"
    shared = ROOT / "shared/plugins/write_revertible.sql"
    assert copy.read_text() == shared.read_text()
    assert "video_tags" in builtin.revertible_sql() and "--" not in builtin.revertible_sql()


# ---- health, grants, settings ----------------------------------------------------------------


@pytest.mark.asyncio
async def test_health_keeps_a_live_jobs_token(db: Database) -> None:
    now = datetime.now(UTC)
    for iid, ended, exp in (
        ("i-ended", now, now + timedelta(hours=1)),
        ("i-expired", None, now - timedelta(hours=1)),
        ("i-live", None, now + timedelta(hours=1)),
    ):
        await db.execute(
            "INSERT INTO plugin_invocations (id, token_hash, plugin_id, version, job_id, stage,"
            " subject_kind, subject_id, grant_generation, exp, ended_at) VALUES ($1, $1, $2,"
            " '1.0.0', 1, 's', 'video', 'v', 1, $3, $4)",
            iid,
            THIRD,
            to_ts(db, exp),
            to_ts(db, ended),
        )
    await db.execute("INSERT INTO plugin_health (plugin_id) VALUES ($1)", THIRD)
    await db.execute(
        "INSERT INTO plugin_compute_usage (plugin_id, day, generate_calls) VALUES ($1, $2, 3)",
        THIRD,
        now.date() if is_pg(db) else now.date().isoformat(),
    )
    await db.execute(
        "INSERT INTO plugin_write_lineage (subject_kind, subject_id, plugin_id, stage, lineage)"
        " VALUES ('video', 'v', $1, 's', $2)",
        THIRD,
        dumps({}),
    )
    d = await run(db, THIRD, [{"category": "health"}])
    assert d["deleted"] == {
        "health": {
            "plugin_invocations": 2,
            "plugin_compute_usage": 1,
            "plugin_write_lineage": 1,
            "plugin_health": 1,
        }
    }
    left = await db.fetch("SELECT id FROM plugin_invocations WHERE plugin_id = $1", THIRD)
    assert [r[0] for r in left] == ["i-live"]


@pytest.mark.asyncio
async def test_grants_go_only_once_removed(db: Database) -> None:
    caps: Any = ["metadata.write"] if is_pg(db) else dumps(["metadata.write"])
    await db.execute(
        "INSERT INTO plugin_grants (plugin_id, capabilities) VALUES ($1, $2)", THIRD, caps
    )
    await db.execute(
        "INSERT INTO plugin_installs (plugin_id, version, digest, path, manifest) VALUES"
        " ($1, '1.0.0', 'd', '/p', $2)",
        THIRD,
        dumps({}),
    )
    did = await request(db, THIRD, [{"category": "grants"}])
    await pdd.drain(db)
    d = await deletion(db, did)
    assert d["state"] == "failed" and d["error"] == "plugin_installed"
    # a removal sets the component's want to absent and keeps the plugin_installs row
    await db.execute(
        "INSERT INTO components (id, want, updated_by) VALUES ($1, 'absent', 'test')",
        "plugin." + THIRD,
    )
    d = await run(db, THIRD, [{"category": "grants"}])
    assert d["deleted"] == {"grants": {"plugin_grants": 1}}
    assert await n(db, "SELECT count(*) FROM plugin_grants") == 0


async def setting(db: Database, key: str, value: Any) -> None:
    await db.execute(
        "INSERT INTO app_settings (key, value) VALUES ($1, $2)",
        key,
        dumps(value),
    )


@pytest.mark.asyncio
async def test_settings_reset_only_the_declared_sections(db: Database) -> None:
    """A first-party plugin's Settings reset: rules.word_review back to the defaults, no
    other section changed, one settings.reset audit row."""
    await setting(db, "rules.word_review", {"threshold": 0.4, "language": "ar"})
    await setting(db, "rules_version.word_review", 3)
    await setting(db, "rules.subtitles", {"burn": True})
    d = await run(db, FIRST, [{"category": "settings"}])
    assert d["counted"] == {"settings": {"app_settings": 2}}
    assert d["deleted"] == {"settings": {"app_settings": 2}}
    keys = [r[0] for r in await db.fetch("SELECT key FROM app_settings WHERE key LIKE 'rules%'")]
    assert "rules.word_review" not in keys and "rules_version.word_review" not in keys
    assert "rules.subtitles" in keys
    audit = await db.fetchrow(
        "SELECT target_id, payload FROM audit_log WHERE action = 'settings.reset'"
    )
    assert audit is not None and audit[0] == "review.words"
    assert loads(audit[1])["before"]["value"] == {"threshold": 0.4, "language": "ar"}


@pytest.mark.asyncio
async def test_a_third_party_plugins_settings_are_its_own_key(db: Database) -> None:
    await setting(db, f"plugins.{THIRD}", {"threshold": 3})
    await setting(db, "plugins.dev.example.other", {"threshold": 4})
    d = await run(db, THIRD, [{"category": "settings"}])
    assert d["deleted"] == {"settings": {"app_settings": 1}}
    assert await n(db, "SELECT count(*) FROM app_settings WHERE key LIKE 'plugins.%'") == 1


# ---- files ------------------------------------------------------------------------------------


@pytest.mark.asyncio
async def test_files_no_live_row_uses_go_in_batches(
    db: Database, tmp_path: Path, monkeypatch: pytest.MonkeyPatch
) -> None:
    monkeypatch.setattr(builtin, "FILES_BATCH", 3)
    lib = await make_library(db)
    v = await make_video(db, lib)
    root = tmp_path / "data" / "plugins" / "artifacts" / THIRD
    (root / str(v)).mkdir(parents=True)
    poster = root / str(v) / "poster.png"
    poster.write_bytes(b"p")
    await db.execute("UPDATE videos SET poster_path = $2 WHERE id = $1", str(v), str(poster))
    for i in range(7):
        (root / str(v) / f"old{i}.srt").write_bytes(b"s")
    (root / "loose").mkdir()
    (root / "loose" / "panel.png").write_bytes(b"x")
    d = await run(db, THIRD, [{"category": "files", "group": "unused"}])
    assert d["counted"] == {"files:unused": {"files": 8}}
    assert d["deleted"] == {"files:unused": {"files": 8}}
    left = sorted(p.relative_to(root).as_posix() for p in root.rglob("*") if p.is_file())
    assert left == [f"{v}/poster.png"]
    assert not (root / "loose").exists()


@pytest.mark.asyncio
async def test_an_unknown_group_fails(db: Database) -> None:
    did = await request(db, THIRD, [{"category": "suggestions", "group": "all"}])
    await pdd.drain(db)
    d = await deletion(db, did)
    assert d["state"] == "failed" and d["error"] == "group_unknown"
