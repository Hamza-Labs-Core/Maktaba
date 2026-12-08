"""Build and check a first-party plugin's named statements (Epic 54, story 54.24 §1).

``sync <plugin>`` reads every SQL text the plugin's code passes to its database
(``fetch``, ``fetchrow``, ``fetchval``, ``execute``, ``executemany``) in its own package
and in the modules its ``statements.toml`` lists, and writes ``queries/<name>.sql`` for
each, with a header from the statement's parse tree: ``mode`` (read or write), the tables
it reads and writes, and its ``scope``: every check the API runs against the job's token,
one for each id that binds a write's rows and for each ``$n`` a column of an owner table
is compared to (README §15.12, ``write_scope.py`` and ``scope_tables.toml``). Names
already given are kept.

``check <plugin>|--all`` (CI) fails when ``queries/`` is not what ``sync`` would write
(a header missing a check included), when a read compares a column of an unlisted table,
or an id-named column with no kind, to a ``$n``,
when a statement touches a table outside the manifest's ``[trusted] db.read`` /
``db.write``, writes a queue table or ``videos.state`` (only the engine writes those,
README §15.3), or when the code builds a statement's text at run time (an f-string or a
``+`` of variables): such a statement can never be registered, so the call site must pass
one constant text per statement.

The statements a ``[[trusted.data]]`` category names (Epic 62 story 62.05, README §6.1)
have no call site: ``check`` keeps them, checks their headers, and checks that ``owns`` is
covered by exactly one category and that every delete is the paged keyset form
(``DELETE FROM t WHERE [g = $3 AND] pk > $2 AND pk <= (SELECT pk FROM (SELECT pk FROM t
WHERE [g = $3 AND] pk > $2 ORDER BY pk LIMIT $1) page ORDER BY pk DESC LIMIT 1) RETURNING
pk``, never ``pk IN (SELECT …)`` nor ``$n IS NULL OR``) with the ``inventory`` scope. With
``--db sqlite`` and/or ``--db postgres`` it also checks them against a migrated database:
the cascade walk (no ``CASCADE``/``SET NULL`` key from a table outside the category), an
index ``(group column, primary key)`` behind each grouped delete, and leaf tables first.

Run from the pipeline's environment, with the SQL parser::

    cd pipeline && uv run --with pglast==8.7 python ../tools/plugins/statements_build.py check --all
"""

from __future__ import annotations

import argparse
import ast
import importlib.util
import os
import re
import sys
import tomllib
from collections.abc import Iterator, Sequence
from dataclasses import dataclass
from pathlib import Path
from typing import Any

ROOT = Path(__file__).resolve().parents[2]
FIRST_PARTY = ROOT / "plugins" / "first-party"
sys.path.insert(0, str(ROOT / "plugins" / "sdk" / "python"))

from maktaba_plugin_sdk.statements import (  # noqa: E402
    ROW_SCOPES,
    Statement,
    StatementError,
    key,
    parse_file,
    parse_scope,
    render_file,
    render_scope,
)

sys.path.insert(0, str(Path(__file__).resolve().parent))
import write_scope  # noqa: E402

DB_METHODS = {"fetch", "fetchrow", "fetchval", "execute", "executemany"}
_SQL_START = re.compile(r"^\s*(SELECT|INSERT|UPDATE|DELETE|WITH|VALUES)\b", re.I)

#: tables only the queue engine writes (README §15.3): never a plugin's
ENGINE_TABLES = frozenset(
    {
        "processing_jobs",
        "job_stages",
        "job_events",
        "worker_pools",
        "workers",
        "cluster_node_stages",
        "events",
        "plugin_invocations",
        "plugin_grants",
        "plugin_installs",
        "app_settings",
        "home_secrets",
    }
)
#: tables a statement may read without listing them (rules: settings, scope-checked)
SETTINGS_TABLE = "app_settings"


@dataclass(frozen=True)
class Found:
    text: str | None
    file: str
    line: int
    func: str
    why: str = ""


def _const(node: ast.AST, names: dict[str, list[ast.AST]]) -> list[str] | None:
    """The constant texts an expression can take, or None when it is built at run time.
    An f-string counts when each of its parts is a constant (a module's ``SUCCESS``)."""
    if isinstance(node, ast.Constant) and isinstance(node.value, str | int):
        return [str(node.value)]
    if isinstance(node, ast.JoinedStr):
        acc = [""]
        for part in node.values:
            if isinstance(part, ast.FormattedValue):
                if part.format_spec is not None or part.conversion not in (-1, 115):
                    return None
                c = _const(part.value, names)
            else:
                c = _const(part, names)
            if c is None:
                return None
            acc = [a + b for a in acc for b in c]
        return acc
    if isinstance(node, ast.BinOp) and isinstance(node.op, ast.Add):
        a, b = _const(node.left, names), _const(node.right, names)
        if a is None or b is None:
            return None
        return [x + y for x in a for y in b]
    if isinstance(node, ast.IfExp):
        a, b = _const(node.body, names), _const(node.orelse, names)
        return None if a is None or b is None else a + b
    if isinstance(node, ast.Name) and node.id not in names and node.id in _IMPORTED:
        return [_IMPORTED[node.id]]
    if isinstance(node, ast.Name) and node.id in names:
        others = {k: x for k, x in names.items() if k != node.id}
        out: list[str] = []
        appends: list[list[str]] = []
        for v in names[node.id]:
            if isinstance(v, _Append):
                c = _const(v.value, others)
                if c is None:
                    return None
                appends.append(c)
                continue
            c = _const(v, others)
            if c is None:
                return None
            out += c
        # ``name += <text>`` in a branch: each append taken or not, in order (a statement
        # with an optional clause, as ``AND s.transcript_id = $2``)
        for suffixes in appends:
            out = out + [x + y for x in out for y in suffixes]
            if len(out) > 64:
                return None
        return out
    return None


class _Append(ast.AST):
    """``name += value``: a text the name may have had appended (see :func:`_const`)."""

    def __init__(self, value: ast.AST) -> None:
        super().__init__()
        self.value = value


#: names a scanned module imported as constant strings (``from ..x import SUCCESS``)
_IMPORTED: dict[str, str] = {}


def _imports(tree: ast.Module, module: str) -> dict[str, str]:
    """The string constants a module imports by name, read from the modules themselves."""
    import importlib

    out: dict[str, str] = {}
    pkg = module.rsplit(".", 1)[0] if "." in module else module
    for n in tree.body:
        if not isinstance(n, ast.ImportFrom):
            continue
        base = n.module or ""
        if n.level:
            parts = pkg.split(".")
            parts = parts[: len(parts) - (n.level - 1)] if n.level > 1 else parts
            base = ".".join(parts) + ("." + base if base else "")
        try:
            mod = importlib.import_module(base)
        except Exception:  # noqa: BLE001 - not importable here: its names stay unknown
            continue
        for a in n.names:
            v = getattr(mod, a.name, None)
            if isinstance(v, str | int) and not isinstance(v, bool):
                out[a.asname or a.name] = str(v)
    return out


def _assigns(body: list[ast.stmt]) -> dict[str, list[ast.AST]]:
    out: dict[str, list[ast.AST]] = {}
    for st in body:
        for n in ast.walk(st) if not isinstance(st, ast.FunctionDef | ast.AsyncFunctionDef) else ():
            if (
                isinstance(n, ast.Assign)
                and len(n.targets) == 1
                and isinstance(n.targets[0], ast.Name)
            ):
                out.setdefault(n.targets[0].id, []).append(n.value)
            elif isinstance(n, ast.AnnAssign) and isinstance(n.target, ast.Name) and n.value:
                out.setdefault(n.target.id, []).append(n.value)
    return out


def scan_source(
    src: str, file: str, *, module: str = "", only: set[str] | None = None
) -> list[Found]:
    """Every statement text passed to a database method in ``src``; ``only`` limits the scan
    to those top-level functions (a shared module whose other functions serve other stages)."""
    tree = ast.parse(src)
    _IMPORTED.clear()
    if module:
        _IMPORTED.update(_imports(tree, module))
    module_names = _assigns(tree.body)
    found: list[Found] = []

    def visit(node: ast.AST, func: str, names: dict[str, list[ast.AST]]) -> None:
        for child in ast.iter_child_nodes(node):
            if isinstance(child, ast.FunctionDef | ast.AsyncFunctionDef):
                if only is not None and func == "module" and child.name not in only:
                    continue
                local = dict(names)
                for k, v in _assigns(child.body).items():
                    local[k] = v
                for n in ast.walk(child):
                    if (
                        isinstance(n, ast.Assign)
                        and len(n.targets) == 1
                        and isinstance(n.targets[0], ast.Name)
                    ):
                        local.setdefault(n.targets[0].id, [])
                        if n.value not in local[n.targets[0].id]:
                            local[n.targets[0].id].append(n.value)
                    elif (
                        isinstance(n, ast.AugAssign)
                        and isinstance(n.op, ast.Add)
                        and isinstance(n.target, ast.Name)
                    ):
                        local.setdefault(n.target.id, []).append(_Append(n.value))
                visit(child, child.name, local)
                continue
            if (
                isinstance(child, ast.Call)
                and isinstance(child.func, ast.Attribute)
                and child.func.attr in DB_METHODS
                and child.args
            ):
                texts = _const(child.args[0], names)
                if texts is None:
                    arg = child.args[0]
                    if isinstance(arg, ast.JoinedStr | ast.BinOp):
                        found.append(Found(None, file, child.lineno, func, "built at run time"))
                    elif isinstance(arg, ast.Name | ast.Attribute | ast.Subscript | ast.Call):
                        found.append(Found(None, file, child.lineno, func, "not a constant text"))
                else:
                    for t in texts:
                        if _SQL_START.match(t):
                            found.append(Found(t, file, child.lineno, func))
            visit(child, func, names)

    visit(tree, "module", module_names)
    return found


def _module_file(dotted: str) -> Path:
    spec = importlib.util.find_spec(dotted)
    if spec is None or spec.origin is None:
        raise SystemExit(f"statements.toml: no module {dotted}")
    return Path(spec.origin)


def plugin_dirs() -> list[Path]:
    if not FIRST_PARTY.is_dir():
        return []
    return sorted(p for p in FIRST_PARTY.iterdir() if (p / "manifest.toml").is_file())


def sources(plugin: Path) -> Iterator[tuple[Path, str, str, set[str] | None]]:
    """``(file, label, module, only)`` for the plugin's own code and the shared modules its
    ``statements.toml`` lists (``"pkg.mod"`` or ``"pkg.mod:fn1,fn2"``)."""
    src = plugin / "src"
    for f in sorted(src.rglob("*.py")):
        rel = f.relative_to(src).with_suffix("")
        mod = ".".join(p for p in rel.parts if p != "__init__")
        yield f, (str(f.relative_to(ROOT)) if f.is_relative_to(ROOT) else str(f)), mod, None
    cfg = plugin / "statements.toml"
    if cfg.is_file():
        for entry in tomllib.loads(cfg.read_text())["modules"]:
            dotted, _, fns = entry.partition(":")
            only = {x.strip() for x in fns.split(",") if x.strip()} or None
            yield _module_file(dotted), dotted, dotted, only


def worker_functions(plugin: Path) -> set[str]:
    """``worker`` of statements.toml: the plugin's functions that run in the worker, never
    in the runner (a stage's ``refresh``: rules read and upkeep queued before each stage
    selection). They use the worker's own database connection, so their statements are
    neither registered nor checked."""
    cfg = plugin / "statements.toml"
    if not cfg.is_file():
        return set()
    return {str(x) for x in tomllib.loads(cfg.read_text()).get("worker", [])}


def extract(plugin: Path) -> tuple[list[Found], list[Found]]:
    ok: list[Found] = []
    bad: list[Found] = []
    worker = worker_functions(plugin)
    for f, label, mod, only in sources(plugin):
        for x in scan_source(f.read_text(encoding="utf-8"), label, module=mod, only=only):
            if only is None and x.func in worker:
                continue
            (bad if x.text is None else ok).append(x)
    return ok, bad


# --- the parse tree --------------------------------------------------------------------


def analyse(text: str) -> tuple[str, tuple[str, ...], tuple[str, ...], str, int, list[str]]:
    """``(mode, reads, writes, scope, scope_arg, problems)`` from the statement's parse tree."""
    from pglast import ast as pg
    from pglast import parse_sql
    from pglast.visitors import Visitor

    problems: list[str] = []
    try:
        stmts = parse_sql(text)
    except Exception as exc:  # noqa: BLE001 - a parse error is reported with the statement
        return "read", (), (), "catalog", 0, [f"does not parse: {exc}"]
    if len(stmts) != 1:
        problems.append("one statement per text")

    class V(Visitor):  # type: ignore[misc]
        def __init__(self) -> None:
            self.rels: list[str] = []
            self.targets: list[str] = []
            self.ctes: set[str] = set()
            self.locks = False
            self.settings_args: list[int] = []
            self.state_write = False

        def visit_RangeVar(self, ancestors: Any, node: Any) -> None:  # noqa: N802
            self.rels.append(node.relname)

        def visit_CommonTableExpr(self, ancestors: Any, node: Any) -> None:  # noqa: N802
            self.ctes.add(node.ctename)

        def visit_LockingClause(self, ancestors: Any, node: Any) -> None:  # noqa: N802
            self.locks = True

        def visit_InsertStmt(self, ancestors: Any, node: Any) -> None:  # noqa: N802
            self.targets.append(node.relation.relname)

        def visit_UpdateStmt(self, ancestors: Any, node: Any) -> None:  # noqa: N802
            self.targets.append(node.relation.relname)
            if node.relation.relname == "videos":
                for t in node.targetList or ():
                    if getattr(t, "name", None) == "state":
                        self.state_write = True

        def visit_DeleteStmt(self, ancestors: Any, node: Any) -> None:  # noqa: N802
            self.targets.append(node.relation.relname)

        def visit_A_Expr(self, ancestors: Any, node: Any) -> None:  # noqa: N802
            if not isinstance(node.name, tuple) or len(node.name) != 1:
                return
            if getattr(node.name[0], "sval", None) != "=":
                return
            for col, par in ((node.lexpr, node.rexpr), (node.rexpr, node.lexpr)):
                if isinstance(col, pg.ColumnRef) and isinstance(par, pg.ParamRef):
                    fields = [getattr(f, "sval", "") for f in col.fields]
                    if fields and fields[-1] == "key" and "app_settings" in self.rels:
                        self.settings_args.append(par.number)

    v = V()
    v(stmts)
    tables = {r for r in v.rels if r not in v.ctes}
    writes = {t for t in v.targets if t not in v.ctes}
    if v.locks:
        writes |= tables  # SELECT … FOR UPDATE needs UPDATE on what it locks
    reads = tables - writes
    if v.state_write:
        problems.append("writes videos.state (only the engine writes it)")
    mode = "write" if writes else "read"
    # the settings key a rules read names; every other check comes from scope_tables.toml
    # (read_checks, write_checks)
    scope, arg = "catalog", 0
    if "app_settings" in tables and len(set(v.settings_args)) == 1:
        scope, arg = "settings", v.settings_args[0]
    return mode, tuple(sorted(reads)), tuple(sorted(writes)), scope, arg, problems


# --- the data inventory (Epic 62 story 62.05, README §6.1) ------------------------------

#: the delete statements' scope: the plugin API never serves them, only the core's delete
INVENTORY = "inventory"
#: the foreign key actions that change rows of the referencing table when a row goes
_WRITING_FK = frozenset({"cascade", "set null", "set default"})
_PAGED = (
    "DELETE FROM t WHERE [g = $3 AND] pk > $2 AND pk <= (SELECT pk FROM (SELECT pk FROM t"
    " WHERE [g = $3 AND] pk > $2 ORDER BY pk LIMIT $1) page ORDER BY pk DESC LIMIT 1)"
    " RETURNING pk"
)


def data_categories(trusted: dict[str, Any]) -> list[dict[str, Any]]:
    return [dict(d) for d in trusted.get("data") or () if isinstance(d, dict)]


def grouped(cat: dict[str, Any]) -> bool:
    return bool(cat.get("groups") or cat.get("group_key"))


def _deletes(cat: dict[str, Any]) -> list[str]:
    """The category's delete statements: the ungrouped in order, then the grouped twins."""
    names = [str(n) for n in cat.get("delete") or ()]
    return names + ([f"{n}_group" for n in names] if grouped(cat) else [])


def data_statement_names(trusted: dict[str, Any]) -> set[str]:
    """The statements ``[[trusted.data]]`` names: no stage's code runs them (the screens
    and the core's data delete do), so ``queries/`` holds them without a call site. A
    grouped category's deletes and count have ``_group`` twins."""
    out: set[str] = set()
    for c in data_categories(trusted):
        for k in ("count", "examples", "groups"):
            if c.get(k):
                out.add(str(c[k]))
        out.update(_deletes(c))
        if grouped(c) and c.get("count"):
            out.add(f"{c['count']}_group")
    return out


def declared_names(trusted: dict[str, Any]) -> set[str]:
    """The statements ``queries/`` holds without a call site: the data categories' and the
    ``catchup`` reads (Epic 62 story 62.09: ``component_catchup`` runs them, never a stage's
    code), each written by hand and checked against its header."""
    out = data_statement_names(trusted)
    catchup = trusted.get("catchup") or {}
    if isinstance(catchup, dict):
        out.update(str(v) for v in catchup.values() if v)
    return out


def declared_header(st: Statement) -> list[str]:
    """A declared statement's header against its parse tree (mode and tables)."""
    mode, reads, writes, _scope, _arg, probs = analyse(key(st.text))
    out = list(probs)
    if (st.mode, st.reads, st.writes) != (mode, reads, writes):
        out.append(
            f"header says {st.mode} {st.tables}, the text is {mode}"
            f" {tuple(sorted(set(reads) | set(writes)))}"
        )
    return out


@dataclass(frozen=True)
class Paged:
    """A delete in the paged keyset form: its table, the key it pages by and the column a
    grouped one selects its group by (None: ungrouped)."""

    table: str
    key: str
    group: str | None


def _name(v: Any) -> str:
    return str(getattr(v, "name", v))


def _col(node: Any) -> str | None:
    from pglast import ast as pg

    if isinstance(node, pg.ColumnRef):
        f = [getattr(x, "sval", None) for x in node.fields]
        if f and all(isinstance(x, str) for x in f):
            return str(f[-1])
    return None


def _param(node: Any) -> int | None:
    from pglast import ast as pg

    return int(node.number) if isinstance(node, pg.ParamRef) else None


def _op(node: Any) -> tuple[str, Any, Any] | None:
    from pglast import ast as pg

    if not isinstance(node, pg.A_Expr) or not isinstance(node.name, tuple) or len(node.name) != 1:
        return None
    if _name(node.kind) != "AEXPR_OP":
        return None
    return str(getattr(node.name[0], "sval", "")), node.lexpr, node.rexpr


def _null_or(tree: Any) -> bool:
    """Whether the text has an ``… IS NULL OR …`` (a generic plan of it scans the table)."""
    from pglast import ast as pg
    from pglast.visitors import Visitor

    found: list[bool] = []

    class V(Visitor):  # type: ignore[misc]
        def visit_BoolExpr(self, ancestors: Any, node: Any) -> None:  # noqa: N802
            if _name(node.boolop) == "OR_EXPR" and any(
                isinstance(a, pg.NullTest) for a in node.args or ()
            ):
                found.append(True)

    V()(tree)
    return bool(found)


def _conds(w: Any) -> list[Any]:
    from pglast import ast as pg

    if isinstance(w, pg.BoolExpr) and _name(w.boolop) == "AND_EXPR":
        return list(w.args or ())
    return [] if w is None else [w]


def _page_select(sel: Any, table: str) -> tuple[str, str | None, str]:
    """The page: ``SELECT pk FROM t WHERE [g = $3 AND] pk > $2 ORDER BY pk LIMIT $1``;
    ``(pk, group column, why not)``."""
    from pglast import ast as pg

    if not isinstance(sel, pg.SelectStmt):
        return "", None, f"is not the paged form {_PAGED}"
    from_ = sel.fromClause or ()
    if len(from_) != 1 or not isinstance(from_[0], pg.RangeVar) or from_[0].relname != table:
        return "", None, f"pages another table than it deletes from ({table})"
    targets = sel.targetList or ()
    pk = _col(targets[0].val) if len(targets) == 1 else None
    if pk is None:
        return "", None, "selects more than the key it pages by"
    cursor = False
    group: str | None = None
    for c in _conds(sel.whereClause):
        op = _op(c)
        if op is None:
            return "", None, f"has a condition outside the paged form {_PAGED}"
        name, left, right = op
        if name == ">" and _col(left) == pk and _param(right) == 2:
            cursor = True
        elif name == "=" and _col(left) is not None and _param(right) == 3 and group is None:
            group = _col(left)
        else:
            return "", None, f"has a condition outside the paged form {_PAGED}"
    if not cursor:
        return "", None, f"has no keyset cursor ({pk} > $2): each batch would rescan deleted rows"
    sort = sel.sortClause or ()
    if len(sort) != 1 or _col(sort[0].node) != pk:
        return "", None, f"is not ordered by {pk}"
    if _name(sort[0].sortby_dir) not in ("SORTBY_DEFAULT", "SORTBY_ASC"):
        return "", None, f"is not ordered by {pk} ascending"
    if _param(sel.limitCount) != 1 or sel.limitOffset is not None:
        return "", None, "is not limited to $1 rows"
    return pk, group, ""


def paged(text: str) -> tuple[Paged | None, str]:
    """The paged keyset form of a delete (README §6.1, in its range form), or why the text
    is not it::

        DELETE FROM t WHERE [g = $3 AND] pk > $2 AND pk <= (
          SELECT pk FROM (SELECT pk FROM t WHERE [g = $3 AND] pk > $2
                          ORDER BY pk LIMIT $1) page
          ORDER BY pk DESC LIMIT 1)
        RETURNING pk

    The batch is the range from the cursor to the page's last key, so the delete is an
    index range scan; ``pk IN (SELECT … LIMIT $1)`` plans a hash semi join over a scan of
    the whole table on Postgres 17 and is refused.
    """
    from pglast import ast as pg
    from pglast import parse_sql

    try:
        stmts = parse_sql(text)
    except Exception as exc:  # noqa: BLE001 - reported with the statement
        return None, f"does not parse: {exc}"
    if len(stmts) != 1 or not isinstance(stmts[0].stmt, pg.DeleteStmt):
        return None, "is not one DELETE"
    if _null_or(stmts):
        return None, "has an `IS NULL OR` form, which defeats the index in a generic plan"
    d = stmts[0].stmt
    table = d.relation.relname
    if d.usingClause or d.withClause:
        return None, f"is not the paged form {_PAGED}"
    w = d.whereClause
    if isinstance(w, pg.SubLink) and _name(w.subLinkType) == "ANY_SUBLINK":
        return None, (
            "uses the `pk IN (SELECT … LIMIT $1)` form, which plans a full scan of the table"
            f" on Postgres: use the range form {_PAGED}"
        )
    pk: str | None = None
    cursor = False
    group: str | None = None
    page: Any = None
    for c in _conds(w):
        op = _op(c)
        if op is None:
            return None, f"has a condition outside the paged form {_PAGED}"
        name, left, right = op
        col = _col(left)
        if name == ">" and col is not None and _param(right) == 2 and not cursor:
            cursor, pk = True, pk or col
            if pk != col:
                return None, f"pages by {col} and {pk}"
        elif name == "<=" and col is not None and isinstance(right, pg.SubLink) and page is None:
            if _name(right.subLinkType) != "EXPR_SUBLINK":
                return None, f"is not the paged form {_PAGED}"
            page, pk = right.subselect, pk or col
            if pk != col:
                return None, f"pages by {col} and {pk}"
        elif name == "=" and col is not None and _param(right) == 3 and group is None:
            group = col
        else:
            return None, f"has a condition outside the paged form {_PAGED}"
    if not cursor or pk is None:
        return None, "has no keyset cursor (pk > $2): each batch would rescan deleted rows"
    if page is None:
        return None, f"has no page bound (pk <= the page's last key): {_PAGED}"
    # the page's last key: SELECT pk FROM (<page>) alias ORDER BY pk DESC LIMIT 1
    targets = page.targetList or ()
    from_ = page.fromClause or ()
    sort = page.sortClause or ()
    lim = page.limitCount
    one = isinstance(lim, pg.A_Const) and getattr(lim.val, "ival", None) == 1
    if (
        len(targets) != 1
        or _col(targets[0].val) != pk
        or len(from_) != 1
        or not isinstance(from_[0], pg.RangeSubselect)
        or page.whereClause is not None
        or len(sort) != 1
        or _col(sort[0].node) != pk
        or _name(sort[0].sortby_dir) != "SORTBY_DESC"
        or not one
    ):
        return None, f"does not bound the batch by the page's last key: {_PAGED}"
    inner_pk, inner_group, why = _page_select(from_[0].subquery, table)
    if why:
        return None, why
    if inner_pk != pk:
        return None, f"pages by {inner_pk} inside and {pk} outside"
    if inner_group != group:
        return None, "selects its group ($3) in the page and the delete differently"
    rc = getattr(d, "returningClause", None)
    ret = (rc.exprs if rc is not None else getattr(d, "returningList", None)) or ()
    if len(ret) != 1 or _col(ret[0].val) != pk:
        return None, f"does not return {pk} alone"
    return Paged(table, pk, group), ""


def data_checks(trusted: dict[str, Any], sts: dict[str, Statement]) -> list[str]:
    """README §6.1 checks 1 and 2, which need no database: ``owns`` is covered once and
    written, and every delete is the paged form with the inventory scope, one table each,
    covering the category's tables."""
    cats = data_categories(trusted)
    out: list[str] = []
    owns = [str(x) for x in trusted.get("owns") or ()]
    write = set((trusted.get("db") or {}).get("write") or ())
    for t in owns:
        n = sum(t in (c.get("tables") or ()) for c in cats)
        if n != 1:
            out.append(f"[trusted] owns {t}: in {n} data categories, not exactly one")
        if t not in write:
            out.append(f"[trusted] owns {t}, which is not in db.write")
    for c in cats:
        cid = c.get("id")
        tables = [str(x) for x in c.get("tables") or ()]
        for t in tables:
            if t not in owns:
                out.append(f"data {cid}: table {t} is not in [trusted] owns")
        covered: set[str] = set()
        for n in _deletes(c):
            st = sts.get(n)
            if st is None:
                out.append(f"data {cid}: no statement {n} in queries/")
                continue
            if st.mode != "write" or st.scope != INVENTORY or st.also:
                out.append(f"data {cid}: {n} is not a write with the scope inventory alone")
            if len(st.writes) != 1 or st.writes[0] not in tables:
                out.append(f"data {cid}: {n} writes {st.writes}, not one of {tables}")
            p, why = paged(key(st.text))
            if p is None:
                out.append(f"data {cid}: {n} {why}")
                continue
            if p.table not in tables:
                out.append(f"data {cid}: {n} deletes from {p.table}, outside the category")
            covered.add(p.table)
            if n.endswith("_group") and p.group is None:
                out.append(f"data {cid}: {n} selects no group ($3)")
            if not n.endswith("_group") and p.group is not None:
                out.append(f"data {cid}: {n} selects a group; the ungrouped delete takes none")
        for t in sorted(set(tables) - covered):
            out.append(f"data {cid}: no delete statement covers {t}")
        for k in ("count", "examples", "groups"):
            n = c.get(k)
            if n and (sts.get(str(n)) is None or sts[str(n)].mode != "read"):
                out.append(f"data {cid}: {k} {n} is not a read in queries/")
    return out


@dataclass(frozen=True)
class ForeignKey:
    table: str
    ref: str
    #: cascade, set null, set default, restrict or no action
    on_delete: str


@dataclass
class Schema:
    """What the data checks read of a migrated database's catalog."""

    dialect: str
    primary_keys: dict[str, tuple[str, ...]]
    foreign_keys: list[ForeignKey]
    #: table -> the column lists of its full (not partial) indexes, the primary key's too
    indexes: dict[str, list[tuple[str, ...]]]


def pages_by_key(pk: tuple[str, ...], p: Paged) -> bool:
    """Whether a paged delete walks its table's primary key: the key itself; or, for a
    primary key of two columns (Epic 62 story 62.09: a fix run's videos, (run_id, video_id)),
    its first column when the delete takes no group (each page then ends with a whole key
    value: every row up to it goes, so a page may be larger than the batch, and none is
    left behind), and the second when the group is the first (the primary key serves it)."""
    if pk == (p.key,):
        return True
    if len(pk) == 2 and p.group is None:
        return pk[0] == p.key
    return len(pk) == 2 and pk == (p.group, p.key)


def data_db_checks(trusted: dict[str, Any], sts: dict[str, Statement], schema: Schema) -> list[str]:
    """README §6.1 checks 3 to 5 against a migrated database: the cascade walk, the index
    behind each delete, and leaf tables first."""
    out: list[str] = []
    for c in data_categories(trusted):
        cid = c.get("id")
        tables = {str(x) for x in c.get("tables") or ()}
        for fk in schema.foreign_keys:
            if fk.ref in tables and fk.on_delete in _WRITING_FK and fk.table not in tables:
                out.append(
                    f"data {cid}: {fk.table} references {fk.ref} ON DELETE"
                    f" {fk.on_delete.upper()} and is outside the category"
                )
        order: list[str] = []
        for n in _deletes(c):
            st = sts.get(n)
            p = paged(key(st.text))[0] if st is not None else None
            if p is None:
                continue  # data_checks reports it
            if not n.endswith("_group"):
                order.append(p.table)
            pk = schema.primary_keys.get(p.table)
            if pk is None:
                out.append(f"data {cid}: {n}: no table {p.table} in the database")
                continue
            if not pages_by_key(pk, p):
                out.append(f"data {cid}: {n} pages by {p.key}, not {p.table}'s primary key {pk}")
                continue
            served = any(ix[:2] == (p.group, p.key) for ix in schema.indexes.get(p.table, ()))
            if p.group is not None and p.group != p.key and not served:
                out.append(
                    f"data {cid}: {n}: no index on {p.table} ({p.group}, {p.key}) serves"
                    " the grouped delete"
                )
        pos = {t: i for i, t in enumerate(order)}
        for fk in schema.foreign_keys:
            if fk.table == fk.ref or fk.table not in pos or fk.ref not in pos:
                continue
            if pos[fk.table] > pos[fk.ref]:
                out.append(
                    f"data {cid}: delete deletes {fk.ref} before {fk.table}, which references"
                    " it: leaf tables go first"
                )
    return out


_PG_ON_DELETE = {
    "a": "no action",
    "r": "restrict",
    "c": "cascade",
    "n": "set null",
    "d": "set default",
}


async def pg_schema(conn: Any) -> Schema:
    """The catalog of a Postgres database's public schema (an asyncpg connection)."""
    pks: dict[str, tuple[str, ...]] = {}
    indexes: dict[str, list[tuple[str, ...]]] = {}
    for r in await conn.fetch(
        "SELECT c.relname FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace"
        " WHERE n.nspname = 'public' AND c.relkind IN ('r', 'p')"
    ):
        pks[r["relname"]] = ()
    rows = await conn.fetch(
        "SELECT c.relname AS t, i.indisprimary AS pk,"
        " array_agg(coalesce(a.attname::text, '') ORDER BY k.ord) AS cols"
        " FROM pg_index i JOIN pg_class c ON c.oid = i.indrelid"
        " JOIN pg_namespace n ON n.oid = c.relnamespace AND n.nspname = 'public'"
        " CROSS JOIN LATERAL unnest(i.indkey::int2[]) WITH ORDINALITY AS k(attnum, ord)"
        " LEFT JOIN pg_attribute a ON a.attrelid = c.oid AND a.attnum = k.attnum"
        " WHERE i.indpred IS NULL AND i.indisvalid"
        " GROUP BY i.indexrelid, c.relname, i.indisprimary"
    )
    for r in rows:
        cols = [str(x) for x in r["cols"]]
        # an expression column ends what the index is ordered by
        cols = cols[: cols.index("")] if "" in cols else cols
        indexes.setdefault(r["t"], []).append(tuple(cols))
        if r["pk"]:
            pks[r["t"]] = tuple(cols)
    fks = [
        ForeignKey(r["t"], r["ref"], _PG_ON_DELETE.get(r["del"], r["del"]))
        for r in await conn.fetch(
            "SELECT cl.relname AS t, rf.relname AS ref, con.confdeltype::text AS del"
            " FROM pg_constraint con JOIN pg_class cl ON cl.oid = con.conrelid"
            " JOIN pg_class rf ON rf.oid = con.confrelid"
            " JOIN pg_namespace n ON n.oid = cl.relnamespace AND n.nspname = 'public'"
            " WHERE con.contype = 'f'"
        )
    ]
    return Schema("postgres", pks, fks, indexes)


def sqlite_schema(conn: Any) -> Schema:
    """The catalog of a SQLite database (a sqlite3 connection)."""
    pks: dict[str, tuple[str, ...]] = {}
    indexes: dict[str, list[tuple[str, ...]]] = {}
    fks: list[ForeignKey] = []
    names = [
        str(r[0])
        for r in conn.execute(
            "SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%'"
        )
    ]
    for t in names:
        info = conn.execute("SELECT name, pk FROM pragma_table_info(?)", (t,)).fetchall()
        pk = tuple(str(r[0]) for r in sorted((r for r in info if r[1]), key=lambda r: r[1]))
        pks[t] = pk
        if pk:
            indexes.setdefault(t, []).append(pk)
        for name, partial in conn.execute(
            "SELECT name, partial FROM pragma_index_list(?)", (t,)
        ).fetchall():
            if partial:
                continue
            cols = conn.execute(
                "SELECT name FROM pragma_index_info(?) ORDER BY seqno", (name,)
            ).fetchall()
            indexes.setdefault(t, []).append(tuple(str(x[0]) for x in cols))
        for ref, on_delete in conn.execute(
            'SELECT "table", on_delete FROM pragma_foreign_key_list(?)', (t,)
        ).fetchall():
            fks.append(ForeignKey(t, str(ref), str(on_delete).lower()))
    return Schema("sqlite", pks, fks, indexes)


def _migrations() -> Any:
    """pipeline/tests/engine/migrate.py: the migrations as the tests apply them."""
    sys.path.insert(0, str(ROOT / "pipeline"))
    from tests.engine import migrate

    return migrate


def migrated_sqlite() -> Schema:
    """A temporary SQLite database with every migration's twin, read."""
    import sqlite3
    import tempfile

    with tempfile.TemporaryDirectory() as d:
        conn = sqlite3.connect(Path(d) / "check.db")
        try:
            _migrations().apply_sqlite(conn)
            return sqlite_schema(conn)
        finally:
            conn.close()


def migrated_postgres(url: str) -> Schema:
    """A scratch database on the server at ``url``, migrated, read and dropped."""
    import asyncio
    import uuid

    import asyncpg  # type: ignore[import-untyped]  # no stubs ship with asyncpg

    name = "maktaba_stbuild_" + uuid.uuid4().hex[:8]
    head, _, query = url.partition("?")
    base = head.rpartition("/")[0]

    async def run() -> Schema:
        admin = await asyncpg.connect(url)
        await admin.execute(f'CREATE DATABASE "{name}"')
        try:
            conn = await asyncpg.connect(f"{base}/{name}" + (f"?{query}" if query else ""))
            try:
                await _migrations().apply_postgres(conn)
                return await pg_schema(conn)
            finally:
                await conn.close()
        finally:
            await admin.execute(f'DROP DATABASE IF EXISTS "{name}" WITH (FORCE)')
            await admin.close()

    return asyncio.run(run())


# --- sync and check -------------------------------------------------------------------


def _existing(plugin: Path) -> dict[str, Statement]:
    out: dict[str, Statement] = {}
    q = plugin / "queries"
    for f in sorted(q.glob("*.sql")) if q.is_dir() else ():
        st = parse_file(f.read_text(encoding="utf-8"), path=str(f))
        out[key(st.text)] = st
    return out


def _stem(label: str) -> str:
    base = label.rsplit("/", 1)[-1].removesuffix(".py")
    return base.rsplit(".", 1)[-1].strip("_") or "module"


def wanted(plugin: Path) -> tuple[list[Statement], list[str]]:
    """The statements ``queries/`` should hold, and the problems found on the way."""
    found, bad = extract(plugin)
    problems = [f"{b.file}:{b.line} ({b.func}): a statement {b.why}" for b in bad]
    have = _existing(plugin)
    taken = {st.name for st in have.values()}
    out: dict[str, Statement] = {}
    for x in found:
        k = key(x.text or "")
        if k in out:
            continue
        mode, reads, writes, scope, arg, probs = analyse(k)
        problems += [f"{x.file}:{x.line}: {p}" for p in probs]
        old = have.get(k)
        if old is not None:
            name = old.name
        else:
            base = f"{_stem(x.file)}.{x.func.strip('_') or 'module'}"
            n = 1
            name = base
            while name in taken:
                n += 1
                name = f"{base}.{n}"
            taken.add(name)
        # every id that binds a write's rows, and every $N a read compares an owner column
        # to (README §15.12), with the settings key a rules read names
        rchecks, rprobs = read_checks(k, plugin)
        wchecks, wprobs = write_checks(k, plugin) if mode == "write" else ([], [])
        found = set(rchecks) | set(wchecks)
        if scope == "settings":
            found.add(("settings", arg))
        checks = sorted(found, key=lambda c: (c[1], c[0]))
        forced = _scopes(plugin).get(name)
        if forced is not None:
            try:
                checks = parse_scope(forced.checks or "catalog", k, path=name)
            except StatementError as exc:
                problems.append(f"statements.toml [scope.{name!r}]: {exc}")
            if not forced.reason:
                problems.append(f"statements.toml [scope.{name!r}]: set checks need a reason")
        else:
            problems += [f"{x.file}:{x.line} ({name}): {p}" for p in wprobs + rprobs]
        scope, arg = checks[0] if checks else ("catalog", 0)
        also = tuple(checks[1:])
        out[k] = Statement(name, k, mode, scope, arg, reads, writes, also=also)
    used = {st.name for st in out.values()}
    for name in sorted(set(_scopes(plugin)) - used):
        problems.append(f"statements.toml [scope.{name!r}]: no such statement")
    return sorted(out.values(), key=lambda s: s.name), problems


@dataclass(frozen=True)
class Forced:
    checks: str
    reason: str


def _scopes(plugin: Path) -> dict[str, Forced]:
    """``[scope]`` of statements.toml: a statement's checks set by hand where the parse tree
    cannot tell (``checks = "subject $1, segment $5"``, or ``""`` for none), each with the
    ``reason`` it is right, reviewed with the plugin. A bare string sets a read's scope."""
    cfg = plugin / "statements.toml"
    if not cfg.is_file():
        return {}
    out: dict[str, Forced] = {}
    for k, v in (tomllib.loads(cfg.read_text()).get("scope") or {}).items():
        if isinstance(v, dict):
            out[str(k)] = Forced(str(v.get("checks") or ""), str(v.get("reason") or "").strip())
        else:
            out[str(k)] = Forced(str(v), "")
    return out


_TABLES: write_scope.Tables | None = None


def tables(plugin: Path | None = None) -> write_scope.Tables:
    """scope_tables.toml, with the ``[tables]`` of the plugin's statements.toml: the owner
    columns of tables only that plugin has (a table the shared list names is refused)."""
    global _TABLES
    if _TABLES is None:
        _TABLES = write_scope.load(kinds=KINDS)
    cfg = plugin / "statements.toml" if plugin is not None else None
    if cfg is None or not cfg.is_file():
        return _TABLES
    own = tomllib.loads(cfg.read_text()).get("tables") or {}
    if not own:
        return _TABLES
    owners = dict(_TABLES.owners)
    for t, cols in own.items():
        if t in owners or t in _TABLES.home:
            raise SystemExit(
                f"{plugin.name}: statements.toml [tables.{t}]: scope_tables.toml has it"
            )
        for c, k in cols.items():
            if k not in KINDS:
                raise SystemExit(
                    f"{plugin.name}: [tables.{t}] {c}: kind {k!r} is not one the API resolves"
                )
        owners[str(t)] = {str(c): str(k) for c, k in cols.items()}
    return write_scope.Tables(owners, _TABLES.home, _TABLES.not_ids)


KINDS = ("subject", "library", *ROW_SCOPES)


def write_checks(text: str, plugin: Path | None = None) -> tuple[list[tuple[str, int]], list[str]]:
    return write_scope.write_checks(text, tables(plugin))


def read_checks(text: str, plugin: Path | None = None) -> tuple[list[tuple[str, int]], list[str]]:
    return write_scope.read_checks(text, tables(plugin))


def catalog_only(plugin: Path) -> bool:
    """Whether every stage of the plugin takes the catalog as its subject (a token that
    spans every library)."""
    m = tomllib.loads((plugin / "manifest.toml").read_text(encoding="utf-8"))
    stages = m.get("stage") or []
    return bool(stages) and all(list(s.get("subject_kinds") or ()) == ["catalog"] for s in stages)


def manifest_trusted(plugin: Path) -> dict[str, Any]:
    m = tomllib.loads((plugin / "manifest.toml").read_text(encoding="utf-8"))
    return dict(m.get("trusted") or {})


def check_tables(plugin: Path, sts: list[Statement]) -> list[str]:
    t = manifest_trusted(plugin)
    db = t.get("db") or {}
    may_read = set(db.get("read") or ()) | set(db.get("write") or ())
    may_write = set(db.get("write") or ())
    used_r: set[str] = set()
    used_w: set[str] = set()
    out: list[str] = []
    home = tables().home
    for st in sts:
        for tb in st.writes:
            used_w.add(tb)
            if home.get(tb, {}).get("catalog_only") and not catalog_only(plugin):
                out.append(
                    f"{st.name}: writes {tb}, the home's (scope_tables.toml), from a plugin"
                    " with a stage whose subject is not the catalog"
                )
            if tb in ENGINE_TABLES:
                out.append(f"{st.name}: writes {tb}, which only the queue engine writes")
            elif tb not in may_write:
                out.append(f"{st.name}: writes {tb}, not in [trusted] db.write")
        for tb in st.reads:
            used_r.add(tb)
            if tb == SETTINGS_TABLE:
                if st.scope != "settings":
                    out.append(f"{st.name}: reads {tb} without scope settings $N")
                continue
            if tb == "home_secrets":
                out.append(f"{st.name}: reads {tb}: secrets are never a plugin's")
            elif tb not in may_read:
                out.append(f"{st.name}: reads {tb}, not in [trusted] db.read or db.write")
    early = ahead(plugin)
    for tb, why in sorted(early.items()):
        if not why:
            out.append(f"statements.toml [ahead] {tb}: a table granted ahead needs its reason")
        if tb not in may_read:
            out.append(f"statements.toml [ahead] {tb}: not in [trusted] db.read or db.write")
    for tb in sorted(may_write - used_w):
        if tb in early:
            continue
        out.append(f"[trusted] db.write lists {tb}, which no statement writes")
    for tb in sorted(set(db.get("read") or ()) - used_r - used_w):
        if tb in early:
            continue
        out.append(f"[trusted] db.read lists {tb}, which no statement reads")
    for tb in sorted(early):
        # granted ahead for a write until one lands, for a read until one lands
        landed = tb in used_w if tb in may_write else tb in used_r
        if landed:
            out.append(f"statements.toml [ahead] {tb}: its statements are here now: remove it")
    return out


def ahead(plugin: Path) -> dict[str, str]:
    """``[ahead]`` of statements.toml: the tables the manifest grants before the statements
    that use them land, each with its reason (Epic 62 story 62.07: the review plugin's role is
    made in slot 0247, and the screens and actions of story 62.08, which take no slot of their
    own, read and write tables word_check does not). An entry whose statements have landed
    fails the check, so it is removed with them."""
    cfg = plugin / "statements.toml"
    if not cfg.is_file():
        return {}
    got = tomllib.loads(cfg.read_text()).get("ahead") or {}
    return {str(k): str(v or "").strip() for k, v in got.items()}


def sync(plugin: Path) -> list[str]:
    sts, problems = wanted(plugin)
    q = plugin / "queries"
    q.mkdir(exist_ok=True)
    # the data categories' statements have no call site: written by hand, kept
    declared = declared_names(manifest_trusted(plugin))
    keep = {f"{st.name}.sql" for st in sts} | {f"{n}.sql" for n in declared}
    for f in q.glob("*.sql"):
        if f.name not in keep:
            f.unlink()
    for st in sts:
        (q / f"{st.name}.sql").write_text(render_file(st), encoding="utf-8")
    kept = [st for st in _existing(plugin).values() if st.name in declared]
    return problems + check_tables(plugin, sts + kept)


def check(plugin: Path, schemas: Sequence[Schema] = ()) -> list[str]:
    try:
        sts, problems = wanted(plugin)
        have = _existing(plugin)
    except StatementError as exc:
        return [str(exc)]
    names = {st.name: st for st in have.values()}
    for st in sts:
        old = names.get(st.name)
        if old is None or key(old.text) != key(st.text):
            problems.append(f"queries/{st.name}.sql is missing or stale (run sync)")
        elif (old.mode, old.reads, old.writes) != (st.mode, st.reads, st.writes):
            problems.append(f"queries/{st.name}.sql: header says {old.mode} {old.tables}")
        elif old.checks != st.checks:
            problems.append(
                f"queries/{st.name}.sql: scope says {render_scope(old.checks)},"
                f" the {'write' if st.mode == 'write' else 'read'} needs"
                f" {render_scope(st.checks)} (run sync)"
            )
    wanted_names = {st.name for st in sts}
    trusted = manifest_trusted(plugin)
    declared = declared_names(trusted)
    for n in sorted(set(names) - wanted_names):
        if n in declared:
            problems += [f"queries/{n}.sql: {p}" for p in declared_header(names[n])]
        else:
            problems.append(f"queries/{n}.sql: no code runs it (run sync)")
    problems += data_checks(trusted, names)
    for schema in schemas:
        problems += [f"[{schema.dialect}] {p}" for p in data_db_checks(trusted, names, schema)]
    return problems + check_tables(plugin, list(have.values()))


def main(argv: list[str] | None = None) -> int:
    ap = argparse.ArgumentParser(description=__doc__.split("\n\n")[0])
    ap.add_argument("action", choices=["sync", "check"])
    ap.add_argument("plugin", nargs="?", help="a folder name under plugins/first-party")
    ap.add_argument("--all", action="store_true")
    ap.add_argument("--dir", help="a plugin folder outside plugins/first-party (the tests' toy)")
    ap.add_argument(
        "--db",
        action="append",
        choices=["sqlite", "postgres"],
        default=[],
        help="check the data categories against a migrated database too (README §6.1):"
        " sqlite, a temporary file; postgres, a scratch database on MAKTABA_TEST_PG_URL",
    )
    args = ap.parse_args(argv)
    schemas: list[Schema] = []
    if args.action == "check":
        for db in dict.fromkeys(args.db):
            if db == "sqlite":
                schemas.append(migrated_sqlite())
                continue
            url = os.environ.get("MAKTABA_TEST_PG_URL", "")
            if not url:
                print("--db postgres: MAKTABA_TEST_PG_URL is not set", file=sys.stderr)  # noqa: T201
                return 2
            schemas.append(migrated_postgres(url))
    if args.dir:
        dirs = [Path(args.dir).resolve()]
    else:
        dirs = plugin_dirs() if args.all or not args.plugin else [FIRST_PARTY / args.plugin]
    failed = False
    for d in dirs:
        problems = sync(d) if args.action == "sync" else check(d, schemas)
        for p in problems:
            print(f"{d.name}: {p}", file=sys.stderr)  # noqa: T201
        failed |= bool(problems)
    return 1 if failed else 0


if __name__ == "__main__":
    sys.exit(main())
