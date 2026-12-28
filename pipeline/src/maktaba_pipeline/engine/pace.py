"""When background work runs: any time, or only while nobody is watching (story 54.54).

An admin sets it for every background part at once and for each on its own
(``app_settings`` :data:`KEY`, ``{"all": "any"|"quiet", "parts": {<component id>: ...}}``;
the API writes it, ``api/internal/runwhen`` reads it the same way). A part's own choice wins
over the one for all.

- Only a part the catalog works out to be **background** can wait (``response_of``: what
  starts it, and where its result goes), and never one that must always run (``core.*``).
  What a person waits on, and what feeds live TV, always runs.
- **Quiet** is nobody having watched a video or live TV for :data:`QUIET_AFTER_S`. A viewer
  who paused for longer is not watching. One whose viewing is not recorded (a tuner, tracking
  off) counts only while they watch: nothing is kept of them to count from.
- While somebody watches, a waiting part starts nothing new. What runs is not cut, and a job
  a person asked for (``URGENT_PRIORITY`` or better: Process now, Run now) still goes.

The jobs stay pending: the claim passes them over, so nothing is given back or retried.
"""

from __future__ import annotations

import re
import time
from collections.abc import Mapping, Sequence
from datetime import timedelta
from typing import Any

from ..log import get_logger
from .sql import is_pg, loads, now, to_ts

__all__ = ["ANY", "KEY", "QUIET", "QUIET_AFTER_S", "Pace", "held_stages", "someone_watching"]

_log = get_logger()

KEY = "plugins.run_when"
ANY = "any"
QUIET = "quiet"
#: how long after the last viewing the home counts as quiet
QUIET_AFTER_S = 600.0
#: how long one answer is used: the claim loop asks at every pass
FRESH_S = 15.0

#: a plugin's own migrate queue (plugins/loader.py MIGRATE), not a stage of its manifest
#: whose name only ends the same
_MIGRATE = re.compile(r"p_[^_]+__migrate")

_WATCHING_PG = """
SELECT EXISTS (SELECT 1 FROM playback_state WHERE updated_at > $1)
    OR EXISTS (SELECT 1 FROM tv_watch_sessions WHERE last_seen_at > $1)
    OR EXISTS (SELECT 1 FROM channel_runtime WHERE viewer_count > 0 AND last_segment_at > $1)
"""
_WATCHING_SQLITE = """
SELECT EXISTS (SELECT 1 FROM playback_state WHERE datetime(updated_at) > datetime($1))
    OR EXISTS (SELECT 1 FROM tv_watch_sessions WHERE datetime(last_seen_at) > datetime($1))
    OR EXISTS (SELECT 1 FROM channel_runtime
                WHERE viewer_count > 0 AND datetime(last_segment_at) > datetime($1))
"""


async def someone_watching(db: Any) -> bool:
    """Whether anybody watched a video or live TV in the last :data:`QUIET_AFTER_S`. The
    channels' own viewer counts cover people whose viewing is not recorded, while they watch.
    Marking a video as watched counts too: somebody is there."""
    since = to_ts(db, now() - timedelta(seconds=QUIET_AFTER_S))
    return bool(await db.fetchval(_WATCHING_PG if is_pg(db) else _WATCHING_SQLITE, since))


def _component(stage: str, plugins: Mapping[str, str]) -> str:
    """The component whose choice counts for ``stage`` ("": it never waits)."""
    from ..components import catalog  # noqa: PLC0415  (the catalog imports the engine)

    if _MIGRATE.fullmatch(stage):  # a plugin cannot work before it
        return ""
    if stage in plugins:
        return catalog.PLUGIN_PREFIX + plugins[stage]
    comp = catalog.default().by_stage(stage)
    if comp is None or not comp.switchable or comp.response != "background":
        return ""
    return comp.id


async def held_stages(db: Any, stages: Sequence[str]) -> list[str]:
    """Those of ``stages`` that start nothing new now."""
    raw = await db.fetchval("SELECT value FROM app_settings WHERE key = $1", KEY)
    doc = loads(raw) if raw is not None else None
    if not isinstance(doc, dict):
        return []
    every = doc.get("all")
    parts = doc.get("parts")
    parts = parts if isinstance(parts, dict) else {}
    if every != QUIET and QUIET not in parts.values():
        return []
    plugins = {
        str(r["stage"]): str(r["extension"]).removeprefix("plugin:")
        for r in await db.fetch(
            "SELECT stage, extension FROM job_stages WHERE extension LIKE 'plugin:%'"
        )
    }
    held = [s for s in stages if (c := _component(s, plugins)) and parts.get(c, every) == QUIET]
    return held if held and await someone_watching(db) else []


class Pace:
    """:func:`held_stages` for a claim loop, asked at most every :data:`FRESH_S`."""

    def __init__(self) -> None:
        self._at = float("-inf")
        self._for: tuple[str, ...] = ()
        self._held: list[str] = []

    async def held(self, db: Any, stages: Sequence[str]) -> list[str]:
        key = tuple(stages)
        if key != self._for or time.monotonic() - self._at >= FRESH_S:
            try:
                held = await held_stages(db, key)
            except Exception as exc:  # it never stops the queue
                _log.warning("run_when_unread", error=f"{type(exc).__name__}: {exc}"[:200])
                held = []
            if held != self._held:
                _log.info("run_when", waiting=held)
            self._at, self._for, self._held = time.monotonic(), key, held
        return self._held
