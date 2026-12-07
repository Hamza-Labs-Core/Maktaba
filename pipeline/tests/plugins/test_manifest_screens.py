"""Epic 62 story 62.01 (python): the trusted keys for screens, actions and data, and the
screen@1 checks, as Go's pluginmanifest and pluginscreen tests check them."""

from __future__ import annotations

import json
from pathlib import Path

import pytest

from maktaba_pipeline.plugins import manifest as pm

pytestmark = pytest.mark.unit

ROOT = Path(__file__).resolve().parents[3]
CORPUS = ROOT / "shared" / "plugins" / "testdata" / "manifests"
VALID = (CORPUS / "valid" / "trusted_screens.toml").read_text()


def _files(path: str) -> bytes | None:
    p = CORPUS / "package" / path
    return p.read_bytes() if p.is_file() else None


def _codes(src: str, *, trusted: bool = True) -> set[str]:
    with pytest.raises(pm.ManifestInvalid) as exc:
        pm.validate(src.encode(), _files, trusted=trusted)
    return {e.code for e in exc.value.errors}


def test_the_trusted_keys_normalise_with_their_defaults() -> None:
    m = pm.validate(VALID.encode(), _files, trusted=True)
    t = m["trusted"]
    assert [s["db"] for s in t["screen"]] == ["any", "postgres", "any"]
    assert t["action"][0]["db"] == "any"
    assert [d["batch"] for d in t["data"]] == [5000, 2000]


def test_the_same_keys_from_a_third_party_name_trusted_screen() -> None:
    src = (CORPUS / "invalid" / "trusted_screen_untrusted.toml").read_bytes()
    with pytest.raises(pm.ManifestInvalid) as exc:
        pm.validate(src, _files)
    assert [(e.code, e.path) for e in exc.value.errors] == [
        (pm.CODE_TRUSTED_FIELD, "trusted/screen")
    ]


def test_a_core_path_needs_replaces_core(monkeypatch: pytest.MonkeyPatch) -> None:
    routes = json.loads(json.dumps(pm._screen_routes()))
    routes["tv.maktaba.review"]["replaces_core"].remove("/review/similar")
    monkeypatch.setattr(pm, "_screen_routes", lambda: routes)
    with pytest.raises(pm.ManifestInvalid) as exc:
        pm.validate(VALID.encode(), _files, trusted=True)
    assert [(e.code, e.detail) for e in exc.value.errors] == [
        (pm.CODE_BAD_SCREEN, "/review/similar")
    ]


def test_a_host_action_needs_a_registered_op(monkeypatch: pytest.MonkeyPatch) -> None:
    src = (CORPUS / "invalid" / "trusted_action_unknown_op.toml").read_text()
    assert pm.CODE_BAD_ACTION in _codes(src)
    monkeypatch.setattr(pm, "host_ops", lambda: frozenset({"review.nothing"}))
    pm.validate(src.encode(), _files, trusted=True)


@pytest.mark.parametrize(
    ("old", "new", "code"),
    [
        ('undo = "flags.reopen"', 'undo = "flags.nothing"', pm.CODE_BAD_ACTION),
        (
            'statement = "review.flags_skip"',
            'statement = "review.flags_nothing"',
            pm.CODE_BAD_ACTION,
        ),
        ('confirm = "confirm.resolve"', 'confirm = "confirm.nothing"', pm.CODE_MISSING_STRING),
        ('id = "studio"', 'id = "queue"', pm.CODE_BAD_SCREEN),
        ('path = "/review/studio/:videoId"', 'path = "/review/studio"', pm.CODE_BAD_SCREEN),
        ("catchup = { word_check", "catchup = { other", pm.CODE_INVALID),
        ('"review.fix_catchup_libraries"', '"review.flags_skip"', pm.CODE_INVALID),
        ('tables = ["word_flags"]', 'tables = ["word_flags", "eval_runs"]', pm.CODE_BAD_DATA),
        ('group_key = "eval_sets.id"', "", pm.CODE_BAD_DATA),
        (
            'delete = ["review.data_word_flags_delete"]',
            'delete = ["review.flags_skip"]',
            pm.CODE_BAD_DATA,
        ),
        ('"review.data_eval_runs_delete", ', "", pm.CODE_BAD_DATA),
        ('what = "data.eval_sets.what"', 'what = "data.nothing"', pm.CODE_MISSING_STRING),
    ],
)
def test_trusted_refusals(old: str, new: str, code: str) -> None:
    src = VALID.replace(old, new, 1)
    assert src != VALID
    assert code in _codes(src)


CTX = pm.ScreenContext(
    actions=frozenset({"a.list", "a.run", "a.clip"}),
    screens=frozenset({"home"}),
    params=frozenset({"videoId"}),
)


def _doc(*blocks: str) -> bytes:
    return (
        '{"screen":1,"title":"t.title","layout":"list",'
        '"sources":{"s":{"action":"a.list"}},"blocks":[' + ",".join(blocks) + "]}"
    ).encode()


QUEUE = '{"type":"queue","id":"q","source":"s","primary":"$row.text"}'
LINE = '{"type":"transcript_line","id":"line","text":"$sel.q.text"}'


def _run(arg: str, key: str = "", block: str = "act") -> str:
    k = f',"key":"{key}"' if key else ""
    return (
        f'{{"type":"actions","id":"{block}","buttons":[{{"label":"b","action":"a.run",'
        f'"args":{{"x":"{arg}"}}{k}}}]}}'
    )


def _page(cond: str, inner: str, ret: str = "id") -> str:
    return (
        f"DELETE FROM a WHERE {cond} AND id <= ( SELECT id FROM (SELECT id FROM {inner}"
        f" ORDER BY id LIMIT $1 ) page ORDER BY id DESC LIMIT 1) RETURNING {ret}"
    )


@pytest.mark.parametrize(
    ("text", "grouped", "want"),
    [
        (_page("id > $2", "a WHERE id > $2"), False, "a"),
        (_page("id > $2", "a WHERE id > $2").replace(") page", ") AS pg"), False, "a"),
        (_page("id > $2", "b WHERE id > $2"), False, ""),
        (_page("pk > $2", "a WHERE id > $2"), False, ""),
        (_page("id > $2", "a WHERE id > $2", "pk"), False, ""),
        (_page("id > $2", "a WHERE $2 IS NULL OR id > $2"), False, ""),
        (_page("id > $2", "a"), False, ""),
        # the IN form plans a full scan on Postgres 17 (story 62.05)
        (
            "DELETE FROM a WHERE id IN (SELECT id FROM a WHERE id > $2 ORDER BY id LIMIT $1)"
            " RETURNING id",
            False,
            "",
        ),
        (_page("set_id = $3 AND id > $2", "a WHERE set_id = $3 AND id > $2"), True, "a"),
        (_page("set_id = $3 AND id > $2", "a WHERE set_id = $3 AND id > $2"), False, ""),
        (_page("set_id = $3 AND id > $2", "a WHERE kind = $3 AND id > $2"), True, ""),
    ],
)
def test_a_data_delete_takes_the_range_form(text: str, grouped: bool, want: str) -> None:
    """Go's TestPagedDelete."""
    assert pm._paged_delete(text, grouped) == want


def test_changed_spans_only_of_a_transcript_line() -> None:
    keys, errs = pm.check_screen(_doc(QUEUE, LINE, _run("$sel.line.changed")), CTX)
    assert not errs
    assert "t.title" in keys and "b" in keys
    _, errs = pm.check_screen(_doc(QUEUE, _run("$sel.q.changed")), CTX)
    assert [e.code for e in errs] == [pm.CODE_BAD_SCREEN]


@pytest.mark.parametrize(
    "raw",
    [
        _doc(_run("$param.setId")),
        _doc(_run("$filter.status")),
        _doc(QUEUE, _run("$checked.q")),
        _doc(QUEUE, _run("$value.q")),
        _doc(_run("$row.a.b.c.d")),
        _doc(QUEUE, _run("$row.a", "KeyJ")),
        _doc(_run("$row.a", "KeyU")),
        _doc(_run("a" * 201)),
        _doc(_run("a\\u0007b")),
        _doc(_run("a" * 70000)),
        _doc('{"type":"notice","id":"n","text":"n","html":"x"}'),
        _doc('{"type":"word_picker","id":"wp","for":"q","candidates":"$sel.q.c"}', QUEUE),
        b'{"screen":1,',
    ],
)
def test_screen_refusals(raw: bytes) -> None:
    _, errs = pm.check_screen(raw, CTX)
    assert errs
    assert {e.code for e in errs} == {pm.CODE_BAD_SCREEN}


def test_literals_and_arabic_are_text() -> None:
    raw = _doc(QUEUE, _run("$5 a month", "KeyA"), _run("ب" * 200, block="b2"))
    _, errs = pm.check_screen(raw, CTX)
    assert not errs


def test_the_screen_schema_agrees_with_go() -> None:
    """The block types of the schema's x-blocks are the ones its root lists, and every
    block type the keys table names exists."""
    doc = json.loads((ROOT / "shared" / "plugins" / "screen.schema.json").read_text())
    types = doc["properties"]["blocks"]["items"]["properties"]["type"]["enum"]
    assert sorted(doc["x-blocks"]) == types
    assert set(doc["x-keys"]) - {"*"} <= set(types)
