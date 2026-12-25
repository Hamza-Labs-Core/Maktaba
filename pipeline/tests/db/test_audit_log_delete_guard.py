"""Slot 0246 (Epic 62, story 62.05): audit_log's guard opens one door, on both databases.

A DELETE of a plugin's ``plugin.action`` row passes only inside the transaction that wrote
its grant in ``audit_log_delete_grants`` (Postgres: bound to ``txid_current()``; SQLite:
the single writer, the grant never outliving its transaction). Every other DELETE and every
UPDATE still raises.
"""

from __future__ import annotations

from typing import Any

import pytest

from maktaba_pipeline.engine.sql import is_pg
from maktaba_pipeline.runtime import Database

PLUGIN = "tv.maktaba.guarded"


async def row(db: Database, *, action: str = "plugin.action", target: str = PLUGIN) -> int:
    rid = await db.fetchval(
        "INSERT INTO audit_log (category, action, target_kind, target_id, payload)"
        " VALUES ('data', $1, 'plugin', $2, '{}') RETURNING id",
        action,
        target,
    )
    return int(rid)


def txid(db: Database) -> str:
    return "txid_current()" if is_pg(db) else "0"


async def grant(db: Database, plugin: str = PLUGIN) -> None:
    await db.execute(
        f"INSERT INTO audit_log_delete_grants (txid, plugin_id) VALUES ({txid(db)}, $1)", plugin
    )


async def ungrant(db: Database, plugin: str = PLUGIN) -> None:
    await db.execute(
        f"DELETE FROM audit_log_delete_grants WHERE txid = {txid(db)} AND plugin_id = $1", plugin
    )


async def exists(db: Database, rid: int) -> bool:
    return bool(await db.fetchval("SELECT count(*) FROM audit_log WHERE id = $1", rid))


async def refused(db: Database, sql: str, *args: Any) -> None:
    with pytest.raises(Exception, match="append-only"):
        async with db.transaction():
            await grant(db)
            await db.execute(sql, *args)


@pytest.mark.asyncio
async def test_a_granted_delete_in_its_own_transaction_passes(db: Database) -> None:
    rid = await row(db)
    async with db.transaction():
        await grant(db)
        await db.execute("DELETE FROM audit_log WHERE id = $1", rid)
        await ungrant(db)
    assert not await exists(db, rid)
    assert await db.fetchval("SELECT count(*) FROM audit_log_delete_grants") == 0


@pytest.mark.asyncio
async def test_a_delete_with_no_grant_is_refused(db: Database) -> None:
    rid = await row(db)
    with pytest.raises(Exception, match="append-only"):
        await db.execute("DELETE FROM audit_log WHERE id = $1", rid)
    assert await exists(db, rid)


@pytest.mark.asyncio
async def test_a_grant_opens_only_its_plugins_action_rows(db: Database) -> None:
    other_action = await row(db, action="plugin.data_delete.finished")
    other_plugin = await row(db, target="tv.maktaba.someone-else")
    await refused(db, "DELETE FROM audit_log WHERE id = $1", other_action)
    await refused(db, "DELETE FROM audit_log WHERE id = $1", other_plugin)
    plain = await db.fetchval(
        "INSERT INTO audit_log (category, action, target_id, payload)"
        " VALUES ('auth', 'login', $1, '{}') RETURNING id",
        PLUGIN,
    )
    await refused(db, "DELETE FROM audit_log WHERE id = $1", plain)
    for rid in (other_action, other_plugin, plain):
        assert await exists(db, int(rid))


@pytest.mark.asyncio
async def test_every_update_is_refused_even_with_a_grant(db: Database) -> None:
    rid = await row(db)
    await refused(db, "UPDATE audit_log SET payload = '{\"x\": 1}' WHERE id = $1", rid)
    with pytest.raises(Exception, match="append-only"):
        await db.execute("UPDATE audit_log SET action = 'x' WHERE id = $1", rid)


@pytest.mark.asyncio
async def test_a_grant_left_by_another_transaction_opens_nothing(db: Database) -> None:
    if not is_pg(db):
        # SQLite's single writer: the stage's grant never outlives its transaction, which
        # the stage's own tests check (no grant is left after a crash)
        pytest.skip("the txid binding is Postgres's")
    rid = await row(db)
    await grant(db)  # its own transaction, committed
    assert await db.fetchval("SELECT count(*) FROM audit_log_delete_grants") == 1
    with pytest.raises(Exception, match="append-only"):
        await db.execute("DELETE FROM audit_log WHERE id = $1", rid)
    assert await exists(db, rid)


@pytest.mark.asyncio
async def test_no_plugin_role_may_write_grants(db: Database) -> None:
    if not is_pg(db):
        pytest.skip("roles are Postgres only")
    granted = await db.fetch(
        "SELECT grantee, privilege_type FROM information_schema.role_table_grants"
        " WHERE table_name = 'audit_log_delete_grants' AND grantee LIKE 'maktaba_fp_%'"
    )
    assert granted == []
