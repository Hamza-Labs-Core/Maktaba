"""Play a channel source in the configured order and resume it across top-ups."""

from __future__ import annotations

import hashlib
import json
import random
from datetime import datetime, timedelta
from typing import Any

from ..base import ChannelDef, ContentItem, PlanItem

__all__ = ["MarathonPlanner"]

_MAX_ITEMS = 100_000


def _episode_key(c: ContentItem) -> tuple[int, int, str]:
    """Sort key: (season, episode, title). ``None`` sorts last so
    unnumbered specials trail the numbered run deterministically."""
    s = c.season if c.season is not None else 1 << 30
    e = c.episode if c.episode is not None else 1 << 30
    return (s, e, c.title)


class MarathonPlanner:
    def __init__(self, channel: ChannelDef, *, cursor: dict[str, Any] | None = None) -> None:
        self.channel = channel
        cursor = cursor or {}
        config = channel.mode_config
        source = config.get("source") or {}
        default = "manual" if source.get("type") in ("videos", "collection", "library") else "aired"
        self._ordering = config.get("order", default)
        # An edited lineup starts at the beginning, even if the previous one
        # reached its non-looping end. Ignore the editor's cached names.
        selection = {
            k: source[k]
            for k in ("type", "video_ids", "collection_id", "library_id", "series_id")
            if k in source
        }
        identity = (self._ordering, selection or config.get("series_id") or str(channel.library_id))
        self._queue = hashlib.sha256(json.dumps(identity, sort_keys=True).encode()).hexdigest()
        self._idx = (
            int(cursor.get("idx", 0)) if cursor.get("queue", self._queue) == self._queue else 0
        )
        self._loop = bool(config.get("loop", True))

    def _order(self, content: list[ContentItem]) -> list[ContentItem]:
        order = self._ordering
        if order == "manual":
            return content
        if order == "shuffle":
            queue = content.copy()
            random.Random(str(self.channel.id)).shuffle(queue)
            return queue
        if order == "newest":

            def newest(c: ContentItem) -> float:
                when = c.published_at or c.created_at
                return when.timestamp() if when else float("-inf")

            return sorted(content, key=newest, reverse=True)
        if order == "filename":
            return sorted(content, key=lambda c: c.title)
        return sorted(content, key=_episode_key)

    def plan(
        self, content: list[ContentItem], *, start_at: datetime, until: datetime
    ) -> list[PlanItem]:
        episodes = [c for c in self._order(content) if c.duration_ms > 0]
        if not episodes or (not self._loop and self._idx >= len(episodes)):
            return []
        horizon_ms = int((until - start_at) / timedelta(milliseconds=1))
        out: list[PlanItem] = []
        acc = 0
        i = self._idx % len(episodes)
        guard = 0
        while acc < horizon_ms and guard < _MAX_ITEMS:
            guard += 1
            ep = episodes[i]
            out.append(
                PlanItem(
                    video_id=ep.video_id,
                    duration_ms=ep.duration_ms,
                    offset_ms=0,
                    snapshot=ep.to_snapshot(),
                )
            )
            acc += ep.duration_ms
            i += 1
            if i >= len(episodes):
                if not self._loop:
                    break  # tail padded by the packer
                i = 0
        self._idx = i
        return out

    def export_state(self) -> dict[str, Any]:
        return {"idx": self._idx, "queue": self._queue}
