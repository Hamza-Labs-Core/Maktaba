"""The built-in categories every plugin has (Epic 62, story 62.06; README §6.4), as the
``plugin_data_delete`` stage counts and deletes them.

They are the core's own rows about a plugin, third-party ones included, so they run as the
worker (core SQL, never a plugin's statement), whether the plugin is on, off or removed:

- ``stored_data``: ``plugin_data`` (all of it, one subject kind, or one key of a kind);
- ``files``: the plugin's files under ``<data>/plugins/artifacts/<id>`` that no live row
  uses (a video's poster, a subtitle file not deleted); a used file goes only with undoing
  the change that made it;
- ``suggestions``: ``plugin_suggestions``, open or decided;
- ``writes``: the records of ``plugin_writes`` already undone or changed since by someone
  else (an undo is the API's revert, never this stage; a revertible write's record stays);
- ``health``: ``plugin_invocations`` (but a live job's token), ``plugin_compute_usage``,
  ``plugin_write_lineage``, ``plugin_health``;
- ``settings``: the plugin's declared sections reset to their defaults (a first-party
  plugin's ``[trusted] settings`` as ``rules.<section>``, any other's ``plugins.<id>``): the
  same keys, lock and audit row as the components service's ResetSettings;
- ``grants``: ``plugin_grants``, only once the plugin is removed.

``action_records`` stays in the stage itself (story 62.05).
"""

from __future__ import annotations

import contextlib
import importlib.resources
import os
import uuid
from collections.abc import Iterable
from dataclasses import dataclass, field
from functools import cache
from pathlib import Path
from typing import Any

from ..sql import dumps, is_pg, loads, now, to_ts

STORED_DATA = "stored_data"
FILES = "files"
SUGGESTIONS = "suggestions"
WRITES = "writes"
HEALTH = "health"
SETTINGS = "settings"
GRANTS = "grants"
ACTION_RECORDS = "action_records"

#: every built-in category (the action records are the stage's own)
BUILTIN = frozenset(
    {STORED_DATA, FILES, SUGGESTIONS, WRITES, HEALTH, SETTINGS, GRANTS, ACTION_RECORDS}
)
#: rows per transaction of a built-in table; files per transaction
BATCH = 5000
FILES_BATCH = 500
HEALTH_TABLES = (
    "plugin_invocations",
    "plugin_compute_usage",
    "plugin_write_lineage",
    "plugin_health",
)
#: the settings' audit (the components service's store.AuditCategory, AuditSettingsReset)
AUDIT_CATEGORY = "components"
AUDIT_RESET = "settings.reset"


class Refused(Exception):
    """An item this deletion cannot run (its code is the deletion's error)."""

    def __init__(self, code: str) -> None:
        super().__init__(code)
        self.code = code


@dataclass(frozen=True)
class Step:
    """One table of a built-in item: ``sql`` (a filtered, paged delete over the alias ``w``,
    its parameters written ``{0}``, ``{1}``…), ``files`` or ``settings``."""

    kind: str
    table: str
    where: str = ""
    args: tuple[Any, ...] = field(default=())

    def filter(self, first: int) -> str:
        """The filter with its parameters numbered from ``$first``."""
        return self.where.format(*[f"${first + n}" for n in range(len(self.args))])


@cache
def revertible_sql() -> str:
    """Whether the write ``w`` is still revertible (shared/plugins/write_revertible.sql,
    the test the API's revert makes): one Postgres boolean expression."""
    raw = (
        importlib.resources.files("maktaba_pipeline.plugins")
        .joinpath("data", "write_revertible.sql")
        .read_text()
    )
    body = [ln for ln in raw.splitlines() if ln.strip() and not ln.strip().startswith("--")]
    return "(" + "\n".join(body) + ")"


def _changed(db: Any) -> str:
    # SQLite homes run no plugin that writes (the plugin API serves Postgres): a write not
    # undone counts as changed there, as the API counts it
    if not is_pg(db):
        return "w.reverted_at IS NULL"
    return f"(w.reverted_at IS NULL AND NOT {revertible_sql()})"


def steps(db: Any, plugin_id: str, item: dict[str, Any]) -> list[Step]:
    """The item's tables in delete order."""
    cat = str(item.get("category"))
    group = item.get("group") or None
    if cat == STORED_DATA:
        if group is None:
            return [Step("sql", "plugin_data", "w.plugin_id = {0}", (plugin_id,))]
        g = str(group)
        if g.startswith("kind:"):
            return [
                Step(
                    "sql",
                    "plugin_data",
                    "w.plugin_id = {0} AND w.subject_kind = {1}",
                    (plugin_id, g[5:]),
                )
            ]
        if g.startswith("key:") and ":" in g[4:]:
            kind, key = g[4:].split(":", 1)
            return [
                Step(
                    "sql",
                    "plugin_data",
                    "w.plugin_id = {0} AND w.subject_kind = {1} AND w.key = {2}",
                    (plugin_id, kind, key),
                )
            ]
        raise Refused("group_unknown")
    if cat == SUGGESTIONS:
        where = {
            None: "w.plugin_id = {0}",
            "open": "w.plugin_id = {0} AND w.status = 'open'",
            "decided": "w.plugin_id = {0} AND w.status <> 'open'",
        }.get(group)
        if where is None:
            raise Refused("group_unknown")
        return [Step("sql", "plugin_suggestions", where, (plugin_id,))]
    if cat == WRITES:
        # the expression's own braces ('{}') kept through Step.filter's format
        changed = _changed(db).replace("{", "{{").replace("}", "}}")
        where = {
            None: "w.plugin_id = {0} AND (w.reverted_at IS NOT NULL OR " + changed + ")",
            "undone": "w.plugin_id = {0} AND w.reverted_at IS NOT NULL",
            "changed": "w.plugin_id = {0} AND " + changed,
        }.get(group)
        if where is None:
            raise Refused("group_unknown")
        return [Step("sql", "plugin_writes", where, (plugin_id,))]
    if group is not None and not (cat == FILES and group == "unused"):
        raise Refused("group_unknown")
    if cat == HEALTH:
        return [
            # a job still running keeps its token
            Step(
                "sql",
                "plugin_invocations",
                "w.plugin_id = {0} AND (w.ended_at IS NOT NULL OR w.exp < {1})",
                (plugin_id, to_ts(db, now())),
            ),
            Step("sql", "plugin_compute_usage", "w.plugin_id = {0}", (plugin_id,)),
            Step("sql", "plugin_write_lineage", "w.plugin_id = {0}", (plugin_id,)),
            Step("sql", "plugin_health", "w.plugin_id = {0}", (plugin_id,)),
        ]
    if cat == GRANTS:
        return [Step("sql", "plugin_grants", "w.plugin_id = {0}", (plugin_id,))]
    if cat == FILES:
        return [Step("files", "files")]
    if cat == SETTINGS:
        return [Step("settings", "app_settings")]
    raise Refused("category_unknown")


def delete_sql(db: Any, step: Step) -> str:
    """One page of the step's rows: ``$1`` rows at most, by the row's physical address
    (``ctid`` on Postgres, ``rowid`` on SQLite), so every table pages alike whatever its key;
    the rows a page deletes are gone, so the next page starts again from the filter."""
    where = step.filter(2)
    if is_pg(db):
        return (
            f"DELETE FROM {step.table} WHERE ctid = ANY(ARRAY("
            f"SELECT w.ctid FROM {step.table} w WHERE {where} LIMIT $1)) RETURNING 1"
        )
    return (
        f"DELETE FROM {step.table} WHERE rowid IN ("
        f"SELECT w.rowid FROM {step.table} w WHERE {where} LIMIT $1) RETURNING 1"
    )


async def count_sql(db: Any, step: Step) -> int:
    return int(
        await db.fetchval(f"SELECT count(*) FROM {step.table} w WHERE {step.filter(1)}", *step.args)
        or 0
    )


async def installed(db: Any, plugin_id: str, component: str) -> bool:
    """Whether the plugin is still installed: its plugin_installs row with its component's
    want not absent (a removal sets the want to absent and keeps the row), or (a Maktaba
    plugin) its component's want not absent. Mirrors inventory.Installed in the API."""
    if await db.fetchval("SELECT 1 FROM plugin_installs WHERE plugin_id = $1", plugin_id):
        want = await db.fetchval("SELECT want FROM components WHERE id = $1", "plugin." + plugin_id)
        return want is None or str(want) != "absent"
    if component:
        want = await db.fetchval("SELECT want FROM components WHERE id = $1", component)
        return want is not None and str(want) != "absent"
    return False


# ---- files -------------------------------------------------------------------------------


def data_dir() -> Path:
    """The data folder (``MAKTABA_DATA_DIR``, which maktaba-server sets for every process;
    else the API's own default)."""
    env = (os.environ.get("MAKTABA_DATA_DIR") or "").strip()
    if env:
        return Path(env)
    if hasattr(os, "geteuid") and os.geteuid() == 0:
        return Path("/var/lib/maktaba")
    xdg = os.environ.get("XDG_DATA_HOME", "")
    if xdg and os.path.isabs(xdg):
        return Path(xdg) / "maktaba"
    home = os.path.expanduser("~")
    if home and home != "~":
        return Path(home) / ".local" / "share" / "maktaba"
    return Path("/var/lib/maktaba")


def id_ok(plugin_id: str) -> bool:
    return (
        bool(plugin_id)
        and "/" not in plugin_id
        and "\\" not in plugin_id
        and ".." not in plugin_id
        and not plugin_id.startswith(".")
    )


def artifacts_root(plugin_id: str) -> Path | None:
    if not id_ok(plugin_id):
        return None
    return data_dir() / "plugins" / "artifacts" / plugin_id


@dataclass(frozen=True)
class File:
    rel: str
    path: str
    video: str
    size: int


def list_files(root: Path | None) -> list[File]:
    """The plugin's files, sorted by their path under its folder."""
    out: list[File] = []
    if root is None or not root.is_dir():
        return out
    for dirpath, _dirs, names in os.walk(root):
        for name in names:
            p = Path(dirpath) / name
            if not p.is_file() or p.is_symlink():
                continue
            rel = p.relative_to(root).as_posix()
            with contextlib.suppress(OSError):
                out.append(File(rel, str(p), rel.split("/", 1)[0], p.stat().st_size))
    out.sort(key=lambda f: f.rel)
    return out


def _uuid(s: str) -> bool:
    try:
        uuid.UUID(s)
    except ValueError:
        return False
    return True


async def live_paths(db: Any, videos: Iterable[str]) -> set[str]:
    """The paths these videos' live rows use: a poster, a subtitle file not deleted."""
    ids = sorted({v for v in videos if _uuid(v)})
    if not ids:
        return set()
    if is_pg(db):
        rows = await db.fetch(
            "SELECT poster_path AS p FROM videos WHERE id = ANY($1::uuid[]) AND poster_path"
            " IS NOT NULL UNION ALL SELECT path FROM subtitle_files"
            " WHERE video_id = ANY($1::uuid[]) AND deleted_at IS NULL",
            ids,
        )
    else:
        rows = await db.fetch(
            "SELECT poster_path AS p FROM videos WHERE id IN (SELECT value FROM json_each($1))"
            " AND poster_path IS NOT NULL UNION ALL SELECT path FROM subtitle_files"
            " WHERE video_id IN (SELECT value FROM json_each($1)) AND deleted_at IS NULL",
            dumps(ids),
        )
    return {str(r[0]) for r in rows}


async def unused(db: Any, files: list[File]) -> list[File]:
    used = await live_paths(db, (f.video for f in files))
    return [f for f in files if f.path not in used]


async def count_unused(db: Any, plugin_id: str) -> int:
    files = list_files(artifacts_root(plugin_id))
    n = 0
    for start in range(0, len(files), FILES_BATCH):
        n += len(await unused(db, files[start : start + FILES_BATCH]))
    return n


def prune(root: Path | None) -> None:
    """The plugin's folders left empty, deepest first (its own folder too)."""
    if root is None or not root.is_dir():
        return
    for dirpath, _dirs, _names in sorted(os.walk(root), key=lambda t: -len(t[0])):
        with contextlib.suppress(OSError):
            os.rmdir(dirpath)


# ---- settings ----------------------------------------------------------------------------


@dataclass(frozen=True)
class Section:
    section: str
    key: str
    version_key: str


def sections(plugin_id: str, fp: Any) -> list[Section]:
    """The plugin's declared settings sections: a first-party plugin's ``[trusted]
    settings``, any other's ``plugins.<id>`` (the API's inventory.SettingsSections)."""
    if fp is not None:
        return [
            Section(f"rules.{s}", f"rules.{s}", f"rules_version.{s}")
            for s in fp.trusted.get("settings") or []
        ]
    return [Section(f"plugins.{plugin_id}", f"plugins.{plugin_id}", f"plugins_version.{plugin_id}")]


def _changed_count(value: Any) -> int:
    v = loads(value)
    if isinstance(v, dict):
        return len(v)
    return 0 if v is None else 1


async def count_settings(db: Any, plugin_id: str, fp: Any) -> int:
    n = 0
    for s in sections(plugin_id, fp):
        n += _changed_count(
            await db.fetchval("SELECT value FROM app_settings WHERE key = $1", s.key)
        )
    return n


async def reset_settings(db: Any, plugin_id: str, fp: Any, actor: str) -> int:
    """Each declared section back to its defaults, in the caller's transaction: the value
    and version keys deleted under the lock PATCH /api/rules/{section} takes, one
    ``settings.reset`` audit row per section that had either (the components service's
    ResetSettings for exactly these keys). It answers how many settings it reset."""
    component = (fp.component if fp is not None else "") or f"plugin.{plugin_id}"
    n = 0
    for s in sections(plugin_id, fp):
        if is_pg(db):
            await db.execute("SELECT pg_advisory_xact_lock(hashtext($1))", s.key)
        value = await db.fetchval("SELECT value FROM app_settings WHERE key = $1", s.key)
        version = await db.fetchval("SELECT value FROM app_settings WHERE key = $1", s.version_key)
        if value is None and version is None:
            continue
        n += _changed_count(value)
        await db.execute(
            "DELETE FROM app_settings WHERE key = $1 OR key = $2", s.key, s.version_key
        )
        payload = {
            "before": {"section": s.section, "value": loads(value), "version": loads(version)},
            "after": None,
            "by": "plugin data",
            "section": s.section,
        }
        await db.execute(
            "INSERT INTO audit_log (category, action, actor_user_id, target_id, target_kind,"
            " actor_source, payload) VALUES ($1, $2, (SELECT id FROM users WHERE id = $3),"
            " $4, 'component', 'admin', $5)",
            AUDIT_CATEGORY,
            AUDIT_RESET,
            actor,
            component,
            dumps(payload),
        )
    return n
