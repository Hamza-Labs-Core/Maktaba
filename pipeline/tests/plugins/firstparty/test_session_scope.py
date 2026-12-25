"""The session and inventory scopes of a statement's header (Epic 62 story 62.02 §3).

``libraries $N`` is the set of libraries the person at a screen may change, bound by the
API; ``inventory`` marks a data category's delete, which the plugin API never serves. Both
read and render as headers, travel in the bundle's JSON, and the scope tables name the
review plugin's tables."""

from __future__ import annotations

import sys
from pathlib import Path

import pytest

ROOT = Path(__file__).resolve().parents[4]
sys.path.insert(0, str(ROOT / "tools" / "plugins"))
sys.path.insert(0, str(ROOT / "plugins" / "sdk" / "python"))

import write_scope as ws  # noqa: E402
from maktaba_plugin_sdk.statements import (  # noqa: E402
    ROW_SCOPES,
    Statement,
    StatementError,
    parse_file,
    parse_scope,
    render_file,
)


def test_a_libraries_header_round_trips() -> None:
    text = (
        "-- name: review.flags_list\n-- mode: read\n-- scope: libraries $1\n-- tables: word_flags\n"
        "SELECT id FROM word_flags WHERE library_id = ANY($1) ORDER BY id LIMIT 200\n"
    )
    st = parse_file(text)
    assert st.checks == (("libraries", 1),)
    assert render_file(st) == text
    assert st.to_json()["scope"] == "libraries" and st.to_json()["scope_arg"] == 1


def test_an_inventory_header_round_trips_and_stands_alone() -> None:
    text = (
        "-- name: review.data_word_flags_delete\n-- mode: write\n-- scope: inventory\n"
        "-- tables: word_flags*\n"
        "DELETE FROM word_flags WHERE id IN "
        "(SELECT id FROM word_flags WHERE id > $2 ORDER BY id LIMIT $1)\n"
    )
    st = parse_file(text)
    assert st.checks == (("inventory", 0),)
    assert render_file(st) == text
    j = st.to_json()
    assert (j["scope"], j["scope_arg"]) == ("inventory", 0)
    assert Statement.from_json(j).checks == (("inventory", 0),)
    for bad in ("inventory $1", "inventory, library $1", "library $1, inventory"):
        with pytest.raises(StatementError):
            parse_scope(bad, "SELECT $1")


def test_a_libraries_scope_needs_its_argument_in_the_text() -> None:
    with pytest.raises(StatementError):
        parse_scope("libraries $2", "SELECT id FROM word_flags WHERE library_id = ANY($1)")
    with pytest.raises(StatementError):
        parse_scope("libraries", "SELECT 1")


def test_the_scope_tables_name_the_review_plugins_tables() -> None:
    t = ws.load(kinds=("subject", "library", *ROW_SCOPES))
    assert t.owners["eval_items"] == {"library_id": "library", "video_id": "subject"}
    assert t.owners["review_fix_runs"] == {"library_id": "library"}
    for home in ("eval_sets", "eval_runs"):
        assert home in t.home and not t.home[home].get("catalog_only")
    assert t.home["plugin_data_deletions"]["catalog_only"] is True
