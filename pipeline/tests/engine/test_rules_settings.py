"""Rules as settings in Maktaba: stages read ``app_settings`` ``rules.<section>``, a bad
stored value is skipped (its default applies), a changed rule re-runs what it affects,
and the schema the API serves matches the code."""

from __future__ import annotations

import json
from pathlib import Path
from typing import Any

import pytest
from maktaba_fp_classify.stages import clip_groups, promo_links
from maktaba_fp_livetv.stages import plan_channels

from maktaba_pipeline import rules, settings
from maktaba_pipeline.engine.graph import Subject
from maktaba_pipeline.engine.sql import dumps, now, to_ts
from maktaba_pipeline.engine.stages import _detect as detect
from maktaba_pipeline.runtime import Database
from tests.engine.factory import make_library

SCHEMA = Path(__file__).resolve().parents[3] / "api/internal/handlers/rules/schema.json"


async def _set(db: Any, section: str, value: dict[str, Any]) -> None:
    await db.execute(
        "INSERT INTO app_settings (key, value, updated_at) VALUES ($1, $2, $3)"
        " ON CONFLICT (key) DO UPDATE SET value = excluded.value",
        f"rules.{section}",
        dumps(value),
        to_ts(db, now()),
    )


@pytest.mark.asyncio
async def test_no_stored_rules_are_the_defaults(db: Database) -> None:
    cfg, changes, bad = await rules.read(db, "planner")
    assert cfg == rules.SECTIONS["planner"][0]() and changes == {} and bad == {}


@pytest.mark.asyncio
async def test_stored_changes_apply_and_a_bad_one_is_skipped(db: Database) -> None:
    await _set(db, "planner", {"extra_airings": False, "mix_number": "two", "gone": 1})
    # stored at the code's major: read field by field (an older one is moved first)
    major = settings.schema_version(rules.SECTIONS["planner"][0])[0]
    await db.execute(
        "INSERT INTO app_settings (key, value, updated_at) VALUES ($1, $2, $3)",
        rules.VERSION_PREFIX + "planner",
        dumps({"major": major, "minor": 0}),
        to_ts(db, now()),
    )
    cfg, _, bad = await rules.read(db, "planner")
    assert cfg.extra_airings is False
    assert cfg.mix_number == rules.SECTIONS["planner"][0]().mix_number  # default kept
    assert set(bad) == {"mix_number", "gone"}


@pytest.mark.asyncio
async def test_a_changed_rule_runs_its_stages_again(db: Database) -> None:
    lib = await make_library(db, "Lib")
    subject = Subject("library", lib)
    before = {
        m.__name__: await m.input_fingerprint(db, subject)
        for m in (detect, clip_groups, promo_links)
    }
    plan_before = await plan_channels.input_fingerprint(db, Subject("catalog", lib))
    await _set(db, "groups", {"min_topic": 4})
    await _set(db, "detect", {"brand_min": 30})
    await _set(db, "planner", {"extra_airings": False})
    for m in (detect, clip_groups, promo_links):
        assert await m.input_fingerprint(db, subject) != before[m.__name__], m.__name__
    assert await plan_channels.input_fingerprint(db, Subject("catalog", lib)) != plan_before


def test_the_api_schema_is_current() -> None:
    """``python -m maktaba_pipeline.rules --schema api/internal/handlers/rules/schema.json``
    regenerates it after a rule or its help changes."""
    assert json.loads(SCHEMA.read_text(encoding="utf-8")) == json.loads(
        json.dumps(rules.schema(), ensure_ascii=False)
    )


def test_plugin_compute_is_a_section_of_plugins_host() -> None:
    """Story 54.21: the model plugins ask and their daily share, on the Rules page with the
    plugin host (empty url and model: the tag check's)."""
    cfg, bad = rules.config("plugin_compute", {"generate_per_day": 10, "url": ""})
    assert not bad
    assert (cfg.url, cfg.model, cfg.generate_per_day, cfg.embed_texts_per_day) == (
        "",
        "",
        10,
        50000,
    )
    _, bad = rules.config("plugin_compute", {"generate_per_day": -1})
    assert "generate_per_day" in bad


class _Failing:
    def __init__(self, exc: Exception) -> None:
        self.exc = exc

    async def fetchrow(self, *_: Any) -> Any:
        raise self.exc


@pytest.mark.asyncio
async def test_only_a_missing_table_falls_back_to_the_defaults() -> None:
    import sqlite3

    cfg, changes, _ = await rules.read(
        _Failing(sqlite3.OperationalError("no such table: app_settings")), "planner"
    )
    assert (
        changes == {}
        and cfg
        == (await rules.read(_Failing(sqlite3.OperationalError("no such table: x")), "planner"))[0]
    )
    with pytest.raises(ConnectionResetError):
        await rules.read(_Failing(ConnectionResetError("server closed the connection")), "planner")


def test_direct_is_a_section_of_cloud_direct() -> None:
    """Story 50.15: direct access's switch, mapping and manual port are the rules section
    ``direct``, off by default (the rollout), owned by the cloud.direct component."""
    from maktaba_pipeline.direct_settings import DirectConfig

    assert rules.SECTIONS["direct"][0] is DirectConfig
    d = DirectConfig()
    assert (d.enabled, d.map_port, d.manual_port) == (False, True, 0)
    schema = {s["key"]: s for s in rules.schema()["sections"]}
    fields = {f["name"]: f for f in schema["direct"]["fields"]}
    assert fields["manual_port"]["maximum"] == 65535


def test_broadcast_is_a_section_of_livetv_broadcast() -> None:
    """Story 50.22: the upload share, the lower qualities' slot weight and software encoding
    are the rules section ``broadcast``, with the API's defaults and bounds."""
    from maktaba_pipeline.broadcast_settings import BroadcastConfig

    assert rules.SECTIONS["broadcast"][0] is BroadcastConfig
    b = BroadcastConfig()
    assert (b.uplink_share, b.rung_slot_weight, b.allow_software_rungs) == (0.5, 0.5, False)
    schema = {s["key"]: s for s in rules.schema()["sections"]}
    fields = {f["name"]: f for f in schema["broadcast"]["fields"]}
    assert (fields["uplink_share"]["minimum"], fields["uplink_share"]["maximum"]) == (0.2, 0.8)
    assert fields["rung_slot_weight"]["maximum"] == 1.0


def test_search_has_ai_mode_rules() -> None:
    """Story 49.12: AI mode's rules in ``search`` (1.1): on by default, 30 passages, the tag
    check's model, two minutes; out of range is refused."""
    cfg, bad = rules.config("search", {})
    assert not bad
    assert (cfg.ai_mode, cfg.ai_passages, cfg.ai_model, cfg.ai_timeout_s) == (True, 30, "", 120)
    cfg, bad = rules.config("search", {"ai_mode": False, "ai_model": "llama3:8b"})
    assert not bad and cfg.ai_mode is False and cfg.ai_model == "llama3:8b"
    for field, value in (("ai_passages", 4), ("ai_passages", 61), ("ai_timeout_s", 5)):
        _, bad = rules.config("search", {field: value})
        assert field in bad, (field, value)
    section = next(s for s in rules.schema()["sections"] if s["key"] == "search")
    assert section["version"] == [1, 1]


def test_public_name_is_a_section_of_core_api() -> None:
    """Story 50.37: every home's secure name is the rules section ``public_name``, on by
    default, owned by core.api (every bundle), not by cloud.direct."""
    from maktaba_pipeline.public_name_settings import PublicNameConfig

    assert rules.SECTIONS["public_name"][0] is PublicNameConfig
    assert PublicNameConfig().enabled is True
    schema = {s["key"]: s for s in rules.schema()["sections"]}
    fields = {f["name"]: f for f in schema["public_name"]["fields"]}
    assert fields["enabled"]["default"] is True
    assert fields["enabled"]["group"] == "A secure name for this home"
