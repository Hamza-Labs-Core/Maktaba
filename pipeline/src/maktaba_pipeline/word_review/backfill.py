"""A library's ``word_check`` backfill jobs not started yet, cancelled (Epic 52, story 52.6 §7).

The planning job of ``word_check`` cancels them when the backfill is off. Only the queue
engine writes the queue (README §15.3): in ``tv.maktaba.review``'s runner (Epic 62, story
62.07) the worker does it, for the job's own library only, as the relayed
``cancel_backfill`` (:mod:`maktaba_pipeline.plugins.native`).
"""

from __future__ import annotations

from typing import Any

from ..engine.sql import is_pg, now, to_ts, uid

__all__ = ["cancel_backfill"]


async def cancel_backfill(db: Any, library_id: Any) -> int:
    """The library's backfill jobs not started yet, cancelled: how many."""
    relay = getattr(db, "engine_relay", None)
    if relay is not None:
        return int(await relay.ask("cancel_backfill", library_id=str(library_id)) or 0)
    is_backfill = (
        "(payload ->> 'backfill') = 'true'"
        if is_pg(db)
        else "json_extract(payload, '$.backfill') = 1"
    )
    rows = await db.fetch(
        "SELECT id FROM processing_jobs WHERE stage = 'word_check' AND library_id = $1"
        f" AND state IN ('pending', 'paused') AND {is_backfill}",
        uid(library_id),
    )
    for r in rows:
        await db.execute(
            "UPDATE processing_jobs SET state = 'cancelled', finished_at = $2"
            " WHERE id = $1 AND state IN ('pending', 'paused')",
            r["id"],
            to_ts(db, now()),
        )
    return len(rows)
