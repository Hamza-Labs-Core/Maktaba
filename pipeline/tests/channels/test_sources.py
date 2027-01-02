"""Channel and slot sources against the migrated catalog."""

from datetime import timedelta
from types import SimpleNamespace
from uuid import uuid4

import pytest

from maktaba_pipeline.channels.base import ChannelMode
from maktaba_pipeline.channels.planner.marathon import MarathonPlanner
from maktaba_pipeline.channels.planner.schedule import SchedulePlanner
from maktaba_pipeline.channels.repo import SqlRepo
from maktaba_pipeline.engine.sql import dumps, to_ts
from maktaba_pipeline.plugins import native
from maktaba_pipeline.runtime import Database
from tests.engine.factory import make_library, make_video

from .helpers import dt, mk_channel

pytestmark = pytest.mark.asyncio


async def test_explicit_sources_and_slot_queues(db: Database) -> None:
    lib = await make_library(db)
    other = await make_library(db)
    a = await make_video(db, lib, title="A")
    b = await make_video(db, lib, title="B")
    c = await make_video(db, other, title="C")
    gone = await make_video(db, lib)
    await db.execute("UPDATE videos SET deleted_at = created_at WHERE id = $1", str(gone))
    empty = await make_video(db, lib, duration=0)
    await make_video(db, lib, duration=None)
    repo = SqlRepo(db)
    ids = [str(x) for x in [b, gone, a, empty, b, uuid4()]]
    picks = {"type": "videos", "video_ids": ids}
    library = {"type": "library", "library_id": str(lib)}
    ch = mk_channel(
        ChannelMode.MARATHON,
        mode_config={"source": picks, "series_id": str(uuid4()), "order": "manual", "loop": False},
    )
    content = await repo.resolve_content(ch)
    assert [x.video_id for x in content] == [b, a, b]
    now = dt("2026-04-01")
    planner = MarathonPlanner(ch)
    assert [
        x.video_id for x in planner.plan(content, start_at=now, until=now + timedelta(hours=2))
    ] == [b, a, b]
    assert not MarathonPlanner(ch, cursor=planner.export_state()).plan(
        content, start_at=now, until=now + timedelta(hours=1)
    )
    edited = mk_channel(
        ChannelMode.MARATHON,
        mode_config={"source": {"type": "videos", "video_ids": [str(b), str(a)]}, "loop": False},
    )
    assert [
        x.video_id
        for x in MarathonPlanner(edited, cursor=planner.export_state()).plan(
            content[:2], start_at=now, until=now + timedelta(hours=1)
        )
    ] == [b, a]
    ch.mode_config["order"] = "shuffle"
    assert MarathonPlanner(ch)._order(content) == MarathonPlanner(ch)._order(content)
    assert [x.video_id for x in content] == [b, a, b]
    ch.mode_config["source"] = library
    assert [x.video_id for x in await repo.resolve_content(ch)] == [a, b]
    default = mk_channel(ChannelMode.SMART_MIX, library_id=other)
    assert [x.video_id for x in await repo.resolve_content(default)] == [c]
    slots = [
        {"source": s}
        for s in (
            library,
            picks,
            {**picks, "order": "shuffle"},
            {**library, "order": "shuffle"},
            {"type": "videos", "video_ids": []},
        )
    ]
    grid = mk_channel(ChannelMode.SCHEDULE, mode_config={"slots": slots})
    queues = await repo.resolve_slot_content(grid)
    assert queues is not None and queues == await repo.resolve_slot_content(grid)
    assert [x.video_id for x in queues[0] or []] == [a, b]
    assert queues[1] == content
    assert sorted(x.video_id for x in queues[2] or []) == sorted([b, b, a])
    assert sorted(x.video_id for x in queues[3] or []) == sorted([a, b])
    assert queues[4] == []
    schedule = SchedulePlanner(grid)
    assert schedule._queue_key(0) == schedule._queue_key(3) == f"library:{lib}"
    assert schedule._queue_key(1) != schedule._queue_key(2)


async def test_series_metadata_collection_order_and_newest(db: Database) -> None:
    lib = await make_library(db)
    a = await make_video(db, lib, title="A")
    b = await make_video(db, lib, title="B")
    await make_video(db, lib, title="Unrelated")
    sid, cid = str(uuid4()), str(uuid4())
    await db.execute(
        "INSERT INTO series (id,library_id,name) VALUES ($1,$2,'Series')", sid, str(lib)
    )
    await db.execute(
        "INSERT INTO collections (id,library_id,name) VALUES ($1,$2,'List')", cid, str(lib)
    )
    for n, vid in enumerate([a, b]):
        await db.execute(
            "INSERT INTO series_episodes (series_id, video_id, season, episode, episode_override)"
            " VALUES ($1,$2,1,$3,$4)",
            sid,
            str(vid),
            n + 1,
            2 - n,
        )
        await db.execute(
            "INSERT INTO collection_items (collection_id, video_id, position) VALUES ($1,$2,$3)",
            cid,
            str(vid),
            n + 1,
        )
    await db.execute(
        "UPDATE videos SET published_at = $1 WHERE id = $2", to_ts(db, dt("2020-01-01")), str(b)
    )
    repo = SqlRepo(db)
    ch = mk_channel(
        ChannelMode.MARATHON, library_id=lib, mode_config={"series_id": sid, "order": "newest"}
    )
    content = await repo.resolve_content(ch)
    assert [(x.video_id, str(x.series_id), x.season, x.episode) for x in content] == [
        (b, sid, 1, 1),
        (a, sid, 1, 2),
    ]
    assert [x.video_id for x in MarathonPlanner(ch)._order(content)] == [a, b]
    ch.mode_config["source"] = {"type": "series", "series_id": sid}
    assert await repo.resolve_content(ch) == content
    ch.mode_config["source"] = {"type": "collection", "collection_id": cid}
    assert [x.video_id for x in await repo.resolve_content(ch)] == [a, b]


async def test_filter_and_smart_collections(db: Database) -> None:
    lib = await make_library(db)
    a = await make_video(db, lib, title="First", duration=600)
    b = await make_video(db, lib, title="Next", duration=3000)
    tag = str(uuid4())
    await db.execute("INSERT INTO tags (id,name,name_norm) VALUES ($1,'Nature','nature')", tag)
    for v in [a, b]:
        await db.execute("UPDATE videos SET detected_language = 'ar' WHERE id = $1", str(v))
        await db.execute(
            "INSERT INTO speakers (id,video_id,name) VALUES ($1,$2,'Salim')", str(uuid4()), str(v)
        )
        await db.execute("INSERT INTO video_tags (video_id,tag_id) VALUES ($1,$2)", str(v), tag)
    f = {
        "speaker": "Salim",
        "language": "ar",
        "topic": "Nature",
        "min_minutes": 10,
        "max_minutes": 10,
    }
    ch = mk_channel(ChannelMode.SHUFFLE, library_id=lib, mode_config={"filter": f})
    repo = SqlRepo(db)
    content = await repo.resolve_content(ch)
    assert [x.video_id for x in content] == [a]
    for k, value in [
        ("library_id", str(uuid4())),
        ("speaker", "Other"),
        ("language", "en"),
        ("topic", "Science"),
        ("min_minutes", 11),
        ("max_minutes", 9),
    ]:
        assert await repo._filter_items({**f, k: value}) == []
    await db.execute(
        "INSERT INTO video_topic_tags (video_id,tag,score) VALUES ($1,'Forest',1)", str(b)
    )
    assert [x.video_id for x in await repo._filter_items({"topic": "forest"})] == [b]
    slot = {"source": {"type": "filter", "filter": {**f, "library_id": str(lib)}}}
    assert await repo.resolve_slot_content(
        mk_channel(ChannelMode.SCHEDULE, mode_config={"slots": [slot]})
    ) == [content]
    for query, expected in [
        ({"filters": {"tag": tag, "duration": "short", "speaker": "Salim"}}, [a]),
        ({"language": ["ar"], "tag": ["nature"], "order_by": "title"}, [a, b]),
        ({"filters": {"watched": "yes"}}, []),
    ]:
        cid = str(uuid4())
        await db.execute(
            "INSERT INTO collections (id, library_id, name, is_smart, smart_query)"
            " VALUES ($1,$2,$3,true,$4)",
            cid,
            str(lib),
            cid,
            dumps(query),
        )
        ch.mode_config["source"] = {"type": "collection", "collection_id": cid}
        assert [x.video_id for x in await repo.resolve_content(ch)] == expected


async def test_dynamic_sources_require_tv_catalog_jobs() -> None:
    for plugin, stage, kind in [
        ("other", "tv_stage", "catalog"),
        ("tv.maktaba.livetv-slots", "tv_swap", "catalog"),
        ("tv.maktaba.livetv-slots", "tv_stage", "video"),
    ]:
        ctx = SimpleNamespace(job=SimpleNamespace(stage=stage, subject=SimpleNamespace(kind=kind)))
        with pytest.raises(native.EnqueueRefused, match="plugin_scope"):
            await native.engine_handler(None, ctx, plugin)("tv_source_ids", {})
