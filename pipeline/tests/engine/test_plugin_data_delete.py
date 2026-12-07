"""``plugin_data_delete`` (Epic 62, story 62.05): the declared data inventory's core stage.

Counting, ordered paged deletes with a keyset cursor, cancel, crash and resume, the drain
order and its follow-up job, the plugin's role on Postgres and its refusal when the role is
unusable, the action records through audit_log's one-transaction grant, and the query plans
of each batch. The plugin is a test one (the release has no plugin with data yet): its
categories and statements are put in place of the bundle's.
"""

from __future__ import annotations

import uuid
from collections.abc import Awaitable, Callable
from datetime import UTC, datetime, timedelta
from typing import Any

import pytest
from maktaba_plugin_sdk.statements import Statement

from maktaba_pipeline.engine.enqueue import enqueue_job
from maktaba_pipeline.engine.graph import CATALOG_ID, get_stage
from maktaba_pipeline.engine.sql import dumps, is_pg, loads, to_ts
from maktaba_pipeline.engine.stages import plugin_data_delete as pdd
from maktaba_pipeline.engine.stages.registry import get_impl
from maktaba_pipeline.plugins import native
from maktaba_pipeline.plugins.firstparty import FirstParty
from maktaba_pipeline.runtime import Database

PLUGIN = "tv.maktaba.pddtest"
ROLE = "maktaba_fp_pddtest"
NOROLE = "tv.maktaba.pddnorole"
USER = "2b8f8a52-61a4-4d0a-9d8a-9a3f4bd2d001"

# ---- the test plugin --------------------------------------------------------------------


def _del(name: str, table: str, where: str = "") -> Statement:
    """A paged delete: the rows after the cursor up to the batch's last key, a range of the
    primary key (or of the group's (column, id) index) on both databases. The "id IN (page)"
    form is planned on Postgres as a hash semi join over a sequential scan of the table."""
    cond = f"{where} AND " if where else ""
    return Statement(
        name=name,
        text=(
            f"DELETE FROM {table} WHERE {cond}id > $2 AND id <= ("
            f"SELECT id FROM (SELECT id FROM {table} WHERE {cond}id > $2"
            " ORDER BY id LIMIT $1) page ORDER BY id DESC LIMIT 1) RETURNING id"
        ),
        mode="write",
        scope="inventory",
        writes=(table,),
        plugin=PLUGIN,
    )


def _read(name: str, text: str, *tables: str) -> Statement:
    return Statement(name=name, text=text, reads=tables, plugin=PLUGIN)


def _plugin(plugin_id: str = PLUGIN, *, batch: int = 5000) -> FirstParty:
    data = [
        {
            "id": "items",
            "tables": ["pdd_items"],
            "count": "t.items_count",
            "delete": ["t.items_delete"],
            "batch": batch,
        },
        {
            "id": "more",
            "tables": ["pdd_more"],
            "count": "t.more_count",
            "delete": ["t.more_delete"],
        },
        {
            "id": "keep",
            "tables": ["pdd_keep"],
            "count": "t.keep_count",
            "delete": ["t.keep_delete"],
        },
        {
            "id": "eval_sets",
            "tables": ["eval_items", "eval_runs", "eval_sets"],
            "groups": "t.eval_groups",
            "group_key": "eval_sets.id",
            "count": "t.eval_count",
            "delete": ["t.eval_items_delete", "t.eval_runs_delete", "t.eval_sets_delete"],
            "batch": 2000,
        },
    ]
    as_role = "CASE WHEN current_user = 'maktaba_fp_pddtest' THEN 1 ELSE 0 END"
    sts = (
        _read(
            "t.items_count",
            "SELECT (SELECT count(*) FROM pdd_items) AS pdd_items",
            "pdd_items",
        ),
        _read(
            "t.more_count",
            "SELECT (SELECT count(*) FROM pdd_more) AS pdd_more",
            "pdd_more",
        ),
        _read(
            "t.keep_count",
            "SELECT (SELECT count(*) FROM pdd_keep) AS pdd_keep",
            "pdd_keep",
        ),
        _read(
            "t.eval_count_group",
            "SELECT (SELECT count(*) FROM eval_items WHERE eval_set_id = $1) AS eval_items,"
            " (SELECT count(*) FROM eval_runs WHERE eval_set_id = $1) AS eval_runs,"
            " (SELECT count(*) FROM eval_sets WHERE id = $1) AS eval_sets",
            "eval_items",
            "eval_runs",
            "eval_sets",
        ),
        _read(
            "t.eval_count",
            "SELECT (SELECT count(*) FROM eval_items) AS eval_items,"
            " (SELECT count(*) FROM eval_runs) AS eval_runs,"
            " (SELECT count(*) FROM eval_sets) AS eval_sets",
            "eval_items",
            "eval_runs",
            "eval_sets",
        ),
        _read("t.role_check", f"SELECT {as_role} AS as_role", "pdd_items"),
        _del("t.items_delete", "pdd_items"),
        _del("t.keep_delete", "pdd_keep"),
        _del("t.more_delete", "pdd_more"),
        _del("t.eval_items_delete", "eval_items"),
        _del("t.eval_items_delete_group", "eval_items", "eval_set_id = $3"),
        _del("t.eval_runs_delete", "eval_runs"),
        _del("t.eval_runs_delete_group", "eval_runs", "eval_set_id = $3"),
        _del("t.eval_sets_delete", "eval_sets"),
        _del("t.eval_sets_delete_group", "eval_sets", "id = $3"),
    )
    return FirstParty(
        id=plugin_id,
        folder="pddtest",
        version="1.0.0",
        digest="d",
        manifest={"id": plugin_id, "trusted": {"owns": [], "data": data}},
        strings={},
        statements=sts,
    )


@pytest.fixture(autouse=True)
def _bundle(monkeypatch: pytest.MonkeyPatch) -> None:
    plugins = {PLUGIN: _plugin(), NOROLE: _plugin(NOROLE)}
    monkeypatch.setattr(pdd, "_plugin", plugins.get)
    native._ROLE_OK.clear()


def use_batch(monkeypatch: pytest.MonkeyPatch, batch: int) -> None:
    plugins = {PLUGIN: _plugin(batch=batch), NOROLE: _plugin(NOROLE, batch=batch)}
    monkeypatch.setattr(pdd, "_plugin", plugins.get)


# ---- the database -----------------------------------------------------------------------


async def tables(db: Database, rows: int = 0) -> None:
    if is_pg(db):
        await db.execute("CREATE TABLE pdd_items (id BIGINT PRIMARY KEY, tag TEXT NOT NULL)")
        await db.execute("CREATE TABLE pdd_keep (id BIGINT PRIMARY KEY, tag TEXT NOT NULL)")
        if rows:
            await db.execute(
                "INSERT INTO pdd_items SELECT g, 'a' FROM generate_series(1, $1::int) g", rows
            )
        await db.execute("INSERT INTO pdd_keep SELECT g, 'k' FROM generate_series(1, 10) g")
        await db.execute("CREATE TABLE pdd_more (id BIGINT PRIMARY KEY, tag TEXT NOT NULL)")
        await db.execute("INSERT INTO pdd_more SELECT g, 'm' FROM generate_series(1, 10) g")
        await db.execute(
            "DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_roles"
            " WHERE rolname = 'maktaba_fp_pddtest')"
            " THEN CREATE ROLE maktaba_fp_pddtest NOLOGIN NOINHERIT; END IF;"
            " EXCEPTION WHEN duplicate_object THEN NULL; END $$"
        )
        # the plugin's role: its own tables, never pdd_keep
        await db.execute(
            "GRANT SELECT, DELETE ON pdd_items, pdd_more, eval_items, eval_runs, eval_sets"
            " TO maktaba_fp_pddtest"
        )
        return
    await db.execute("CREATE TABLE pdd_items (id INTEGER PRIMARY KEY, tag TEXT NOT NULL)")
    await db.execute("CREATE TABLE pdd_keep (id INTEGER PRIMARY KEY, tag TEXT NOT NULL)")
    if rows:
        await db.execute(
            "WITH RECURSIVE s(n) AS (SELECT 1 UNION ALL SELECT n + 1 FROM s WHERE n < $1)"
            " INSERT INTO pdd_items (id, tag) SELECT n, 'a' FROM s",
            rows,
        )
    await db.execute("CREATE TABLE pdd_more (id INTEGER PRIMARY KEY, tag TEXT NOT NULL)")
    for t in ("pdd_keep", "pdd_more"):
        await db.execute(
            "WITH RECURSIVE s(n) AS (SELECT 1 UNION ALL SELECT n + 1 FROM s WHERE n < 10)"
            f" INSERT INTO {t} (id, tag) SELECT n, 'k' FROM s"
        )


async def request(
    db: Database,
    items: list[dict[str, Any]],
    *,
    plugin: str = PLUGIN,
    state: str = "counting",
    at: datetime | None = None,
    counted: dict[str, Any] | None = None,
) -> str:
    did = str(uuid.uuid4())
    await db.execute(
        "INSERT INTO plugin_data_deletions (id, plugin_id, items, counted, state, requested_by,"
        " requested_at) VALUES ($1, $2, $3, $4, $5, $6, $7)",
        did,
        plugin,
        dumps(items),
        dumps(counted) if counted is not None else None,
        state,
        USER,
        to_ts(db, at or datetime.now(UTC)),
    )
    return did


async def deletion(db: Database, did: str) -> dict[str, Any]:
    row = await db.fetchrow("SELECT * FROM plugin_data_deletions WHERE id = $1", did)
    assert row is not None
    out = {k: row[k] for k in row.keys()}  # noqa: SIM118 - a sqlite3.Row iterates values
    for k in ("items", "counted", "deleted", "cursor"):
        out[k] = loads(out[k])
    return out


async def count(db: Database, sql: str, *args: Any) -> int:
    return int(await db.fetchval(sql, *args) or 0)


class Ctx:
    """The stage's context, recording its progress; ``on_batch`` runs after each batch."""

    def __init__(self, on_batch: Callable[[int], Awaitable[None]] | None = None) -> None:
        self.calls: list[tuple[str, int, int]] = []
        self.batches = 0
        self.on_batch = on_batch

    async def progress(self, step: str, done: int, total: int, *, force: bool = False) -> None:
        self.calls.append((step, done, total))
        if step == "delete":
            self.batches += 1
            if self.on_batch is not None:
                await self.on_batch(self.batches)

    async def check_cancel(self) -> None:
        return None


class Crash(Exception):
    pass


async def drain(db: Database, ctx: Ctx | None = None) -> int:
    return await pdd.drain(db, ctx)  # type: ignore[arg-type]


# ---- wiring ------------------------------------------------------------------------------


def test_the_stage_is_the_cores_on_the_catalog() -> None:
    st = get_stage("plugin_data_delete")
    assert st is not None
    assert st.subject_kinds == ("catalog",) and st.pool == "cpu" and st.placement == "home"
    assert get_impl("plugin_data_delete") is pdd.IMPL


# ---- counting ----------------------------------------------------------------------------


@pytest.mark.asyncio
async def test_a_preview_counts_exactly_per_table(db: Database) -> None:
    await tables(db, rows=1234)
    did = await request(db, [{"category": "items", "group": None}])
    assert await drain(db) == 1
    d = await deletion(db, did)
    assert d["state"] == "previewed" and d["previewed_at"] is not None
    assert d["counted"] == {"items": {"pdd_items": 1234}}
    assert await count(db, "SELECT count(*) FROM pdd_items") == 1234  # nothing deleted


async def eval_world(db: Database) -> tuple[str, str]:
    """``ar-eval-v1`` with 2,909 items and 2 runs, and another set left alone."""
    sets: list[str] = []
    for name, items, runs in (("ar-eval-v1", 2909, 2), ("other", 40, 1)):
        sid = str(uuid.uuid4())
        sets.append(sid)
        await db.execute("INSERT INTO eval_sets (id, name, kind) VALUES ($1, $2, 'asr')", sid, name)
        await db.executemany(
            "INSERT INTO eval_items (id, eval_set_id, video_id, transcript_id, segment_seq,"
            " start_sec, end_sec, library_id, original_text) VALUES ($1, $2, $3, $4, $5, 0, 1,"
            " $6, 'x')",
            [
                (str(uuid.uuid4()), sid, str(uuid.uuid4()), str(uuid.uuid4()), i, str(CATALOG_ID))
                for i in range(items)
            ],
        )
        base: str | None = None
        for _ in range(runs):
            rid = str(uuid.uuid4())
            await db.execute(
                "INSERT INTO eval_runs (id, eval_set_id, model_ref, baseline_run_id)"
                " VALUES ($1, $2, 'm', $3)",
                rid,
                sid,
                base,
            )
            base = rid
    return sets[0], sets[1]


@pytest.mark.asyncio
async def test_an_eval_set_group_is_counted_and_deleted_leaf_first(db: Database) -> None:
    await tables(db)
    ar, other = await eval_world(db)
    did = await request(db, [{"category": "eval_sets", "group": ar}])
    await drain(db)
    d = await deletion(db, did)
    key = f"eval_sets:{ar}"
    assert d["counted"] == {key: {"eval_items": 2909, "eval_runs": 2, "eval_sets": 1}}
    await db.execute("UPDATE plugin_data_deletions SET state = 'queued' WHERE id = $1", did)
    seen: list[str] = []

    async def table_of_batch(_n: int) -> None:
        seen.append((await deletion(db, did))["cursor"]["table"])

    await drain(db, Ctx(table_of_batch))
    d = await deletion(db, did)
    assert d["state"] == "done" and d["cursor"] is None
    assert d["deleted"] == {key: {"eval_items": 2909, "eval_runs": 2, "eval_sets": 1}}
    # leaf tables first, in pages of 2,000: the set's own row goes last and cascades nothing
    assert seen == ["eval_items", "eval_items", "eval_runs", "eval_sets"]
    assert await count(db, "SELECT count(*) FROM eval_sets WHERE id = $1", ar) == 0
    # the other set is untouched
    assert await count(db, "SELECT count(*) FROM eval_items WHERE eval_set_id = $1", other) == 40
    assert await count(db, "SELECT count(*) FROM eval_runs WHERE eval_set_id = $1", other) == 1
    assert await count(db, "SELECT count(*) FROM eval_sets WHERE id = $1", other) == 1
    fin = await count(
        db,
        "SELECT count(*) FROM audit_log WHERE action = 'plugin.data_delete.finished'"
        " AND target_kind = 'plugin' AND target_id = $1",
        PLUGIN,
    )
    assert fin == 1


# ---- deleting, cancel, crash and resume ---------------------------------------------------


@pytest.mark.asyncio
async def test_120000_rows_in_batches_of_5000_then_a_cancel_after_the_tenth(
    db: Database,
) -> None:
    await tables(db, rows=120_000)
    did = await request(
        db, [{"category": "items"}], state="queued", counted={"items": {"pdd_items": 120_000}}
    )

    async def cancel_after_ten(n: int) -> None:
        if n == 10:  # the API's cancel, between two batches
            await db.execute(
                "UPDATE plugin_data_deletions SET state = 'cancelled' WHERE id = $1", did
            )

    ctx = Ctx(cancel_after_ten)
    await drain(db, ctx)
    d = await deletion(db, did)
    assert d["state"] == "cancelled" and d["finished_at"] is not None
    assert d["deleted"] == {"items": {"pdd_items": 50_000}}
    assert await count(db, "SELECT count(*) FROM pdd_items") == 70_000
    # progress after each batch: 5,000 more each time, out of the preview's count
    assert [c for c in ctx.calls if c[0] == "delete"] == [
        ("delete", 5000 * k, 120_000) for k in range(1, 11)
    ]
    assert await count(db, "SELECT count(*) FROM pdd_keep") == 10


@pytest.mark.asyncio
async def test_120000_rows_take_24_batches(db: Database) -> None:
    await tables(db, rows=120_000)
    did = await request(
        db, [{"category": "items"}], state="queued", counted={"items": {"pdd_items": 120_000}}
    )
    ctx = Ctx()
    await drain(db, ctx)
    assert ctx.batches == 24
    assert (await deletion(db, did))["deleted"] == {"items": {"pdd_items": 120_000}}
    assert await count(db, "SELECT count(*) FROM pdd_items") == 0
    assert await count(db, "SELECT count(*) FROM pdd_keep") == 10


@pytest.mark.asyncio
async def test_a_crash_after_batch_7_resumes_at_the_stored_cursor(db: Database) -> None:
    await tables(db, rows=120_000)
    did = await request(
        db, [{"category": "items"}], state="queued", counted={"items": {"pdd_items": 120_000}}
    )

    async def crash(n: int) -> None:
        if n == 7:
            raise Crash

    with pytest.raises(Crash):
        await drain(db, Ctx(crash))
    d = await deletion(db, did)
    assert d["state"] == "running"
    assert d["cursor"] == {"item": 0, "table": "pdd_items", "last_id": 35_000}
    assert d["deleted"] == {"items": {"pdd_items": 35_000}}
    assert await count(db, "SELECT min(id) FROM pdd_items") == 35_001
    # the next job resumes there: 17 more batches, no row missed or counted twice
    ctx = Ctx()
    await drain(db, ctx)
    d = await deletion(db, did)
    assert d["state"] == "done" and ctx.batches == 17
    assert d["deleted"] == {"items": {"pdd_items": 120_000}}
    assert await count(db, "SELECT count(*) FROM pdd_items") == 0
    assert await count(db, "SELECT count(*) FROM pdd_keep") == 10


# ---- the drain ---------------------------------------------------------------------------


@pytest.mark.asyncio
async def test_a_row_at_the_smallest_key_is_deleted_too(
    db: Database, monkeypatch: pytest.MonkeyPatch
) -> None:
    """No cursor is "before every key", not the type's smallest key: a row whose key is
    exactly -2^63 (an integer key) or the nil UUID (a uuid key) goes with the rest."""
    use_batch(monkeypatch, 2)
    await tables(db)
    await db.executemany(
        "INSERT INTO pdd_items (id, tag) VALUES ($1, 'a')", [(-(2**63),), (-1,), (0,), (7,)]
    )
    ar, other = await eval_world(db)
    nil = "00000000-0000-0000-0000-000000000000"
    await db.execute(
        "INSERT INTO eval_items (id, eval_set_id, video_id, transcript_id, segment_seq,"
        " start_sec, end_sec, library_id, original_text) VALUES ($1, $2, $3, $4, 99999, 0, 1,"
        " $5, 'x')",
        nil,
        ar,
        str(uuid.uuid4()),
        str(uuid.uuid4()),
        str(CATALOG_ID),
    )
    items = [{"category": "items"}, {"category": "eval_sets", "group": ar}]
    did = await request(db, items, state="queued", counted={})
    await drain(db)
    d = await deletion(db, did)
    assert d["state"] == "done", d["error"]
    assert d["deleted"]["items"] == {"pdd_items": 4}
    assert d["deleted"][f"eval_sets:{ar}"]["eval_items"] == 2910
    assert await count(db, "SELECT count(*) FROM pdd_items") == 0
    assert await count(db, "SELECT count(*) FROM eval_items WHERE eval_set_id = $1", ar) == 0
    assert await count(db, "SELECT count(*) FROM eval_items WHERE eval_set_id = $1", other) == 40


def test_from_the_start_makes_both_lower_bounds_inclusive() -> None:
    st = _del("x", "pdd_items", "tag = $3")
    out = pdd._from_the_start(st.text)
    assert out.count("id >= $2") == 2 and "id > $2" not in out
    with pytest.raises(pdd._Failed):
        pdd._from_the_start("DELETE FROM pdd_items WHERE id <= $2 RETURNING id")


@pytest.mark.asyncio
async def test_two_deletions_run_in_order_and_the_second_waits(db: Database) -> None:
    await tables(db, rows=300)
    t0 = datetime.now(UTC) - timedelta(minutes=1)
    first = await request(
        db, [{"category": "items"}], state="queued", at=t0, counted={"items": {"pdd_items": 300}}
    )
    second = await request(
        db, [{"category": "more"}], state="queued", at=t0 + timedelta(seconds=1),
        counted={"more": {"pdd_more": 10}},
    )  # fmt: skip
    states: list[tuple[str, str]] = []

    async def look(_n: int) -> None:
        states.append(((await deletion(db, first))["state"], (await deletion(db, second))["state"]))

    use = Ctx(look)
    assert await drain(db, use) == 2
    # while the first ran, the second waited (queued); it ran only once the first was done
    assert states[0] == ("running", "queued")
    assert states[-1] == ("done", "running")
    assert (await deletion(db, second))["state"] == "done"


@pytest.mark.asyncio
async def test_a_request_made_while_draining_runs_before_it_returns(db: Database) -> None:
    await tables(db, rows=50)
    await request(db, [{"category": "items"}], state="queued", counted={"items": {"pdd_items": 50}})
    late: list[str] = []

    async def ask(n: int) -> None:
        if n == 1:
            late.append(await request(db, [{"category": "more"}]))

    assert await drain(db, Ctx(ask)) == 2
    assert (await deletion(db, late[0]))["state"] == "previewed"


@pytest.mark.asyncio
async def test_a_request_while_the_job_runs_asks_for_a_follow_up(db: Database) -> None:
    first = await enqueue_job(
        db, subject_kind="catalog", subject_id=CATALOG_ID, stage="plugin_data_delete"
    )
    assert first.outcome == "inserted"
    again = await enqueue_job(
        db, subject_kind="catalog", subject_id=CATALOG_ID, stage="plugin_data_delete"
    )
    assert again.outcome == "coalesced"  # one live job per subject and stage
    await db.execute("UPDATE processing_jobs SET state = 'running' WHERE id = $1", first.job_id)
    during = await enqueue_job(
        db, subject_kind="catalog", subject_id=CATALOG_ID, stage="plugin_data_delete"
    )
    assert during.outcome == "rerun_requested"
    flag = await db.fetchval(
        "SELECT rerun_requested FROM processing_jobs WHERE id = $1", first.job_id
    )
    assert bool(flag)


# ---- the plugin's role --------------------------------------------------------------------


@pytest.mark.asyncio
async def test_without_its_role_a_deletion_fails_and_deletes_nothing(db: Database) -> None:
    if not is_pg(db):
        pytest.skip("roles are Postgres only")
    await tables(db, rows=100)
    did = await request(
        db, [{"category": "items"}], plugin=NOROLE, state="queued",
        counted={"items": {"pdd_items": 100}},
    )  # fmt: skip
    preview = await request(db, [{"category": "items"}], plugin=NOROLE)
    await drain(db)
    d = await deletion(db, did)
    assert d["state"] == "failed" and d["error"] == pdd.ROLE_UNUSABLE
    assert d["deleted"] == {}
    assert (await deletion(db, preview))["error"] == pdd.ROLE_UNUSABLE
    assert await count(db, "SELECT count(*) FROM pdd_items") == 100


@pytest.mark.asyncio
async def test_statements_run_as_the_plugins_role(
    db: Database, monkeypatch: pytest.MonkeyPatch
) -> None:
    if not is_pg(db):
        pytest.skip("roles are Postgres only")
    await tables(db, rows=100)
    fp = _plugin()
    data = fp.trusted["data"]
    data[0] = {**data[0], "count": "t.role_check"}
    monkeypatch.setattr(pdd, "_plugin", {PLUGIN: fp}.get)
    did = await request(db, [{"category": "items"}])
    await drain(db)
    assert (await deletion(db, did))["counted"] == {"items": {"as_role": 1}}
    # pdd_keep is not the role's: its delete is refused, nothing goes as the worker
    keep = await request(
        db, [{"category": "keep"}], state="queued", counted={"keep": {"pdd_keep": 10}}
    )
    await drain(db)
    d = await deletion(db, keep)
    assert d["state"] == "failed" and "permission denied" in d["error"].lower()
    assert await count(db, "SELECT count(*) FROM pdd_keep") == 10
    assert await db.fetchval("SELECT current_user") != ROLE


# ---- the action records ------------------------------------------------------------------


async def action_rows(
    db: Database, n: int, *, plugin: str = PLUGIN, action: str = "plugin.action"
) -> None:
    """``n`` audit rows of the plugin, with ties on occurred_at across batch boundaries."""
    base = datetime(2026, 1, 1, tzinfo=UTC)
    await db.executemany(
        "INSERT INTO audit_log (category, action, target_kind, target_id, payload, occurred_at)"
        " VALUES ('data', $1, 'plugin', $2, '{}', $3)",
        [(action, plugin, to_ts(db, base + timedelta(seconds=i // 7000))) for i in range(n)],
    )


@pytest.mark.asyncio
async def test_action_records_go_in_batches_and_resume_after_a_crash(db: Database) -> None:
    await tables(db)
    await action_rows(db, 30_000)
    await action_rows(db, 50, plugin="tv.maktaba.other")
    await action_rows(db, 50, action="plugin.install")
    did = await request(db, [{"category": pdd.ACTION_RECORDS}])
    await drain(db)
    assert (await deletion(db, did))["counted"] == {"action_records": {"audit_log": 30_000}}
    await db.execute("UPDATE plugin_data_deletions SET state = 'queued' WHERE id = $1", did)

    async def crash(n: int) -> None:
        if n == 3:
            raise Crash

    with pytest.raises(Crash):
        await drain(db, Ctx(crash))
    d = await deletion(db, did)
    assert d["deleted"] == {"action_records": {"audit_log": 15_000}}
    assert set(d["cursor"]) == {"item", "table", "last_id", "last_at"}
    left = "SELECT count(*) FROM audit_log WHERE action = 'plugin.action' AND target_id = $1"
    assert await count(db, left, PLUGIN) == 15_000
    # no grant outlives its transaction
    assert await count(db, "SELECT count(*) FROM audit_log_delete_grants") == 0
    ctx = Ctx()
    await drain(db, ctx)
    d = await deletion(db, did)
    assert d["state"] == "done" and ctx.batches == 3
    assert d["deleted"] == {"action_records": {"audit_log": 30_000}}
    assert await count(db, left, PLUGIN) == 0
    assert await count(db, left, "tv.maktaba.other") == 50
    assert await count(db, "SELECT count(*) FROM audit_log WHERE action = 'plugin.install'") == 50
    fin = await db.fetch(
        "SELECT id, payload FROM audit_log WHERE action = 'plugin.data_delete.finished'"
        " AND target_id = $1",
        PLUGIN,
    )
    assert len(fin) == 1
    assert loads(fin[0]["payload"])["deleted"] == {"action_records": {"audit_log": 30_000}}
    # the guard still holds for every other row and every update
    with pytest.raises(Exception, match="append-only"):
        await db.execute("DELETE FROM audit_log WHERE id = $1", fin[0]["id"])
    with pytest.raises(Exception, match="append-only"):
        await db.execute("DELETE FROM audit_log WHERE target_id = 'tv.maktaba.other'")
    with pytest.raises(Exception, match="append-only"):
        await db.execute("UPDATE audit_log SET action = 'x' WHERE id = $1", fin[0]["id"])


# ---- query plans (Postgres) ---------------------------------------------------------------


async def _plan(db: Database, sql: str, *args: Any) -> str:
    rows = await db.fetch("EXPLAIN " + sql, *args)
    return "\n".join(str(r[0]) for r in rows)


@pytest.mark.asyncio
async def test_each_batch_is_an_index_range_scan_from_the_cursor(db: Database) -> None:
    if not is_pg(db):
        pytest.skip("EXPLAIN plans are Postgres's")
    await tables(db, rows=120_000)
    await db.execute("ANALYZE pdd_items")
    st = next(s for s in _plugin().statements if s.name == "t.items_delete")
    plan = await _plan(db, st.text, 5000, 35_000)
    assert "pdd_items_pkey" in plan and "Seq Scan" not in plan, plan


@pytest.mark.asyncio
async def test_eval_items_deletes_use_an_index_on_1_million_rows(db: Database) -> None:
    if not is_pg(db):
        pytest.skip("EXPLAIN plans are Postgres's")
    sets = [str(uuid.uuid4()) for _ in range(20)]
    for i, sid in enumerate(sets):
        await db.execute(
            "INSERT INTO eval_sets (id, name, kind) VALUES ($1, $2, 'asr')", sid, f"s{i}"
        )
    # a throwaway database: the two indexes the deletes use (the migration's own definitions)
    # are built after the rows, the others dropped (a million rows inserted through every
    # index take the test past its time cap); each set is made at once, as a set is
    keep = await db.fetch(
        "SELECT indexname, indexdef FROM pg_indexes WHERE tablename = 'eval_items'"
        " AND indexname IN ('eval_items_pkey', 'eval_items_set_id_idx')"
    )
    assert len(keep) == 2
    await db.execute(
        "ALTER TABLE eval_items DROP CONSTRAINT eval_items_pkey,"
        " DROP CONSTRAINT eval_items_eval_set_id_transcript_id_segment_seq_key"
    )
    for ix in ("eval_items_video_idx", "eval_items_set_status_idx", "eval_items_set_id_idx"):
        await db.execute(f"DROP INDEX {ix}")
    async with db.transaction():
        # the sets exist: no foreign key check per row (a test database's superuser)
        await db.execute("SET LOCAL session_replication_role = replica")
        await db.execute(
            "INSERT INTO eval_items (id, eval_set_id, video_id, transcript_id, segment_seq,"
            " start_sec, end_sec, library_id, original_text)"
            " SELECT md5(g::text)::uuid, ($1::uuid[])[1 + (g - 1) / 50000], $2, $2, g, 0,"
            " 1, $2, 'x' FROM generate_series(1, 1000000) g",
            sets,
            str(CATALOG_ID),
        )
    for r in keep:
        await db.execute(r["indexdef"])
    await db.execute(
        "ALTER TABLE eval_items ADD CONSTRAINT eval_items_pkey"
        " PRIMARY KEY USING INDEX eval_items_pkey"
    )
    await db.execute("ANALYZE eval_items")
    sts = {s.name: s for s in _plugin().statements}
    cursor = "7fffffff-ffff-ffff-ffff-ffffffffffff"
    ungrouped = await _plan(db, sts["t.eval_items_delete"].text, 5000, cursor)
    assert "eval_items_pkey" in ungrouped and "Seq Scan" not in ungrouped, ungrouped
    # a set made at once: its items are one run of keys, after the cursor
    grouped = await _plan(db, sts["t.eval_items_delete_group"].text, 5000, cursor, sets[3])
    assert "eval_items_set_id_idx" in grouped and "Seq Scan" not in grouped, grouped


@pytest.mark.asyncio
async def test_action_records_page_by_audit_log_target(db: Database) -> None:
    if not is_pg(db):
        pytest.skip("EXPLAIN plans are Postgres's")
    await action_rows(db, 30_000)
    await db.execute(
        "INSERT INTO audit_log (category, action, target_kind, target_id, payload)"
        " SELECT 'data', 'plugin.action', 'plugin', 'tv.maktaba.p' || (g % 50), '{}'"
        " FROM generate_series(1, 200000) g"
    )
    await db.execute("ANALYZE audit_log")
    at = datetime(2026, 1, 1, 0, 0, 2, tzinfo=UTC)
    plan = await _plan(db, pdd.action_delete(db), 5000, 12_345, PLUGIN, at)
    assert "audit_log_target" in plan and "Seq Scan" not in plan, plan
