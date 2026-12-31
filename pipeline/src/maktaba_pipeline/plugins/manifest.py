"""The plugin manifest validator (Epic 54, story 54.01), the pipeline's copy of the rules.

The schema is ``shared/plugins/manifest.schema.json`` (copied into ``plugins/data`` by
``make plugins-sync``; ``make plugins-check`` fails on a stale copy). This module reads
the same keyword subset as the Go, Rust and TypeScript validators, then runs the same
rules across fields in the same order, and normalises a valid manifest to the one JSON
text all four answer byte for byte (the corpus in ``shared/plugins/testdata/manifests``).

The pipeline's plugin loader (story 54.06) reads manifests with it. It never imports
plugin code.
"""

from __future__ import annotations

import hashlib
import importlib.resources
import json
import re
import tomllib
from collections.abc import Callable
from dataclasses import dataclass
from functools import cache
from typing import Any

CODE_INVALID = "manifest_invalid"
CODE_UNKNOWN_KEY = "manifest_unknown_key"
CODE_MISSING_KEY = "manifest_missing_key"
CODE_SCHEMA_NEWER = "manifest_schema_newer"
CODE_RESERVED_ID = "manifest_reserved_id"
CODE_BAD_PLATFORM = "manifest_bad_platform"
CODE_BAD_RANGE = "manifest_bad_range"
CODE_BAD_CAPABILITY = "manifest_bad_capability"
CODE_DUPLICATE_CAPABILITY = "manifest_duplicate_capability"
CODE_DUPLICATE_STAGE = "manifest_duplicate_stage"
CODE_BAD_REQUEST = "manifest_bad_request"
CODE_UNKNOWN_EVENT = "manifest_unknown_event"
CODE_SUBJECT_MISMATCH = "manifest_subject_mismatch"
CODE_BAD_SCHEDULE = "manifest_bad_schedule"
CODE_MISSING_STRING = "manifest_missing_string"
CODE_STRING_TOO_LONG = "manifest_string_too_long"
CODE_MISSING_FILE = "manifest_missing_file"
CODE_BAD_SETTINGS = "manifest_bad_settings"
CODE_NOT_TOML = "manifest_not_toml"
CODE_BAD_EMIT = "manifest_bad_emit"
CODE_BAD_TRIGGER = "manifest_bad_trigger"
CODE_BAD_EVENT = "manifest_bad_event"
CODE_BAD_DEPENDS = "manifest_bad_depends"
#: Epic 62 story 62.01: a trusted screen, action or data category that fails its checks
CODE_BAD_SCREEN = "manifest_bad_screen"
CODE_BAD_ACTION = "manifest_bad_action"
CODE_BAD_DATA = "manifest_bad_data"
#: a key, a stage name or a subject only Maktaba's own release-signed plugins may use
#: (story 54.22 §1)
CODE_TRUSTED_FIELD = "plugin_trusted_field"

SCHEMA_VERSION = 1
MAX_NAME = 40
MAX_SUMMARY = 140

_KEYWORDS = {
    "$schema",
    "$id",
    "title",
    "description",
    "type",
    "properties",
    "additionalProperties",
    "required",
    "enum",
    "pattern",
    "minLength",
    "maxLength",
    "minimum",
    "maximum",
    "items",
    "minItems",
    "maxItems",
    "uniqueItems",
    "default",
    "x-code",
    "x-unknown-code",
    "x-trusted-only",
}

#: what the package rules read besides the manifest: a file's bytes by its package path,
#: or None when absent
Files = Callable[[str], bytes | None]


@dataclass(frozen=True, slots=True)
class ManifestError:
    code: str
    path: str = ""
    detail: str = ""


class ManifestInvalid(ValueError):
    def __init__(self, errors: list[ManifestError]) -> None:
        super().__init__("; ".join(f"{e.code} at {e.path}: {e.detail}" for e in errors))
        self.errors = errors

    def has(self, code: str) -> bool:
        return any(e.code == code for e in self.errors)


def _data(name: str) -> bytes:
    return importlib.resources.files("maktaba_pipeline.plugins").joinpath("data", name).read_bytes()


@cache
def _schema() -> dict[str, Any]:
    root: dict[str, Any] = json.loads(_data("manifest.schema.json"))

    def check(n: dict[str, Any]) -> None:
        unknown = set(n) - _KEYWORDS
        if unknown:
            raise RuntimeError(f"schema keywords not read by the validators: {sorted(unknown)}")
        for c in n.get("properties", {}).values():
            check(c)
        if "items" in n:
            check(n["items"])

    check(root)
    return root


@cache
def capabilities() -> dict[str, dict[str, Any]]:
    """capabilities.toml by name."""
    doc = tomllib.loads(_data("capabilities.toml").decode())
    return {c["name"]: c for c in doc["capability"]}


@cache
def events() -> dict[str, dict[str, Any]]:
    """events.toml by name."""
    doc = tomllib.loads(_data("events.toml").decode())
    return {e["name"]: e for e in doc["event"]}


def lookup_capability(name: str) -> dict[str, Any] | None:
    return capabilities().get(name.split(":", 1)[0])


def valid_id(plugin_id: str) -> bool:
    pattern = _schema()["properties"]["id"]["pattern"]
    return len(plugin_id) <= 100 and _matches(pattern, plugin_id)


def _matches(pattern: str, s: str) -> bool:
    """Go's and Rust's ``$``: the end of the text, never before a final newline."""
    m = re.search(pattern, s)
    return m is not None and (not pattern.endswith("$") or m.end() == len(s))


def queue_name(plugin_id: str, stage: str) -> str:
    """A plugin stage's ``job_stages.name`` (54.01 §4): ``p_<8 hex of sha256(id)>_<stage>``."""
    return "p_" + hashlib.sha256(plugin_id.encode()).hexdigest()[:8] + "_" + stage


def _type_of(v: Any) -> str:
    if isinstance(v, bool):
        return "boolean"
    if isinstance(v, int):
        return "integer"
    if isinstance(v, float):
        return "number"
    if isinstance(v, str):
        return "string"
    if isinstance(v, list):
        return "array"
    if isinstance(v, dict):
        return "object"
    return "unknown"


def _equal(a: Any, b: Any) -> bool:
    if _type_of(a) in ("integer", "number") and _type_of(b) in ("integer", "number"):
        return float(a) == float(b)
    return json.dumps(a, sort_keys=True) == json.dumps(b, sort_keys=True)


def _join(path: str, el: str) -> str:
    return el if not path else f"{path}/{el}"


def _check(
    n: dict[str, Any],
    v: Any,
    path: str,
    parent: str,
    errs: list[ManifestError],
    trusted: bool = False,
) -> None:
    code = n.get("x-code") or parent or CODE_INVALID
    t = _type_of(v)
    types = n.get("type")
    if types is not None:
        wants = [types] if isinstance(types, str) else types
        if not any(w == t or (w == "number" and t == "integer") for w in wants):
            errs.append(ManifestError(code, path, "type " + t))
            return
    if "enum" in n and not any(_equal(e, v) for e in n["enum"]):
        errs.append(ManifestError(code, path, "not one of the allowed values"))
        return
    if t == "string":
        count = len(v)
        if ("minLength" in n and count < n["minLength"]) or (
            "maxLength" in n and count > n["maxLength"]
        ):
            errs.append(ManifestError(code, path, "length"))
            return
        if "pattern" in n and not _matches(n["pattern"], v):
            errs.append(ManifestError(code, path, "pattern"))
    elif t in ("integer", "number"):
        if ("minimum" in n and v < n["minimum"]) or ("maximum" in n and v > n["maximum"]):
            errs.append(ManifestError(code, path, "range"))
    elif t == "array":
        if ("minItems" in n and len(v) < n["minItems"]) or (
            "maxItems" in n and len(v) > n["maxItems"]
        ):
            errs.append(ManifestError(code, path, "items"))
            return
        if n.get("uniqueItems"):
            for i in range(len(v)):
                for j in range(i):
                    if _equal(v[i], v[j]):
                        errs.append(ManifestError(code, path, "duplicate item"))
                        return
        if "items" in n:
            for i, x in enumerate(v):
                _check(n["items"], x, _join(path, str(i)), code, errs, trusted)
    elif t == "object":
        for r in n.get("required", []):
            if r not in v:
                errs.append(ManifestError(CODE_MISSING_KEY, _join(path, r)))
        props = n.get("properties", {})
        for k in sorted(v):
            if k not in props:
                if n.get("additionalProperties") is False:
                    errs.append(ManifestError(CODE_UNKNOWN_KEY, _join(path, k)))
                continue
            if props[k].get("x-trusted-only") and not trusted:
                # a table is refused key by key (trusted/screen), naming what was used
                inner = v[k]
                if isinstance(inner, dict) and inner:
                    errs.extend(
                        ManifestError(CODE_TRUSTED_FIELD, _join(_join(path, k), kk))
                        for kk in sorted(inner)
                    )
                else:
                    errs.append(ManifestError(CODE_TRUSTED_FIELD, _join(path, k)))
                continue
            _check(props[k], v[k], _join(path, k), code, errs, trusted)


def _fill(n: dict[str, Any], v: Any) -> Any:
    if isinstance(v, dict):
        props = n.get("properties", {})
        for k in sorted(props):
            c = props[k]
            if k not in v and "default" in c:
                v[k] = json.loads(json.dumps(c["default"]))
            if k in v:
                v[k] = _fill(c, v[k])
    elif isinstance(v, list) and "items" in n:
        for i, x in enumerate(v):
            v[i] = _fill(n["items"], x)
    return v


def _plain(v: Any) -> Any:
    """TOML values as the manifest's own types; dates and times are refused."""
    if isinstance(v, dict):
        return {k: _plain(x) for k, x in v.items()}
    if isinstance(v, list):
        return [_plain(x) for x in v]
    if isinstance(v, bool | int | float | str):
        return v
    raise ValueError(f"a {type(v).__name__} value is not allowed in a manifest")


def validate(src: bytes, files: Files | None = None, *, trusted: bool = False) -> dict[str, Any]:
    """Parse and check a manifest.toml; answer the normalised manifest or raise
    :class:`ManifestInvalid`. ``files`` serves the package's files (i18n, ui) to the
    package rules; None skips them. ``trusted`` is only for the manifests of Maktaba's own
    plugins built into this release (story 54.22): their x-trusted-only keys are read."""
    try:
        if len(src) > 1 << 20:
            raise ValueError("over 1 MB")
        raw = _plain(tomllib.loads(src.decode("utf-8")))
    except (ValueError, UnicodeDecodeError) as exc:
        raise ManifestInvalid([ManifestError(CODE_NOT_TOML, "", str(exc))]) from None
    schema = raw.get("schema")
    if _type_of(schema) == "integer" and schema > SCHEMA_VERSION:
        raise ManifestInvalid([ManifestError(CODE_SCHEMA_NEWER, "schema")])
    errs: list[ManifestError] = []
    _check(_schema(), raw, "", "", errs, trusted)
    if errs:
        raise ManifestInvalid(errs)
    m: dict[str, Any] = _fill(_schema(), raw)
    m["maktaba"] = _range(m["maktaba"])
    for d in m.get("depends", []):
        d["version"] = _range(d["version"])
    errs = _rules(m, files, trusted)
    if errs:
        raise ManifestInvalid(errs)
    return m


def _range(r: str) -> str:
    return ", ".join(p.replace(" ", "") for p in r.split(","))


def _lower_bound(r: str) -> bool:
    return any(p.startswith((">", "=")) for p in r.split(", "))


def normalised(m: dict[str, Any]) -> bytes:
    """The one JSON text of a valid manifest (keys sorted, no spaces, UTF-8)."""
    return json.dumps(m, sort_keys=True, separators=(",", ":"), ensure_ascii=False).encode()


def _reserved(plugin_id: str) -> bool:
    labels = plugin_id.split(".")
    if plugin_id.startswith("tv.maktaba.community."):
        labels = labels[3:]
    elif plugin_id.startswith(("tv.maktaba.", "dev.maktaba.")):
        return True
    return any(label in ("maktaba", "official") for label in labels)


def _known_capability(name: str) -> bool:
    base, sep, param = name.partition(":")
    c = capabilities().get(base)
    if c is None:
        return False
    if not c.get("param"):
        return not sep
    return bool(sep) and valid_id(param)


@cache
def reserved_stages() -> frozenset[str]:
    """The stage names only Maktaba's own plugins may define (story 54.22 §1)."""
    text = _data("reserved_stages.txt").decode()
    return frozenset(
        ln.strip() for ln in text.splitlines() if ln.strip() and not ln.startswith("#")
    )


def _rules(m: dict[str, Any], files: Files | None, trusted: bool = False) -> list[ManifestError]:
    errs: list[ManifestError] = []
    first_party = m["id"].startswith("tv.maktaba.") and not m["id"].startswith(
        "tv.maktaba.community."
    )
    if (trusted and not first_party) or (not trusted and _reserved(m["id"])):
        errs.append(ManifestError(CODE_RESERVED_ID, "id"))
    if len(m["platforms"]) > 1 and "any" in m["platforms"]:
        errs.append(ManifestError(CODE_BAD_PLATFORM, "platforms", "any stands alone"))
    if not _lower_bound(m["maktaba"]):
        errs.append(ManifestError(CODE_BAD_RANGE, "maktaba", "no lower bound"))
    seen: set[str] = set()
    for lst in ("required", "optional"):
        for i, name in enumerate(m["capabilities"][lst]):
            path = f"capabilities/{lst}/{i}"
            if not _known_capability(name):
                errs.append(ManifestError(CODE_BAD_CAPABILITY, path, name))
                continue
            if name in seen:
                errs.append(ManifestError(CODE_DUPLICATE_CAPABILITY, path, name))
            seen.add(name)
    # a plugin does its work in a stage; only one of Maktaba's own may have none, when it gives
    # a stage of another plugin a speech engine ([trusted] speech)
    if not m["stage"] and not m.get("trusted", {}).get("speech"):
        errs.append(ManifestError(CODE_MISSING_KEY, "stage"))
    subjects: dict[str, str] = {}
    for i, st in enumerate(m["stage"]):
        if st["name"] in subjects:
            errs.append(ManifestError(CODE_DUPLICATE_STAGE, f"stage/{i}/name", st["name"]))
        subjects[st["name"]] = st["subject"]
        # R5a: the dup_group subject is Maktaba's own (54.22 §1); a core stage's name is not
        # reserved (a third-party stage's queue is p_<hash>_<name>)
        if not trusted and st["subject"] == "dup_group":
            errs.append(ManifestError(CODE_TRUSTED_FIELD, f"stage/{i}/name", st["name"]))
    # the graph fields (54.39): published events, dependencies on other plugins' events
    published: dict[str, str] = {}
    for i, e in enumerate(m.get("event", [])):
        if e["name"] in published:
            errs.append(ManifestError(CODE_BAD_EVENT, f"event/{i}/name", e["name"]))
        published[e["name"]] = e["subject"]
    depends: set[str] = set()
    used: set[str] = set()
    for i, d in enumerate(m.get("depends", [])):
        p = d["plugin"]
        if p == m["id"] or p in depends:
            errs.append(ManifestError(CODE_BAD_DEPENDS, f"depends/{i}/plugin", p))
        elif not _lower_bound(d["version"]):
            errs.append(ManifestError(CODE_BAD_DEPENDS, f"depends/{i}/version", "no lower bound"))
        depends.add(p)
    evs = events()
    for i, st in enumerate(m["stage"]):
        for j, r in enumerate(st["may_request"]):
            if r not in subjects and not trusted:
                errs.append(ManifestError(CODE_BAD_REQUEST, f"stage/{i}/may_request/{j}", r))
        for j, t in enumerate(st["trigger"]):
            tpath = f"stage/{i}/trigger/{j}"
            if ("event" in t) == ("stage" in t):
                errs.append(ManifestError(CODE_BAD_TRIGGER, tpath, "event or stage"))
                continue
            if "stage" in t:
                after = t["stage"]
                if after not in subjects:
                    errs.append(ManifestError(CODE_BAD_TRIGGER, f"{tpath}/stage", after))
                elif subjects[after] != st["subject"]:
                    errs.append(ManifestError(CODE_SUBJECT_MISMATCH, f"{tpath}/stage", after))
                continue
            ev = t["event"]
            path = f"{tpath}/event"
            if ev.startswith("plugin:"):
                publisher = ev[len("plugin:") :].partition("/")[0]
                if publisher == m["id"]:
                    errs.append(ManifestError(CODE_BAD_TRIGGER, path, ev))
                elif publisher not in depends:
                    errs.append(ManifestError(CODE_BAD_DEPENDS, path, publisher))
                else:
                    used.add(publisher)
                continue
            e = evs.get(ev)
            if e is None or e.get("trigger") is False:
                errs.append(ManifestError(CODE_UNKNOWN_EVENT, path, ev))
            elif e["subject"] != st["subject"]:
                errs.append(ManifestError(CODE_SUBJECT_MISMATCH, path, ev))
        for j, name in enumerate(st.get("emits", [])):
            if name not in published:
                errs.append(ManifestError(CODE_BAD_EMIT, f"stage/{i}/emits/{j}", name))
    for i, d in enumerate(m.get("depends", [])):
        if d["plugin"] not in used:
            errs.append(ManifestError(CODE_BAD_DEPENDS, f"depends/{i}", d["plugin"]))
    for i, s in enumerate(m["schedule"]):
        if subjects.get(s["stage"]) != "catalog":
            errs.append(ManifestError(CODE_BAD_SCHEDULE, f"schedule/{i}/stage", s["stage"]))
    # T1-T5: the trusted keys of Epic 62 (below, as Go's trusted.go)
    errs += _trusted_rules(m, subjects)
    if files is None or errs:
        return errs
    return errs + _package_rules(m, files) + _trusted_package_rules(m, files)


def _package_rules(m: dict[str, Any], files: Files) -> list[ManifestError]:
    errs: list[ManifestError] = []
    for lang in ("en", "ar"):
        path = f"i18n/{lang}.json"
        raw = files(path)
        if raw is None:
            errs.append(ManifestError(CODE_MISSING_FILE, "strings", path))
            continue
        try:
            words = json.loads(raw)
            if not isinstance(words, dict):
                raise ValueError
        except ValueError:
            errs.append(ManifestError(CODE_MISSING_STRING, "strings", lang))
            continue
        for key, most in (("name", MAX_NAME), ("summary", MAX_SUMMARY)):
            w = words.get(m["strings"][key])
            if not isinstance(w, str) or not w.strip():
                errs.append(ManifestError(CODE_MISSING_STRING, f"strings/{key}", lang))
            elif len(w) > most:
                errs.append(ManifestError(CODE_STRING_TOO_LONG, f"strings/{key}", lang))
    for i, e in enumerate(m.get("event", [])):
        path = e["payload"]
        raw = files(path)
        if raw is None:
            errs.append(ManifestError(CODE_MISSING_FILE, f"event/{i}/payload", path))
            continue
        try:
            doc = json.loads(raw)
        except ValueError:
            doc = None
        if not isinstance(doc, dict) or doc.get("type") != "object":
            errs.append(ManifestError(CODE_BAD_EVENT, f"event/{i}/payload", path))
    props: dict[str, Any] = {}
    if "settings" in m:
        path = m["settings"]["schema"]
        raw = files(path)
        if raw is None:
            errs.append(ManifestError(CODE_MISSING_FILE, "settings/schema", path))
        else:
            try:
                doc = json.loads(raw)
                if not isinstance(doc, dict):
                    raise ValueError
                p = doc.get("properties")
                props = p if isinstance(p, dict) else {}
            except ValueError:
                errs.append(ManifestError(CODE_BAD_SETTINGS, "settings/schema", path))
    for i, s in enumerate(m["schedule"]):
        field = s["every_minutes_setting"]
        path = f"schedule/{i}/every_minutes_setting"
        if "settings" not in m:
            errs.append(ManifestError(CODE_BAD_SCHEDULE, path, "no settings"))
            continue
        p = props.get(field)
        if not isinstance(p, dict):
            errs.append(ManifestError(CODE_BAD_SCHEDULE, path, field))
            continue
        low = p.get("minimum")
        if p.get("type") != "integer" or not isinstance(low, int | float) or low < 15:
            errs.append(ManifestError(CODE_BAD_SCHEDULE, path, field))
    return errs


# --- Epic 62 story 62.01: screens, actions, data (Go's screen.go and trusted.go) ---------

#: the size limit of one screen document, and its longest string in characters
MAX_SCREEN_BYTES = 64 << 10
MAX_SCREEN_TEXT = 200
#: the size limit of an action's input schema
MAX_ACTION_INPUT = 16 << 10

_SOURCE_NAME = r"^[a-z][a-z0-9_]{0,31}$"
_FIELD_NAME = r"^[A-Za-z_][A-Za-z0-9_]{0,63}$"
_STATEMENT_NAME = r"^[a-z][a-z0-9_]*(\.[a-z0-9_]+)*$"
_LIBRARIES_SCOPE = r"^libraries \$[1-9][0-9]*$"
# the range form of a paged delete (README §6.1; story 62.05: the IN (SELECT … LIMIT $1)
# form plans a hash semi join over a scan of the whole table on Postgres 17)
_N = r"([a-z][a-z0-9_]*)"
_DELETE = re.compile(
    rf"^DELETE FROM {_N} WHERE {_N} > \$2 AND {_N} <= \( ?SELECT {_N} FROM \( ?SELECT {_N} "
    rf"FROM {_N} WHERE {_N} > \$2 ORDER BY {_N} LIMIT \$1 ?\) (?:AS )?[a-z][a-z0-9_]* "
    rf"ORDER BY {_N} DESC LIMIT 1 ?\) RETURNING {_N}$"
)
_DELETE_GROUPED = re.compile(
    rf"^DELETE FROM {_N} WHERE {_N} = \$3 AND {_N} > \$2 AND {_N} <= \( ?SELECT {_N} FROM "
    rf"\( ?SELECT {_N} FROM {_N} WHERE {_N} = \$3 AND {_N} > \$2 ORDER BY {_N} LIMIT \$1 ?\) "
    rf"(?:AS )?[a-z][a-z0-9_]* ORDER BY {_N} DESC LIMIT 1 ?\) RETURNING {_N}$"
)
#: (table groups, group column groups, key groups) of each form's match
_DELETE_GROUPS = {
    False: ((1, 6), (0, 0), (2, 3, 4, 5, 7, 8, 9, 10)),
    True: ((1, 7), (2, 8), (3, 4, 5, 6, 9, 10, 11, 12)),
}


@dataclass(frozen=True, slots=True)
class ScreenContext:
    """What a screen may name outside itself: its plugin's actions and screens, and its own
    path's parameters (``/review/studio/:videoId`` has ``videoId``)."""

    actions: frozenset[str] = frozenset()
    screens: frozenset[str] = frozenset()
    params: frozenset[str] = frozenset()


@cache
def _screen_schema() -> dict[str, Any]:
    doc: dict[str, Any] = json.loads(_data("screen.schema.json"))

    def check(n: dict[str, Any]) -> None:
        unknown = set(n) - _KEYWORDS
        if unknown:
            raise RuntimeError(
                f"screen schema keywords not read by the validators: {sorted(unknown)}"
            )
        for c in n.get("properties", {}).values():
            check(c)
        if "items" in n:
            check(n["items"])

    doc["root"] = {k: v for k, v in doc.items() if not k.startswith("x-")}
    for n in (doc["root"], doc["x-source"], *doc["x-blocks"].values()):
        check(n)
    return doc


@cache
def _screen_routes() -> dict[str, Any]:
    out: dict[str, Any] = json.loads(_data("screen-routes.json"))
    return out


@cache
def host_ops() -> frozenset[str]:
    """hostops.json: the host operations a trusted action may name (story 62.02)."""
    return frozenset(o["name"] for o in json.loads(_data("hostops.json"))["ops"])


@cache
def _core_routes() -> tuple[str, ...]:
    return tuple(json.loads(_data("core-routes.json"))["routes"])


def _walk_strings(v: Any, path: str, fn: Callable[[str, str], None]) -> None:
    if isinstance(v, str):
        fn(path, v)
    elif isinstance(v, dict):
        for k in sorted(v):
            _walk_strings(v[k], _join(path, k), fn)
    elif isinstance(v, list):
        for i, x in enumerate(v):
            _walk_strings(x, _join(path, str(i)), fn)


def _valid_binding(
    s: str, kinds: dict[str, str], filters: set[str], params: frozenset[str]
) -> bool:
    parts = s[1:].split(".")

    def field(ps: list[str]) -> bool:
        return 1 <= len(ps) <= 3 and all(_matches(_FIELD_NAME, p) for p in ps)

    kind = parts[0]
    if kind == "param":
        return len(parts) == 2 and parts[1] in params
    if kind == "filter":
        return len(parts) == 2 and parts[1] in filters
    if kind == "sel":
        if len(parts) < 3:
            return False
        k = kinds.get(parts[1])
        if len(parts) == 3 and parts[2] == "changed":
            return k == "transcript_line"
        return k in ("queue", "table", "lines") and field(parts[2:])
    if kind == "checked":
        return len(parts) == 2 and kinds.get(parts[1]) in ("table", "lines")
    if kind == "value":
        return len(parts) == 2 and kinds.get(parts[1]) in ("transcript_line", "form")
    if kind in ("row", "result"):
        return field(parts[1:])
    return False


def check_screen(raw: bytes, ctx: ScreenContext) -> tuple[list[str], list[ManifestError]]:
    """Check one screen@1 document against its plugin (Go's CheckScreen, check for check):
    the i18n keys it names (sorted, once each) and every refusal, each manifest_bad_screen
    with the path inside the document and a detail."""
    schema = _screen_schema()

    def bad(path: str, detail: str) -> ManifestError:
        return ManifestError(CODE_BAD_SCREEN, path, detail)

    if len(raw) > MAX_SCREEN_BYTES:
        return [], [bad("", "size")]
    try:
        doc = json.loads(raw)
    except ValueError:
        return [], [bad("", "not JSON")]
    errs: list[ManifestError] = []
    _check(schema["root"], doc, "", CODE_BAD_SCREEN, errs, True)
    if errs:
        return [], _as_screen_errors(errs)
    sources: dict[str, Any] = doc.get("sources") or {}
    for name in sorted(sources):
        if not _matches(_SOURCE_NAME, name):
            errs.append(bad(_join("sources", name), "name"))
            continue
        _check(
            schema["x-source"], sources[name], _join("sources", name), CODE_BAD_SCREEN, errs, True
        )
    blocks: list[dict[str, Any]] = doc["blocks"]
    kinds: dict[str, str] = {}
    for i, b in enumerate(blocks):
        path = f"blocks/{i}"
        _check(schema["x-blocks"][b["type"]], b, path, CODE_BAD_SCREEN, errs, True)
        if b["id"] in kinds:
            errs.append(bad(f"{path}/id", "duplicate " + b["id"]))
        kinds[b["id"]] = b["type"]
    if errs:
        return [], _as_screen_errors(errs)

    def text(path: str, s: str) -> None:
        if len(s) > MAX_SCREEN_TEXT:
            errs.append(bad(path, "length"))
        elif any(ord(c) < 0x20 or ord(c) == 0x7F for c in s):
            errs.append(bad(path, "control character"))

    _walk_strings(doc, "", text)
    keys: set[str] = set()
    filters: set[str] = set()

    def action(path: str, a: Any) -> None:
        if isinstance(a, str) and a not in ctx.actions:
            errs.append(bad(path, "action " + a))

    for name in sorted(sources):
        action(_join("sources", name) + "/action", sources[name].get("action"))
    reserved: set[str] = set(schema["x-keys"]["*"])
    buttons: list[tuple[str, dict[str, Any]]] = []

    def options(path: str, f: dict[str, Any]) -> None:
        if isinstance(f.get("label"), str):
            keys.add(f["label"])
        opts = f.get("options")
        if (f["kind"] == "select") != (opts is not None):
            errs.append(bad(path, "options only on a select"))
        for o in opts or []:
            keys.add(o[1])

    for i, b in enumerate(blocks):
        path = f"blocks/{i}"
        typ = b["type"]
        reserved.update(schema["x-keys"].get(typ, []))
        if isinstance(b.get("source"), str) and b["source"] not in sources:
            errs.append(bad(f"{path}/source", "source " + b["source"]))
        if isinstance(b.get("clip"), dict):
            action(f"{path}/clip/action", b["clip"].get("action"))
        if typ == "filters":
            for j, f in enumerate(b["fields"]):
                filters.add(f["key"])
                options(f"{path}/fields/{j}", f)
        elif typ == "form":
            for j, f in enumerate(b["fields"]):
                options(f"{path}/fields/{j}", f)
            buttons.append((f"{path}/submit", b["submit"]))
        elif typ == "table":
            for j, c in enumerate(b["columns"]):
                cpath = f"{path}/columns/{j}"
                keys.add(c["label"])
                has_clip = isinstance(c.get("clip"), dict)
                if (c["kind"] == "clip") != has_clip or (c["kind"] != "clip" and "value" not in c):
                    errs.append(bad(cpath, "a clip column has a clip, any other a value"))
                if has_clip:
                    action(f"{cpath}/clip/action", c["clip"].get("action"))
            buttons += [(f"{path}/buttons/{j}", x) for j, x in enumerate(b.get("buttons") or [])]
        elif typ == "actions":
            buttons += [(f"{path}/buttons/{j}", x) for j, x in enumerate(b["buttons"])]
        elif typ == "word_picker":
            if kinds.get(b["for"]) != "transcript_line":
                errs.append(bad(f"{path}/for", "not a transcript_line: " + b["for"]))
        elif typ == "notice":
            keys.add(b["text"])
    keys.add(doc["title"])
    taken: set[str] = set()
    for path, btn in buttons:
        keys.add(btn["label"])
        if isinstance(btn.get("confirm"), str):
            keys.add(btn["confirm"])
        n = sum(1 for k in ("action", "fix", "navigate") if k in btn)
        if n != 1 or ("action" not in btn and ("then" in btn or "args" in btn)):
            errs.append(bad(path, "one of action, fix or navigate"))
        action(f"{path}/action", btn.get("action"))
        fix = btn.get("fix")
        if isinstance(fix, dict) and kinds.get(fix["line"]) != "transcript_line":
            errs.append(bad(f"{path}/fix/line", "not a transcript_line: " + fix["line"]))
        nav = btn.get("navigate")
        if isinstance(nav, str) and nav not in ctx.screens:
            errs.append(bad(f"{path}/navigate", "screen " + nav))
        then = btn.get("then")
        if isinstance(then, str) and then.startswith("navigate:"):
            target = then.removeprefix("navigate:")
            if target not in ctx.screens:
                errs.append(bad(f"{path}/then", "screen " + target))
        key = btn.get("key")
        if isinstance(key, str):
            if key in reserved or key in taken:
                errs.append(bad(f"{path}/key", "key clash " + key))
            taken.add(key)

    def binding(path: str, s: str) -> None:
        if re.match(r"\$[a-z]", s) and not _valid_binding(s, kinds, filters, ctx.params):
            errs.append(bad(path, "binding " + s))

    _walk_strings(doc, "", binding)
    if errs:
        return [], errs
    return sorted(keys), []


def _as_screen_errors(errs: list[ManifestError]) -> list[ManifestError]:
    out = []
    for e in errs:
        d = e.detail if e.code == CODE_BAD_SCREEN else f"{e.code} {e.detail}".strip()
        out.append(ManifestError(CODE_BAD_SCREEN, e.path, d))
    return out


def _route_key(p: str) -> str:
    """A route with its parameters unnamed (``/review/studio/:videoId`` is ``…/:``)."""
    return "/".join(":" if s.startswith(":") else s for s in p.split("/"))


def _core_route_of(path: str) -> str:
    key = _route_key(path)
    for r in _core_routes():
        if r.endswith("/*"):
            base = _route_key(r[:-2])
            if key == base or key.startswith(base + "/"):
                return r
            continue
        if _route_key(r) == key:
            return r
    return ""


def _trusted_rules(m: dict[str, Any], subjects: dict[str, str]) -> list[ManifestError]:
    """T1-T5 (Go's trustedRules)."""
    t = m.get("trusted")
    if not t:
        return []
    errs: list[ManifestError] = []
    declared = t.get("host_ops", [])
    for i, op in enumerate(declared):
        if op not in host_ops():
            errs.append(ManifestError(CODE_BAD_ACTION, f"trusted/host_ops/{i}", op))
    actions: set[str] = set()
    for i, a in enumerate(t.get("action", [])):
        base = f"trusted/action/{i}"
        if a["name"] in actions:
            errs.append(ManifestError(CODE_BAD_ACTION, f"{base}/name", a["name"]))
        actions.add(a["name"])
        if a["kind"] == "statement":
            if "statement" not in a or "op" in a:
                errs.append(ManifestError(CODE_BAD_ACTION, f"{base}/statement", "kind statement"))
        elif a["kind"] == "host":
            if "op" not in a or "statement" in a:
                errs.append(ManifestError(CODE_BAD_ACTION, f"{base}/op", "kind host"))
            elif a["op"] not in declared:
                errs.append(ManifestError(CODE_BAD_ACTION, f"{base}/op", a["op"]))
    for i, a in enumerate(t.get("action", [])):
        u = a.get("undo")
        if u is not None and (u not in actions or u == a["name"]):
            errs.append(ManifestError(CODE_BAD_ACTION, f"trusted/action/{i}/undo", u))
    route = _screen_routes().get(m["id"])
    replaces = {_route_key(r) for r in (route or {}).get("replaces_core", [])}
    ids: set[str] = set()
    paths: set[str] = set()
    for i, s in enumerate(t.get("screen", [])):
        base = f"trusted/screen/{i}"
        if s["id"] in ids:
            errs.append(ManifestError(CODE_BAD_SCREEN, f"{base}/id", s["id"]))
        ids.add(s["id"])
        path = s["path"]
        if _route_key(path) in paths:
            errs.append(ManifestError(CODE_BAD_SCREEN, f"{base}/path", path))
        paths.add(_route_key(path))
        under = any(
            path == p or path.startswith(p + "/") for p in (route or {}).get("prefixes", [])
        )
        if route is None or not under:
            errs.append(ManifestError(CODE_BAD_SCREEN, f"{base}/path", path))
            continue
        core = _core_route_of(path)
        if core and _route_key(path) not in replaces:
            errs.append(ManifestError(CODE_BAD_SCREEN, f"{base}/path", core))
    catchup = t.get("catchup")
    if isinstance(catchup, dict):
        for stage in sorted(catchup):
            path = f"trusted/catchup/{stage}"
            if stage not in subjects:
                errs.append(ManifestError(CODE_INVALID, path, stage))
                continue
            v = catchup[stage]
            if not isinstance(v, str) or len(v) > 128 or not _matches(_STATEMENT_NAME, v):
                errs.append(ManifestError(CODE_INVALID, path, "statement"))
    writes = set((t.get("db") or {}).get("write", []))
    owns = t.get("owns", [])
    for i, o in enumerate(owns):
        if o not in writes:
            errs.append(ManifestError(CODE_BAD_DATA, f"trusted/owns/{i}", o))
    count: dict[str, int] = {}
    cats: set[str] = set()
    for i, d in enumerate(t.get("data", [])):
        base = f"trusted/data/{i}"
        if d["id"] in cats:
            errs.append(ManifestError(CODE_BAD_DATA, f"{base}/id", d["id"]))
        cats.add(d["id"])
        for j, tb in enumerate(d["tables"]):
            if tb not in owns:
                errs.append(ManifestError(CODE_BAD_DATA, f"{base}/tables/{j}", tb))
            count[tb] = count.get(tb, 0) + 1
        for j, e in enumerate(d.get("estimate", [])):
            if e not in d["tables"]:
                errs.append(ManifestError(CODE_BAD_DATA, f"{base}/estimate/{j}", e))
        if ("groups" in d) != ("group_key" in d):
            errs.append(ManifestError(CODE_BAD_DATA, f"{base}/group_key", "groups and group_key"))
        elif "group_key" in d and d["group_key"].split(".", 1)[0] not in d["tables"]:
            errs.append(ManifestError(CODE_BAD_DATA, f"{base}/group_key", d["group_key"]))
    for i, o in enumerate(owns):
        if count.get(o, 0) != 1:
            errs.append(ManifestError(CODE_BAD_DATA, f"trusted/owns/{i}", o))
    return errs


@dataclass(frozen=True, slots=True)
class _StatementFile:
    """One ``queries/<name>.sql`` as the package rules read it: its header, and its text
    with every run of white space one space."""

    mode: str
    scope: str
    tables: tuple[str, ...]
    text: str

    def has_scope(self, pattern: str = "", exact: str = "") -> bool:
        for s in self.scope.split(","):
            s = s.strip()
            if (pattern and _matches(pattern, s)) or (exact and s == exact):
                return True
        return False


def _read_statement(files: Files, name: str) -> _StatementFile | None:
    raw = files(f"queries/{name}.sql")
    if raw is None:
        return None
    lines = raw.decode("utf-8", "replace").split("\n")
    mode = scope = ""
    tables: list[str] = []
    i = 0
    while i < len(lines):
        line = lines[i].strip()
        if not line.startswith("--"):
            break
        i += 1
        k, sep, v = line[2:].partition(":")
        if not sep:
            continue
        k, v = k.strip(), v.strip()
        if k == "mode":
            mode = v
        elif k == "scope":
            scope = v
        elif k == "tables":
            tables = [x for x in (y.strip().removesuffix("*") for y in v.split(",")) if x]
    text = " ".join("\n".join(lines[i:]).split()).removesuffix(";")
    return _StatementFile(mode, scope, tuple(tables), text)


def _paged_delete(text: str, grouped: bool) -> str:
    """The table a delete statement pages through, "" when it is not the template (its
    range form, Go's pagedDelete)."""
    g = (_DELETE_GROUPED if grouped else _DELETE).match(text)
    if g is None:
        return ""
    tables, group, keys = _DELETE_GROUPS[grouped]
    if g[tables[0]] != g[tables[1]] or g[group[0]] != g[group[1]]:
        return ""
    if any(g[k] != g[keys[0]] for k in keys):
        return ""
    return str(g[1])


def _trusted_package_rules(m: dict[str, Any], files: Files) -> list[ManifestError]:
    """T6-T10 (Go's trustedPackageRules)."""
    t = m.get("trusted")
    if not t:
        return []
    errs: list[ManifestError] = []
    words: dict[str, dict[str, Any]] = {}
    for lang in ("en", "ar"):
        raw = files(f"i18n/{lang}.json")
        if raw is None:
            continue
        try:
            w = json.loads(raw)
        except ValueError:
            continue
        if isinstance(w, dict):
            words[lang] = w

    def need(key: str, path: str) -> None:
        for lang in ("en", "ar"):
            w = words.get(lang, {}).get(key)
            if not isinstance(w, str) or not w.strip():
                errs.append(ManifestError(CODE_MISSING_STRING, path, lang))

    actions: set[str] = set()
    for i, a in enumerate(t.get("action", [])):
        base = f"trusted/action/{i}"
        actions.add(a["name"])
        raw = files(a["input"])
        if raw is None:
            errs.append(ManifestError(CODE_MISSING_FILE, f"{base}/input", a["input"]))
        elif len(raw) > MAX_ACTION_INPUT:
            errs.append(ManifestError(CODE_BAD_ACTION, f"{base}/input", "size"))
        else:
            try:
                doc = json.loads(raw)
            except ValueError:
                doc = None
            if not isinstance(doc, dict):
                errs.append(ManifestError(CODE_BAD_ACTION, f"{base}/input", a["input"]))
        if "confirm" in a:
            need(a["confirm"], f"{base}/confirm")
        name = a.get("statement")
        if name is None:
            continue
        st = _read_statement(files, name)
        # a reviewer's read is scoped to the libraries they may see
        unscoped = (
            st is not None
            and a["role"] == "reviewer"
            and st.mode == "read"
            and not st.has_scope(_LIBRARIES_SCOPE)
        )
        if st is None or st.mode not in ("read", "write") or unscoped:
            errs.append(ManifestError(CODE_BAD_ACTION, f"{base}/statement", name))
    screens = frozenset(s["id"] for s in t.get("screen", []))
    for i, s in enumerate(t.get("screen", [])):
        base = f"trusted/screen/{i}"
        if "nav" in s:
            need(s["nav"]["label"], f"{base}/nav/label")
        raw = files(s["file"])
        if raw is None:
            errs.append(ManifestError(CODE_MISSING_FILE, f"{base}/file", s["file"]))
            continue
        params = frozenset(seg[1:] for seg in s["path"].split("/") if seg.startswith(":"))
        keys, serrs = check_screen(raw, ScreenContext(frozenset(actions), screens, params))
        errs += [
            ManifestError(CODE_BAD_SCREEN, f"{base}/file", f"{e.path} {e.detail}".strip())
            for e in serrs
        ]
        for k in keys:
            need(k, f"{base}/file")
    for i, d in enumerate(t.get("data", [])):
        base = f"trusted/data/{i}"
        for k in ("label", "what", "on_delete"):
            need(d[k], f"{base}/{k}")
        for k in ("count", "examples", "groups"):
            if k not in d:
                continue
            st = _read_statement(files, d[k])
            if st is None or st.mode != "read":
                errs.append(ManifestError(CODE_BAD_DATA, f"{base}/{k}", d[k]))
        covered: set[str] = set()
        for j, name in enumerate(d["delete"]):
            path = f"{base}/delete/{j}"
            names = [name, name + "_group"] if "groups" in d else [name]
            for n, sn in enumerate(names):
                st = _read_statement(files, sn)
                if (
                    st is None
                    or st.mode != "write"
                    or not st.has_scope(exact="inventory")
                    or len(st.tables) != 1
                    or st.tables[0] not in d["tables"]
                    or _paged_delete(st.text, n == 1) != st.tables[0]
                ):
                    errs.append(ManifestError(CODE_BAD_DATA, path, sn))
                    continue
                covered.add(st.tables[0])
        for tb in d["tables"]:
            if tb not in covered:
                errs.append(ManifestError(CODE_BAD_DATA, f"{base}/tables", tb))
    catchup = t.get("catchup")
    if isinstance(catchup, dict):
        for stage in sorted(catchup):
            st = _read_statement(files, catchup[stage])
            if st is None or st.mode != "read":
                errs.append(ManifestError(CODE_INVALID, f"trusted/catchup/{stage}", catchup[stage]))
    return errs
