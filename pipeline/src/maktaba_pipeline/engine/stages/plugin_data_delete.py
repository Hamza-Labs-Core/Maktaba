"""``plugin_data_delete`` (Epic 62, story 62.05): a plugin's declared data, counted exactly
and deleted in batches.

A person asks the API to delete one or more items of a plugin's data inventory (a
``[[trusted.data]]`` category, or one group of it, or the built-in action records). The
API writes a ``plugin_data_deletions`` row and queues this stage (catalog subject, no
payload: the queue keeps one live job per subject and stage, and a request made while it
runs sets ``rerun_requested``). The stage drains the rows waiting in ``requested_at``
order, one at a time, and looks once more before it returns:

- ``counting``: each item's ``count`` statement (``<count>_group`` with ``$1`` = the group
  for a group) answers one row, a column per table; the row goes ``previewed`` with the
  exact counts (the API then shows its confirm token once);
- ``queued`` / ``running``: each item's delete statements in the manifest's order (leaf
  tables first; ``<name>_group`` with ``$3`` = the group), ``$1`` = the batch and ``$2`` =
  the keyset cursor, one transaction per batch, until each answers no row. After every
  batch the same transaction stores the running totals and the cursor, so a restart resumes
  there; a cancel (the API sets the row ``cancelled``) is seen by that update, whose batch
  is then rolled back.

The statements are the release bundle's (``firstparty.json``), never the plugin's code, so
the plugin may be off or removed. On Postgres each transaction is ``SET LOCAL ROLE`` to the
plugin's role: a delete touches only what that role may. When this machine cannot take the
role, the deletion fails with ``plugin_role_unusable`` and nothing runs with the worker's
wider rights. SQLite has no roles: the statements run as the worker. The action records
(``audit_log``'s ``plugin.action`` rows of the plugin) are core SQL, run as the worker,
through the grant ``audit_log_delete_grants`` opens for one transaction (slot 0246).

Every run that ends (done, failed, cancelled) writes one ``plugin.data_delete.finished``
audit row, which the guard never lets anyone delete.

The built-in categories every plugin has, third-party ones included (story 62.06: stored
data, files, suggestions, the records of its writes, health, settings, grants;
``plugin_data_builtin``) are core SQL too, run as the worker for any plugin id, installed
or not. Their tables page by row address, a batch per transaction like the rest; files go
in batches of ``FILES_BATCH`` with the last path as the cursor; settings reset in one
transaction.
"""

from __future__ import annotations

import contextlib
import os
import re
from collections.abc import Awaitable, Callable, Mapping
from datetime import UTC, datetime
from typing import Any

from maktaba_plugin_sdk.statements import Statement

from ...db.jobs import Job
from ...plugins import firstparty, native
from ..context import StageContext
from ..graph import StageResult
from ..hashing import canonical_hash
from ..sql import dumps, is_pg, loads, now, parse_ts, to_ts
from . import plugin_data_builtin as builtin
from .registry import StageImpl

__all__ = [
    "ACTION_RECORDS",
    "DEFAULT_BATCH",
    "IMPL",
    "ROLE_UNUSABLE",
    "action_delete",
    "drain",
    "item_key",
]

#: the built-in category of a plugin's action records (README §6.4)
ACTION_RECORDS = "action_records"
#: rows per transaction when a category names none
DEFAULT_BATCH = 5000
ACTION_BATCH = 5000
ROLE_UNUSABLE = "plugin_role_unusable"
LIVE = ("counting", "queued", "running")

_ACTION_COUNT = (
    "SELECT count(*) FROM audit_log"
    " WHERE target_kind = 'plugin' AND target_id = $1 AND action = 'plugin.action'"
)
# keyset by (occurred_at, id): audit_log_target (target_kind, target_id, occurred_at DESC)
# gives the range; ties on occurred_at are re-read only within that timestamp
_ACTION_PAGE = (
    "SELECT id FROM audit_log"
    " WHERE target_kind = 'plugin' AND target_id = $3 AND action = 'plugin.action'"
    " AND occurred_at >= $4 AND (occurred_at > $4 OR id > $2)"
    " ORDER BY occurred_at, id LIMIT $1"
)
# Postgres: the page as an array (an InitPlan), so the outer delete is an index scan of the
# primary key; "id IN (page)" is planned as a hash semi join over a sequential scan of the
# whole audit_log once a page is a few thousand rows. SQLite looks each id up by its key.
_ACTION_DELETE_PG = (
    f"DELETE FROM audit_log WHERE id = ANY(ARRAY({_ACTION_PAGE})) RETURNING id, occurred_at"
)
_ACTION_DELETE_SQLITE = (
    f"DELETE FROM audit_log WHERE id IN ({_ACTION_PAGE}) RETURNING id, occurred_at"
)


def action_delete(db: Any) -> str:
    """The action records' paged delete in the database's own form."""
    return _ACTION_DELETE_PG if is_pg(db) else _ACTION_DELETE_SQLITE


class _Failed(Exception):
    def __init__(self, code: str) -> None:
        super().__init__(code)
        self.code = code


class _Cancelled(Exception):
    """The row left ``running`` (the API cancelled it): the batch is rolled back."""


def item_key(item: Mapping[str, Any]) -> str:
    """``<category>`` or ``<category>:<group>``: the key of counted, deleted."""
    g = item.get("group")
    return f"{item['category']}:{g}" if g not in (None, "") else str(item["category"])


def _plugin(plugin_id: str) -> firstparty.FirstParty | None:
    """The plugin as this release built it (tests put their own in)."""
    return firstparty.by_id(plugin_id)


async def _role_usable(db: Any, plugin_id: str) -> bool:
    return await native.role_usable_for(db, plugin_id)


def _quote(ident: str) -> str:
    return '"' + ident.replace('"', '""') + '"'


async def _as_plugin(
    db: Any, plugin_id: str, fn: Callable[[], Awaitable[Any]], *, inside: bool = False
) -> Any:
    """``fn`` as the plugin's role on Postgres (inside a transaction: the caller's when
    ``inside``), as the worker on SQLite."""
    if not is_pg(db):
        return await fn()
    if inside:
        # a failure rolls the transaction back, and the LOCAL role with it
        await db.execute("SET LOCAL ROLE " + _quote(native.plugin_role(plugin_id)))
        out = await fn()
        await db.execute("RESET ROLE")
        return out
    async with db.transaction():
        await db.execute("SET LOCAL ROLE " + _quote(native.plugin_role(plugin_id)))
        out = await fn()
        await db.execute("RESET ROLE")
        return out


async def _pk_min(db: Any, table: str) -> Any:
    """The smallest key of the table's primary key type: the cursor before its first row
    (the template has no ``$2 IS NULL OR`` form). A table's first batch runs the template
    with ``>= $2`` (``_from_the_start``), so a row whose key is exactly this one is deleted
    too."""
    if is_pg(db):
        typ = await db.fetchval(
            "SELECT format_type(a.atttypid, a.atttypmod) FROM pg_index i"
            " JOIN pg_attribute a ON a.attrelid = i.indrelid AND a.attnum = ANY(i.indkey)"
            " WHERE i.indrelid = to_regclass($1) AND i.indisprimary LIMIT 1",
            table,
        )
    else:
        typ = await db.fetchval("SELECT type FROM pragma_table_info($1) WHERE pk = 1", table)
    t = str(typ or "").lower()
    if "int" in t:
        return -(2**63)
    if t == "uuid":
        return "00000000-0000-0000-0000-000000000000"
    return ""


# the template's lower bound, "<key> > $2", in both places (the validators accept no other
# form)
_LOWER = re.compile(r"\b([a-z][a-z0-9_]*) > \$2\b")


def _from_the_start(text: str) -> str:
    """The template run from no cursor: its lower bound inclusive (``<key> >= $2`` with $2
    the type's smallest key), the same index range scan, and no key skipped."""
    out, n = _LOWER.subn(r"\1 >= $2", text)
    if n != 2:
        raise _Failed("statement_missing")
    return out


def _key_value(v: Any) -> Any:
    """A returned key as the cursor stores it: an int stays one, anything else is text."""
    return v if isinstance(v, int) else str(v)


async def _finished_audit(db: Any, deletion_id: Any) -> None:
    row = await db.fetchrow("SELECT * FROM plugin_data_deletions WHERE id = $1", deletion_id)
    if row is None:
        return
    payload = {
        "deletion_id": str(row["id"]),
        "state": row["state"],
        "items": loads(row["items"]),
        "counted": loads(row["counted"]),
        "deleted": loads(row["deleted"]),
        "error": row["error"],
        "requested_at": str(row["requested_at"]),
        "finished_at": str(row["finished_at"]),
    }
    # the requester, while the account exists (audit_log.actor_user_id -> users)
    await db.execute(
        "INSERT INTO audit_log (category, action, actor_user_id, target_kind, target_id, payload)"
        " VALUES ('data', 'plugin.data_delete.finished',"
        " (SELECT id FROM users WHERE id = $1), 'plugin', $2, $3)",
        str(row["requested_by"]),
        row["plugin_id"],
        dumps(payload),
    )


async def _fail(db: Any, row: Mapping[str, Any], code: str, *, ran: bool) -> None:
    await db.execute(
        "UPDATE plugin_data_deletions SET state = 'failed', error = $2, finished_at = $3"
        " WHERE id = $1 AND state IN ('counting', 'queued', 'running')",
        row["id"],
        code,
        to_ts(db, now()),
    )
    if ran:
        await _finished_audit(db, row["id"])


def _categories(fp: firstparty.FirstParty | None) -> dict[str, Mapping[str, Any]]:
    if fp is None:
        return {}
    return {str(c["id"]): c for c in fp.trusted.get("data") or []}


def _statement(fp: firstparty.FirstParty, name: str) -> Statement:
    st = next((s for s in fp.statements if s.name == name), None)
    if st is None:
        raise _Failed("statement_missing")
    return st


async def _check(
    db: Any, plugin_id: str, items: list[Mapping[str, Any]]
) -> tuple[firstparty.FirstParty | None, dict[str, Mapping[str, Any]]]:
    """The plugin and its categories, refusing what this deletion cannot run."""
    fp = _plugin(plugin_id)
    cats = _categories(fp)
    own = [i for i in items if i.get("category") not in builtin.BUILTIN]
    if own and fp is None:
        raise _Failed("plugin_unknown")
    for i in own:
        if str(i.get("category")) not in cats:
            raise _Failed("category_unknown")
    if any(i.get("category") == builtin.GRANTS for i in items) and await builtin.installed(
        db, plugin_id, fp.component if fp is not None else ""
    ):
        # a plugin's grants go only once it is removed
        raise _Failed("plugin_installed")
    if own and is_pg(db) and not await _role_usable(db, plugin_id):
        # never the worker's wider rights in its place
        raise _Failed(ROLE_UNUSABLE)
    return fp, cats


async def _count_builtin(
    db: Any, plugin_id: str, fp: firstparty.FirstParty | None, item: Mapping[str, Any]
) -> dict[str, int]:
    """A built-in item's exact rows per table (files: the files no live row uses; settings:
    the settings that differ from the defaults)."""
    try:
        out: dict[str, int] = {}
        for step in builtin.steps(db, plugin_id, dict(item)):
            if step.kind == "files":
                out["files"] = await builtin.count_unused(db, plugin_id)
            elif step.kind == "settings":
                out["app_settings"] = await builtin.count_settings(db, plugin_id, fp)
            else:
                out[step.table] = await builtin.count_sql(db, step)
        return out
    except builtin.Refused as r:
        raise _Failed(r.code) from r


async def _count(db: Any, row: Mapping[str, Any], ctx: StageContext | None) -> None:
    plugin_id = str(row["plugin_id"])
    items = list(loads(row["items"]) or [])
    try:
        fp, cats = await _check(db, plugin_id, items)
        counted: dict[str, dict[str, int]] = {}
        for n, item in enumerate(items):
            key = item_key(item)
            if item.get("category") == ACTION_RECORDS:
                counted[key] = {"audit_log": int(await db.fetchval(_ACTION_COUNT, plugin_id))}
            elif item.get("category") in builtin.BUILTIN:
                counted[key] = await _count_builtin(db, plugin_id, fp, item)
            else:
                assert fp is not None
                cat = cats[str(item["category"])]
                group = item.get("group")
                name = str(cat["count"]) + ("_group" if group not in (None, "") else "")
                st = _statement(fp, name)
                args = (group,) if group not in (None, "") else ()

                async def one(text: str = st.text, a: tuple[Any, ...] = args) -> Any:
                    return await db.fetchrow(text, *a)

                try:
                    got = await _as_plugin(db, plugin_id, one)
                except Exception as exc:  # noqa: BLE001 - the plugin's statement failed
                    raise _Failed(f"error: {type(exc).__name__}: {exc}") from exc
                # a sqlite3.Row and an asyncpg Record both iterate values: name the columns
                names = [str(k) for k in got.keys()] if got else []  # noqa: SIM118
                counted[key] = {k: int(got[k] or 0) for k in names}
            if ctx is not None:
                await ctx.progress("count", n + 1, len(items), force=True)
    except _Failed as f:
        await _fail(db, row, f.code, ran=False)
        return
    await db.execute(
        "UPDATE plugin_data_deletions SET counted = $2, state = 'previewed', previewed_at = $3"
        " WHERE id = $1 AND state = 'counting'",
        row["id"],
        dumps(counted),
        to_ts(db, now()),
    )


Plan = list[tuple[str, Statement | builtin.Step | None]]


def _plan(
    db: Any,
    plugin_id: str,
    fp: firstparty.FirstParty | None,
    cats: Mapping[str, Mapping[str, Any]],
    item: Mapping[str, Any],
) -> tuple[Plan, int]:
    """The item's tables in delete order, each with its statement (None: action records; a
    Step: a built-in category's), and its batch."""
    if item.get("category") == ACTION_RECORDS:
        return [("audit_log", None)], ACTION_BATCH
    if item.get("category") in builtin.BUILTIN:
        try:
            got = builtin.steps(db, plugin_id, dict(item))
        except builtin.Refused as r:
            raise _Failed(r.code) from r
        return [(s.table, s) for s in got], builtin.BATCH
    assert fp is not None
    cat = cats[str(item["category"])]
    grouped = item.get("group") not in (None, "")
    out: Plan = []
    for name in cat.get("delete") or []:
        st = _statement(fp, str(name) + ("_group" if grouped else ""))
        tables = st.writes or st.tables
        if len(tables) != 1:
            raise _Failed("statement_missing")
        out.append((tables[0], st))
    return out, int(cat.get("batch") or DEFAULT_BATCH)


async def _delete(db: Any, row: Mapping[str, Any], ctx: StageContext | None) -> None:
    did = row["id"]
    plugin_id = str(row["plugin_id"])
    if row["state"] == "queued":
        moved = await db.fetchval(
            "UPDATE plugin_data_deletions SET state = 'running'"
            " WHERE id = $1 AND state = 'queued' RETURNING id",
            did,
        )
        if moved is None:
            return  # cancelled meanwhile
    items = list(loads(row["items"]) or [])
    counted = loads(row["counted"]) or {}
    deleted: dict[str, dict[str, int]] = {
        k: dict(v) for k, v in (loads(row["deleted"]) or {}).items()
    }
    cursor = loads(row["cursor"])
    total = sum(int(n) for t in counted.values() for n in t.values())

    def done_units() -> int:
        return sum(int(n) for t in deleted.values() for n in t.values())

    try:
        fp, cats = await _check(db, plugin_id, items)
        start = int(cursor["item"]) if cursor else 0
        for i in range(start, len(items)):
            item = items[i]
            key = item_key(item)
            plan, batch = _plan(db, plugin_id, fp, cats, item)
            resume = cursor if cursor and int(cursor["item"]) == i else None
            if resume is not None and resume.get("table") in [t for t, _ in plan]:
                plan = plan[[t for t, _ in plan].index(resume["table"]) :]
            else:
                resume = None
            group = item.get("group")
            for table, st in plan:
                if resume is not None and resume.get("table") == table:
                    last = resume.get("last_id")
                    last_at: Any = resume.get("last_at")
                    resume = None
                else:
                    last = None
                    last_at = None
                if isinstance(st, builtin.Step):
                    await _run_builtin(
                        db, row, fp, i, key, st, batch, last, deleted, ctx, done_units, total
                    )
                    continue
                # no cursor yet: the first batch includes the type's smallest key
                first = last is None
                if st is None:
                    if last is None:
                        last = 0
                    last_at = (
                        (parse_ts(last_at) if last_at else datetime(1, 1, 1, tzinfo=UTC))
                        if is_pg(db)
                        else (last_at or "")
                    )
                elif first:
                    last = await _pk_min(db, table)
                while True:
                    if ctx is not None:
                        await ctx.check_cancel()
                    n, last, last_at = await _batch(
                        db, did, plugin_id, i, key, table, st, batch, last, last_at, group,
                        deleted, first=first and st is not None,
                    )  # fmt: skip
                    first = False
                    if ctx is not None and n:
                        await ctx.progress("delete", done_units(), total, force=True)
                    if n < batch:
                        break  # keyset order: a short batch was the table's last
            cursor = None
    except _Cancelled:
        await db.execute(
            "UPDATE plugin_data_deletions SET finished_at = COALESCE(finished_at, $2)"
            " WHERE id = $1",
            did,
            to_ts(db, now()),
        )
        await _finished_audit(db, did)
        return
    except _Failed as f:
        await _fail(db, row, f.code, ran=True)
        return
    # a cancel after the last batch leaves the row cancelled: it ended either way
    await db.execute(
        "UPDATE plugin_data_deletions SET state = 'done', cursor = NULL, finished_at = $2"
        " WHERE id = $1 AND state = 'running'",
        did,
        to_ts(db, now()),
    )
    await _finished_audit(db, did)


async def _batch(
    db: Any,
    did: Any,
    plugin_id: str,
    item: int,
    key: str,
    table: str,
    st: Statement | None,
    batch: int,
    last: Any,
    last_at: Any,
    group: Any,
    deleted: dict[str, dict[str, int]],
    *,
    first: bool = False,
) -> tuple[int, Any, Any]:
    """One transaction: up to ``batch`` rows of one table, the totals and the cursor."""
    before = {k: dict(v) for k, v in deleted.items()}
    try:
        async with db.transaction():
            if st is None:
                txid = "txid_current()" if is_pg(db) else "0"
                await db.execute(
                    f"INSERT INTO audit_log_delete_grants (txid, plugin_id) VALUES ({txid}, $1)",
                    plugin_id,
                )
                rows = await db.fetch(action_delete(db), batch, last, plugin_id, last_at)
                await db.execute(
                    f"DELETE FROM audit_log_delete_grants WHERE txid = {txid} AND plugin_id = $1",
                    plugin_id,
                )
            else:
                args: tuple[Any, ...] = (batch, last)
                if group not in (None, ""):
                    args += (group,)
                text = _from_the_start(st.text) if first else st.text
                try:
                    rows = await _as_plugin(
                        db, plugin_id, lambda: db.fetch(text, *args), inside=True
                    )
                except Exception as exc:  # noqa: BLE001 - the plugin's statement failed
                    raise _Failed(f"error: {type(exc).__name__}: {exc}") from exc
            n = len(rows)
            cur: dict[str, Any] = {"item": item, "table": table, "last_id": _key_value(last)}
            if n:
                deleted.setdefault(key, {})
                deleted[key][table] = deleted[key].get(table, 0) + n
                if st is None:
                    top = max(rows, key=lambda r: (parse_ts(r["occurred_at"]), int(r["id"])))
                    last = int(top["id"])
                    last_at = top["occurred_at"]
                else:
                    last = max(rows[k][0] for k in range(n))
                cur["last_id"] = _key_value(last)
            if st is None:
                cur["last_at"] = last_at.isoformat() if isinstance(last_at, datetime) else last_at
            still = await db.fetchval(
                "UPDATE plugin_data_deletions SET deleted = $2, cursor = $3"
                " WHERE id = $1 AND state = 'running' RETURNING id",
                did,
                dumps(deleted),
                dumps(cur),
            )
            if still is None:
                raise _Cancelled
    except BaseException:
        deleted.clear()
        deleted.update(before)
        raise
    return n, last, last_at


async def _save(db: Any, did: Any, deleted: dict[str, dict[str, int]], cur: dict[str, Any]) -> None:
    """The running totals and the cursor, in the caller's transaction; a row no longer
    running (cancelled) rolls that transaction back."""
    still = await db.fetchval(
        "UPDATE plugin_data_deletions SET deleted = $2, cursor = $3"
        " WHERE id = $1 AND state = 'running' RETURNING id",
        did,
        dumps(deleted),
        dumps(cur),
    )
    if still is None:
        raise _Cancelled


async def _run_builtin(
    db: Any,
    row: Mapping[str, Any],
    fp: firstparty.FirstParty | None,
    item: int,
    key: str,
    step: builtin.Step,
    batch: int,
    last: Any,
    deleted: dict[str, dict[str, int]],
    ctx: StageContext | None,
    done_units: Callable[[], int],
    total: int,
) -> None:
    """One table of a built-in item, as the worker: batches of ``batch`` rows (files: of
    ``FILES_BATCH`` files, after the last path done), each with the totals and the cursor
    in its own transaction; settings in one."""
    did = row["id"]
    plugin_id = str(row["plugin_id"])

    async def one(work: Callable[[], Awaitable[int]], cur_last: Any = None) -> int:
        before = {k: dict(v) for k, v in deleted.items()}
        try:
            async with db.transaction():
                n = await work()
                if n:
                    deleted.setdefault(key, {})
                    deleted[key][step.table] = deleted[key].get(step.table, 0) + n
                await _save(
                    db, did, deleted, {"item": item, "table": step.table, "last_id": cur_last}
                )
        except BaseException:
            deleted.clear()
            deleted.update(before)
            raise
        if ctx is not None and n:
            await ctx.progress("delete", done_units(), total, force=True)
        return n

    if step.kind == "settings":
        if ctx is not None:
            await ctx.check_cancel()
        await one(lambda: builtin.reset_settings(db, plugin_id, fp, str(row["requested_by"])))
        return
    if step.kind == "files":
        root = builtin.artifacts_root(plugin_id)
        files = [f for f in builtin.list_files(root) if last is None or f.rel > str(last)]
        for start in range(0, len(files), builtin.FILES_BATCH):
            chunk = files[start : start + builtin.FILES_BATCH]
            if ctx is not None:
                await ctx.check_cancel()
            gone = await builtin.unused(db, chunk)

            done = chunk[-1].rel

            async def work(gone: list[builtin.File] = gone, done: str = done) -> int:
                # the cancel check first (the cursor's update, in this transaction), then the
                # files: a crash before the commit leaves the record short, never over
                await _save(db, did, deleted, {"item": item, "table": "files", "last_id": done})
                n = 0
                for f in gone:
                    with contextlib.suppress(FileNotFoundError):
                        os.remove(f.path)
                        n += 1
                return n

            await one(work, done)
        builtin.prune(root)
        return
    sql = builtin.delete_sql(db, step)
    while True:
        if ctx is not None:
            await ctx.check_cancel()

        async def page() -> int:
            return len(await db.fetch(sql, batch, *step.args))

        n = await one(page)
        if n < batch:
            return


async def drain(db: Any, ctx: StageContext | None = None) -> int:
    """Every waiting deletion, oldest first; the number handled. A row asked for while one
    ran is found by the next look, which runs until none waits."""
    handled = 0
    while True:
        row = await db.fetchrow(
            "SELECT * FROM plugin_data_deletions WHERE state IN ('counting', 'queued', 'running')"
            " ORDER BY requested_at, id LIMIT 1"
        )
        if row is None:
            return handled
        if row["state"] == "counting":
            await _count(db, row, ctx)
        else:
            await _delete(db, row, ctx)
        handled += 1


async def run(db: Any, job: Job, ctx: StageContext) -> StageResult:
    n = await drain(db, ctx)
    return StageResult(
        output_hash=canonical_hash(["plugin_data_delete", job.id, n]),
        summary={"deletions": n},
    )


IMPL = StageImpl(run=run)
