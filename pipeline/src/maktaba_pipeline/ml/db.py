"""Read-only-by-default database connection helper for ML CLI tooling (Epic 61).

ML sampling, export, and evaluation CLIs frequently run against a live home database
serving users (tens of millions of transcript segments). Connections therefore default to:

- ``default_transaction_read_only = on`` on PostgreSQL (``PRAGMA query_only = ON`` on SQLite)
- an explicit ``statement_timeout`` (default 60s) on PostgreSQL
- a small connection pool (``max_size=2``) so offline tooling never starves live API/workers.

Callers that explicitly persist results (e.g. ``--persist`` or ``import-model``) pass
``read_only=False`` only for the short write transaction.
"""

from __future__ import annotations

from typing import Any

from ..runtime import Database

__all__ = ["DEFAULT_STATEMENT_TIMEOUT_MS", "connect_ml_db"]

DEFAULT_STATEMENT_TIMEOUT_MS = 60_000


async def connect_ml_db(
    url: str,
    *,
    read_only: bool = True,
    statement_timeout_ms: int = DEFAULT_STATEMENT_TIMEOUT_MS,
) -> Database:
    """Open a bounded, timeout-protected database connection (read-only by default)."""
    timeout_ms = max(1_000, int(statement_timeout_ms))
    if url.startswith(("postgres://", "postgresql://")):
        import asyncpg  # type: ignore[import-untyped]

        from ..db.pgtls import connect_args

        dsn, tls = connect_args(url)
        server_settings: dict[str, str] = {
            "statement_timeout": f"{timeout_ms}ms",
        }
        if read_only:
            server_settings["default_transaction_read_only"] = "on"
        pool: Any = await asyncpg.create_pool(
            dsn,
            min_size=1,
            max_size=2,
            max_inactive_connection_lifetime=30.0,
            ssl=tls,
            server_settings=server_settings,
        )
        return Database(dialect="postgres", pool=pool, dsn=dsn, tls=tls)

    db = await Database.connect(url)
    if read_only:
        await db.execute("PRAGMA query_only = ON")
    return db
