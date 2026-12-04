"""Unit tests for read-only-by-default ML database connections (Epic 61)."""

from __future__ import annotations

import sqlite3
import sys
import types
from pathlib import Path
from typing import Any

import pytest

from maktaba_pipeline.ml.db import DEFAULT_STATEMENT_TIMEOUT_MS, connect_ml_db


@pytest.mark.asyncio
async def test_connect_ml_db_sqlite_is_read_only_by_default_and_allows_explicit_write(
    tmp_path: Path,
) -> None:
    db_path = tmp_path / "ml.sqlite"
    conn = sqlite3.connect(db_path)
    conn.execute("CREATE TABLE items (id INTEGER PRIMARY KEY, label TEXT NOT NULL)")
    conn.execute("INSERT INTO items (id, label) VALUES (1, 'ok')")
    conn.commit()
    conn.close()

    ro_db = await connect_ml_db(f"sqlite:///{db_path}")
    try:
        assert await ro_db.fetchval("SELECT label FROM items WHERE id = 1") == "ok"
        with pytest.raises(sqlite3.OperationalError, match="readonly"):
            await ro_db.execute("INSERT INTO items (id, label) VALUES (2, 'blocked')")
    finally:
        await ro_db.close()

    rw_db = await connect_ml_db(f"sqlite:///{db_path}", read_only=False)
    try:
        await rw_db.execute("INSERT INTO items (id, label) VALUES (2, 'allowed')")
        assert await rw_db.fetchval("SELECT COUNT(*) FROM items") == 2
    finally:
        await rw_db.close()


@pytest.mark.asyncio
async def test_connect_ml_db_postgres_sets_read_only_timeout_and_small_pool(
    monkeypatch: pytest.MonkeyPatch,
) -> None:
    captured: list[dict[str, Any]] = []

    class _FakePool:
        async def close(self) -> None:
            return None

    async def _fake_create_pool(dsn: str, **kwargs: Any) -> _FakePool:
        captured.append({"dsn": dsn, **kwargs})
        return _FakePool()

    fake_asyncpg = types.ModuleType("asyncpg")
    fake_asyncpg.create_pool = _fake_create_pool  # type: ignore[attr-defined]
    monkeypatch.setitem(sys.modules, "asyncpg", fake_asyncpg)

    db_ro = await connect_ml_db("postgresql://user:pass@localhost:5432/maktaba")
    await db_ro.close()
    assert len(captured) == 1
    assert captured[0]["min_size"] == 1
    assert captured[0]["max_size"] == 2
    assert captured[0]["server_settings"] == {
        "statement_timeout": f"{DEFAULT_STATEMENT_TIMEOUT_MS}ms",
        "default_transaction_read_only": "on",
    }

    db_rw = await connect_ml_db(
        "postgresql://user:pass@localhost:5432/maktaba",
        read_only=False,
        statement_timeout_ms=500,
    )
    await db_rw.close()
    assert len(captured) == 2
    assert captured[1]["server_settings"] == {"statement_timeout": "1000ms"}
