"""tools/plugins/statements_build.py's checks of a plugin's data categories (Epic 62 story
62.05, README §6.1): the paged keyset deletes, the cascade walk, the index behind each
grouped delete and leaf tables first, against the migrated SQLite twins (always) and a
migrated Postgres (when MAKTABA_TEST_PG_URL is set)."""

from __future__ import annotations

import copy
import os
import sys
import tomllib
from pathlib import Path
from typing import Any

import pytest

ROOT = Path(__file__).resolve().parents[4]
sys.path.insert(0, str(ROOT / "tools" / "plugins"))

import statements_build as sb  # noqa: E402
from maktaba_plugin_sdk.statements import Statement, parse_file, render_file  # noqa: E402

CORPUS = ROOT / "shared" / "plugins" / "testdata" / "manifests"

pytest.importorskip("pglast")


def _trusted() -> dict[str, Any]:
    m = tomllib.loads((CORPUS / "valid" / "trusted_screens.toml").read_text(encoding="utf-8"))
    return dict(m["trusted"])


def _statements() -> dict[str, Statement]:
    out: dict[str, Statement] = {}
    for f in sorted((CORPUS / "package" / "queries").glob("review.data_*.sql")):
        st = parse_file(f.read_text(encoding="utf-8"), path=str(f))
        out[st.name] = st
    return out


def _delete(name: str, table: str, text: str) -> Statement:
    return Statement(name, text, "write", "inventory", 0, (), (table,))


def _range(table: str, key: str = "id", where: str | None = None) -> str:
    """The range form of a paged delete; ``where`` replaces the page's conditions."""
    w = where if where is not None else f"{key} > $2"
    return (
        f"DELETE FROM {table} WHERE {w} AND {key} <= (SELECT {key} FROM (SELECT {key}"
        f" FROM {table} WHERE {w} ORDER BY {key} LIMIT $1) page ORDER BY {key} DESC LIMIT 1)"
        f" RETURNING {key}"
    )


@pytest.fixture(scope="module", params=["sqlite", "postgres"])
def schema(request: pytest.FixtureRequest) -> sb.Schema:
    if request.param == "sqlite":
        return sb.migrated_sqlite()
    url = os.environ.get("MAKTABA_TEST_PG_URL", "")
    if not url:
        pytest.skip("MAKTABA_TEST_PG_URL not set")
    return sb.migrated_postgres(url)


def _cat(trusted: dict[str, Any], cid: str) -> dict[str, Any]:
    found: dict[str, Any] = next(c for c in trusted["data"] if c["id"] == cid)
    return found


def test_the_review_categories_pass(schema: sb.Schema) -> None:
    """eval_items and eval_runs are in the eval-sets category (they cascade from eval_sets),
    each grouped delete has its (eval_set_id, id) index (slot 0246), and the order is leaf
    first."""
    trusted, sts = _trusted(), _statements()
    assert sb.data_checks(trusted, sts) == []
    assert sb.data_db_checks(trusted, sts, schema) == []


def test_a_cascade_from_a_table_outside_the_category_fails_naming_it(schema: sb.Schema) -> None:
    trusted, sts = _trusted(), _statements()
    c = _cat(trusted, "eval_sets")
    c["tables"] = ["eval_sets"]
    c["delete"] = ["review.data_eval_sets_delete"]
    got = sb.data_db_checks(trusted, sts, schema)
    assert any(
        "eval_items references eval_sets ON DELETE CASCADE" in p and "outside" in p for p in got
    ), got
    assert any("eval_runs references eval_sets ON DELETE CASCADE" in p for p in got), got


def test_a_grouped_delete_without_its_composite_index_fails(schema: sb.Schema) -> None:
    """word_flags_queue_idx is (library_id, status, priority): it starts with the group
    column but not (library_id, id), so it does not serve the grouped delete."""
    trusted, sts = _trusted(), _statements()
    c = _cat(trusted, "word_flags")
    c["groups"] = "review.data_word_flags_groups"
    c["group_key"] = "word_flags.library_id"
    sts["review.data_word_flags_delete_group"] = _delete(
        "review.data_word_flags_delete_group",
        "word_flags",
        _range("word_flags", where="library_id = $3 AND id > $2"),
    )
    got = sb.data_db_checks(trusted, sts, schema)
    assert any("no index on word_flags (library_id, id)" in p for p in got), got
    # the eval sets' grouped deletes stay served
    assert not any("eval_" in p for p in got), got


def test_a_referenced_table_deleted_before_its_leaves_fails(schema: sb.Schema) -> None:
    trusted, sts = _trusted(), _statements()
    c = _cat(trusted, "eval_sets")
    c["delete"] = [
        "review.data_eval_sets_delete",
        "review.data_eval_runs_delete",
        "review.data_eval_items_delete",
    ]
    got = sb.data_db_checks(trusted, sts, schema)
    assert any(
        "deletes eval_sets before eval_items" in p and "leaf tables go first" in p for p in got
    ), got


def test_a_delete_paged_by_another_column_than_the_primary_key_fails(schema: sb.Schema) -> None:
    trusted, sts = _trusted(), _statements()
    sts["review.data_word_flags_delete"] = _delete(
        "review.data_word_flags_delete",
        "word_flags",
        _range("word_flags", key="video_id"),
    )
    got = sb.data_db_checks(trusted, sts, schema)
    assert any("pages by video_id, not word_flags's primary key" in p for p in got), got


def test_an_is_null_or_template_is_refused() -> None:
    trusted, sts = _trusted(), _statements()
    sts["review.data_word_flags_delete"] = _delete(
        "review.data_word_flags_delete",
        "word_flags",
        _range("word_flags", where="($2::uuid IS NULL OR id > $2)"),
    )
    got = sb.data_checks(trusted, sts)
    assert any("review.data_word_flags_delete has an `IS NULL OR` form" in p for p in got), got


def test_a_delete_without_a_cursor_is_refused() -> None:
    trusted, sts = _trusted(), _statements()
    sts["review.data_word_flags_delete"] = _delete(
        "review.data_word_flags_delete",
        "word_flags",
        "DELETE FROM word_flags WHERE id <= (SELECT id FROM (SELECT id FROM word_flags"
        " ORDER BY id LIMIT $1) page ORDER BY id DESC LIMIT 1) RETURNING id",
    )
    got = sb.data_checks(trusted, sts)
    assert any("has no keyset cursor" in p for p in got), got


def test_the_in_form_is_refused_as_a_full_scan() -> None:
    """``id IN (SELECT … LIMIT $1)`` plans a hash semi join over the whole table on
    Postgres 17: only the range form is accepted."""
    trusted, sts = _trusted(), _statements()
    sts["review.data_word_flags_delete"] = _delete(
        "review.data_word_flags_delete",
        "word_flags",
        "DELETE FROM word_flags WHERE id IN (SELECT id FROM word_flags"
        " WHERE id > $2 ORDER BY id LIMIT $1) RETURNING id",
    )
    got = sb.data_checks(trusted, sts)
    assert any("plans a full scan" in p for p in got), got


def test_a_page_that_selects_another_group_than_the_delete_is_refused() -> None:
    p, why = sb.paged(
        "DELETE FROM eval_items WHERE eval_set_id = $3 AND id > $2 AND id <= (SELECT id"
        " FROM (SELECT id FROM eval_items WHERE id > $2 ORDER BY id LIMIT $1) page"
        " ORDER BY id DESC LIMIT 1) RETURNING id"
    )
    assert p is None and "group" in why
    # either order of the conditions is the same form
    p, why = sb.paged(
        "DELETE FROM eval_items WHERE id > $2 AND eval_set_id = $3 AND id <= (SELECT id"
        " FROM (SELECT id FROM eval_items WHERE id > $2 AND eval_set_id = $3 ORDER BY id"
        " LIMIT $1) pg ORDER BY id DESC LIMIT 1) RETURNING id"
    )
    assert p == sb.Paged("eval_items", "id", "eval_set_id"), why


def test_coverage_scope_and_owns() -> None:
    trusted, sts = _trusted(), _statements()
    t = copy.deepcopy(trusted)
    t["owns"] = [*t["owns"], "custom_models"]
    c = _cat(t, "eval_sets")
    c["delete"] = ["review.data_eval_items_delete", "review.data_eval_sets_delete"]
    s = dict(sts)
    st = s["review.data_word_flags_delete"]
    s["review.data_word_flags_delete"] = Statement(
        st.name, st.text, "write", "catalog", 0, (), st.writes
    )
    got = sb.data_checks(t, s)
    assert "[trusted] owns custom_models: in 0 data categories, not exactly one" in got
    assert "[trusted] owns custom_models, which is not in db.write" in got
    assert "data eval_sets: no delete statement covers eval_runs" in got
    want = "review.data_word_flags_delete is not a write with the scope inventory"
    assert any(want in p for p in got)
    # a grouped category's twin is required
    del s["review.data_eval_items_delete_group"]
    assert "data eval_sets: no statement review.data_eval_items_delete_group in queries/" in (
        sb.data_checks(t, s)
    )


def test_check_keeps_the_declared_statements_without_a_call_site(tmp_path: Path) -> None:
    """A plugin whose only statements are its data category's: check accepts them (no
    "no code runs it"), checks their headers, and with --db the database checks run."""
    plugin = tmp_path / "data_toy"
    (plugin / "src").mkdir(parents=True)
    (plugin / "queries").mkdir()
    (plugin / "manifest.toml").write_text(
        "[trusted]\n"
        'db.write = ["eval_sets", "eval_items", "eval_runs"]\n'
        'owns = ["eval_sets", "eval_items", "eval_runs"]\n'
        "[[trusted.data]]\n"
        'id = "eval_sets"\n'
        'tables = ["eval_items", "eval_runs", "eval_sets"]\n'
        'groups = "review.data_eval_sets_groups"\n'
        'group_key = "eval_sets.id"\n'
        'count = "review.data_eval_sets_count"\n'
        'examples = "review.data_eval_sets_examples"\n'
        'delete = ["review.data_eval_items_delete", "review.data_eval_runs_delete",'
        ' "review.data_eval_sets_delete"]\n',
        encoding="utf-8",
    )
    for st in _statements().values():
        if st.name.startswith("review.data_eval"):
            (plugin / "queries" / f"{st.name}.sql").write_text(render_file(st), encoding="utf-8")
    schema = sb.migrated_sqlite()
    assert sb.check(plugin, [schema]) == []
    # sync keeps them too
    assert sb.sync(plugin) == []
    assert (plugin / "queries" / "review.data_eval_items_delete_group.sql").is_file()
    # a header that lies about its tables is reported
    f = plugin / "queries" / "review.data_eval_runs_delete.sql"
    f.write_text(f.read_text().replace("-- tables: eval_runs*", "-- tables: eval_sets*"))
    got = sb.check(plugin, [schema])
    assert any("review.data_eval_runs_delete.sql: header says write" in p for p in got), got
