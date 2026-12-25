"""``keyword_index`` (Epic 49, story 49.6): a video's keyword search document.

On a video it builds the document from the video's active transcript (the first by id,
as ``content_screen`` reads it): the lines in order, the named speakers of those lines,
and the title it shows (its manual or found display title, else its metadata title, with
its file name). It upserts the row of ``video_search_docs`` (slot 0232) with the
transcript, its revision and :data:`KEYWORD_INDEX_VERSION` (slot 0233). On SQLite it also
writes the document's FTS5 row, normalised (:mod:`maktaba_pipeline.search.textnorm`);
Postgres's BM25 indexes normalise by themselves. A video with no active transcript (or
deleted) loses its document. The row is its own state: the stage has no input
fingerprint, and a run with nothing to change says ``unchanged``.

It runs after ``second_listen`` (the transcript's edge), when the API changes a title or
a speaker's name, and through the library's plan. On a library it plans: the videos
whose document is missing, older than the stage's version, or built from another
transcript, revision or title, and the documents of videos with no transcript left.
Each video is its own job, at :data:`BACKFILL_PRIORITY`, behind all normal work, so a
version bump rebuilds every document one job at a time while search goes on. Until a
video has a document, keyword search finds it by its lines (story 49.7).

The library's planning job runs at :data:`PLAN_PRIORITY`, and the videos' jobs at a
priority of their own, not at the 900 of ``content_screen``'s and ``word_check``'s
backlogs in the same pool: jobs of one priority are claimed strictly by id
(:mod:`..claim`), so at 900 a plan made after a backlog of tens of thousands of language
model questions waited for every one of them (on 2026-11-29 the home's 65 plans, queued
on 2026-11-24, had 21,524 older ``content_screen`` jobs ahead of them). A class of its own
takes its share of the pool beside the backlog, in inverse proportion to its number.

It also keeps the library's terms dictionary, ``search_terms`` (story 49.8, slot 0235): in
the transaction that writes or drops a document, the old document's words leave the counts
(when they were counted: ``terms_counted``) and the new one's join them
(:mod:`maktaba_pipeline.search.terms`); its named speakers move the same way in
``search_speakers``. Version 2 rebuilds every document once, which fills
the dictionary. Version 3 rebuilds every document once more, so its stored ``stem_text``
(slot 0234's generated column) follows slot 0240's ``maktaba_stem_prepare``: the row is
written again with the same words, and the dictionary's counts do not move. On Postgres
the document's write and both moves are one statement, so the library's common words,
which every job moves, are locked only while it runs, never across a wait of the client
(see ``_pg_change``).
"""

from __future__ import annotations

import time
from typing import Any

from ...db.jobs import Job
from ...log import get_logger
from ...search.terms import doc_terms, speaker_keys
from ...search.textnorm import normalize
from ..context import StageContext
from ..graph import KEYWORD_INDEX_VERSION, StageResult
from ..hashing import canonical_hash
from ..sql import is_pg, now, to_ts, uid
from .registry import StageImpl

__all__ = [
    "BACKFILL_PRIORITY",
    "IMPL",
    "KEYWORD_INDEX_VERSION",
    "PLAN_BATCH",
    "PLAN_PRIORITY",
    "build",
    "plan_library",
    "refresh",
    "run",
    "shown_title",
]

_log = get_logger()

#: the planned videos' priority: behind all normal work (lower runs first; normal is 100),
#: ahead of the language model backlogs at 900 (a document is milliseconds of CPU)
BACKFILL_PRIORITY = 800
#: the library's planning job: one cheap job a library, never behind a backlog
PLAN_PRIORITY = 500
#: how often a worker that serves the stage plans every library (s)
PLAN_EVERY_S = 1800.0
#: how many videos one planning job enqueues at most
PLAN_BATCH = 5000
#: how many of a library's videos the planner reads at a time
PLAN_PAGE = 1000

_LIVE = ("pending", "claimed", "running", "paused", "resuming")
_LAST_PLAN: list[float] = []

#: the characters an extension is made of (api/internal/videotitle's rule)
_EXT = set("0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz")


def strip_ext(filename: str) -> str:
    """``filename`` without its final extension (``videotitle.StripExt``)."""
    r = filename.rstrip("".join(_EXT))
    if 1 < len(r) < len(filename) and r.endswith("."):
        return r[:-1]
    return filename


def shown_title(row: Any) -> str:
    """The title a document carries: the one the video shows (its manual display title,
    else the one found for it, else its metadata title) and its file name without the
    extension, once each."""
    parts: list[str] = []
    for key in ("display_title_manual", "display_title", "title"):
        v = str(row[key] or "").strip()
        if v:
            parts.append(v)
            break
    name = strip_ext(str(row["filename"] or "")).strip()
    if name and name not in parts:
        parts.append(name)
    return "\n".join(parts)


_VIDEO = (
    "SELECT v.id, v.library_id, v.title, v.display_title, v.display_title_manual, v.filename,"
    " v.deleted_at FROM videos v WHERE v.id = $1"
)
_TRANSCRIPT = (
    "SELECT t.id, t.language, COALESCE(t.revision, 0) AS revision FROM transcripts t"
    " WHERE t.video_id = $1 AND t.is_active ORDER BY t.id LIMIT 1"
)


async def build(db: Any, video_id: Any) -> dict[str, Any] | None:
    """The video's document as a run would write it, or None (no active transcript, or
    the video is gone)."""
    v = await db.fetchrow(_VIDEO, uid(video_id))
    if v is None or v["deleted_at"] is not None:
        return None
    t = await db.fetchrow(_TRANSCRIPT, uid(video_id))
    if t is None:
        return None
    lines = await db.fetch(
        "SELECT g.text FROM transcript_segments g WHERE g.transcript_id = $1 ORDER BY g.seq",
        t["id"],
    )
    body = "\n".join(s for s in (str(r["text"] or "").strip() for r in lines) if s)
    names = await db.fetch(
        "SELECT DISTINCT s.name FROM segment_speakers ss"
        " JOIN speakers s ON s.id = ss.speaker_id"
        " JOIN transcript_segments g ON g.id = ss.segment_id"
        " WHERE g.transcript_id = $1 AND s.unknown_index IS NULL",
        t["id"],
    )
    speakers = "\n".join(
        sorted({str(r["name"]).strip() for r in names if str(r["name"] or "").strip()})
    )
    return {
        "video_id": v["id"],
        "library_id": v["library_id"],
        "language": t["language"],
        "title": shown_title(v),
        "speakers": speakers,
        "body": body,
        "transcript_id": t["id"],
        "transcript_revision": int(t["revision"] or 0),
        "doc_version": KEYWORD_INDEX_VERSION,
    }


_FIELDS = ("library_id", "language", "title", "speakers", "body", "transcript_id",
           "transcript_revision", "doc_version")  # fmt: skip


async def _current(db: Any, video_id: Any) -> Any:
    """The video's document as stored, with (Postgres) its row version, ``xmin``: the write
    that follows changes the row only while it is still the version read."""
    version = ", xmin::text AS row_version" if is_pg(db) else ""
    return await db.fetchrow(
        "SELECT " + ", ".join(_FIELDS) + ", terms_counted" + version + " FROM video_search_docs"
        " WHERE video_id = $1",
        uid(video_id),
    )


def _same(row: Any, doc: dict[str, Any]) -> bool:
    return (
        row is not None
        and bool(row["terms_counted"])
        and all(str(row[f]) == str(doc[f]) for f in _FIELDS)
    )


def _terms_of(row: Any) -> dict[str, str]:
    """A document's words (key: shown form), none for a document whose words were never
    counted."""
    if row is None or not bool(row["terms_counted"]):
        return {}
    return doc_terms(str(row["title"]), str(row["speakers"]), str(row["body"]))


#: a library's moves of its terms dictionary (key: (shown, +n or -n)) and of its named
#: speakers ((key, name): +n or -n), by library
_Terms = dict[str, dict[str, tuple[str, int]]]
_Speakers = dict[str, dict[tuple[str, str], int]]


def _speakers_of(row: Any) -> set[tuple[str, str]]:
    """A document's named speakers by word start, none for one never counted."""
    if row is None or not bool(row["terms_counted"]):
        return set()
    return speaker_keys(str(row["speakers"]))


async def _deltas(db: Any, old: Any, doc: dict[str, Any] | None) -> tuple[_Terms, _Speakers]:
    """How the dictionaries move from the old document's words and speakers to the new
    one's, by library (a library deleted or merged away took its dictionaries with it, so
    nothing is taken off it)."""
    sp_before = _speakers_of(old)
    sp_after = speaker_keys(doc["speakers"]) if doc is not None else set()
    before = _terms_of(old)
    after = doc_terms(doc["title"], doc["speakers"], doc["body"]) if doc is not None else {}
    old_lib = str(old["library_id"]) if old is not None else None
    new_lib = str(doc["library_id"]) if doc is not None else None
    terms: _Terms = {}
    speakers: _Speakers = {}
    if old_lib == new_lib:
        if new_lib is not None:
            delta = {k: (s, 1) for k, s in after.items() if k not in before}
            delta.update({k: (s, -1) for k, s in before.items() if k not in after})
            sp = {k: 1 for k in sp_after - sp_before}
            sp.update({k: -1 for k in sp_before - sp_after})
            terms[new_lib], speakers[new_lib] = delta, sp
        return terms, speakers
    if old_lib is not None and await db.fetchval(
        "SELECT count(*) FROM libraries WHERE id = $1", uid(old_lib)
    ):
        terms[old_lib] = {k: (s, -1) for k, s in before.items()}
        speakers[old_lib] = {k: -1 for k in sp_before}
    if new_lib is not None:
        terms[new_lib] = {k: (s, 1) for k, s in after.items()}
        speakers[new_lib] = {k: 1 for k in sp_after}
    return terms, speakers


# --- SQLite: one writer at a time, the moves in the document's transaction --------------


async def _count(db: Any, library_id: Any, delta: dict[str, tuple[str, int]]) -> None:
    """``search_terms`` of the library moved by ``delta``, and the words no document holds
    any longer removed (SQLite). A word keeps the shown form it was first counted with."""
    keys = sorted(k for k, (_, d) in delta.items() if d)
    lib = uid(library_id)
    for k in keys:
        await db.execute(
            "INSERT INTO search_terms (library_id, term, shown, df) VALUES ($1, $2, $3, $4)"
            " ON CONFLICT (library_id, term) DO UPDATE SET df = search_terms.df + excluded.df",
            lib, k, delta[k][0], delta[k][1],
        )  # fmt: skip
    for i in range(0, len(keys), 500):
        part = keys[i : i + 500]
        marks = ", ".join(f"${j}" for j in range(2, len(part) + 2))
        await db.execute(
            f"DELETE FROM search_terms WHERE library_id = $1 AND term IN ({marks}) AND df <= 0",
            lib, *part,
        )  # fmt: skip


async def _count_speakers(db: Any, library_id: Any, delta: dict[tuple[str, str], int]) -> None:
    """``search_speakers`` of the library moved by ``delta``, in order, and the names no
    document holds any longer removed (SQLite)."""
    rows = sorted(k for k, d in delta.items() if d)
    lib = uid(library_id)
    for k, name in rows:
        await db.execute(
            "INSERT INTO search_speakers (library_id, key, name, df) VALUES ($1, $2, $3, $4)"
            " ON CONFLICT (library_id, key, name)"
            " DO UPDATE SET df = search_speakers.df + excluded.df",
            lib, k, name, delta[(k, name)],
        )  # fmt: skip
        if delta[(k, name)] < 0:
            await db.execute(
                "DELETE FROM search_speakers WHERE library_id = $1 AND key = $2 AND name = $3"
                " AND df <= 0",
                lib, k, name,
            )  # fmt: skip


async def _recount(db: Any, old: Any, doc: dict[str, Any] | None) -> None:
    """The dictionaries moved from the old document's words and speakers to the new
    one's (SQLite, in the caller's transaction)."""
    terms, speakers = await _deltas(db, old, doc)
    for lib, delta in terms.items():
        await _count(db, lib, delta)
        await _count_speakers(db, lib, speakers.get(lib, {}))


# --- Postgres: the document and its counts in one statement ------------------------------
#
# Every document holds the library's common words, so every job moves the same rows of
# search_terms. In a transaction of several statements those row locks were held from the
# first upsert to COMMIT, across the speakers' statements, the document's write and every
# wait of the client in between: on 2026-11-29 the home's keyword_index jobs (a joined
# machine's worker) sat idle in transaction for 15 to 50 s after their search_terms upsert,
# and every other job waited on them for its common words (#1799's follow-up). Now the
# document's write and both dictionaries' moves are one statement, committed by the server
# as it ends: the rows are locked only while it runs, never across a round trip. The
# document is changed only while it is still the version read (its xmin), so the counts
# moved are its own; a document changed in between is read again.

#: how many times a write is tried when its document changed under it or a lock deadlocked
_PG_TRIES = 8

_PG_MOVE = (
    ", t AS (INSERT INTO search_terms (library_id, term, shown, df)"
    " SELECT x.l, x.t, x.s, x.d FROM unnest(${0}::uuid[], ${1}::text[], ${2}::text[], ${3}::int[])"
    "   WITH ORDINALITY AS x(l, t, s, d, n) WHERE EXISTS (SELECT 1 FROM doc) ORDER BY x.n"
    " ON CONFLICT (library_id, term) DO UPDATE SET df = search_terms.df + excluded.df"
    " RETURNING 1)"
    ", sp AS (INSERT INTO search_speakers (library_id, key, name, df)"
    " SELECT x.l, x.k, x.m, x.d FROM unnest(${4}::uuid[], ${5}::text[], ${6}::text[], ${7}::int[])"
    "   WITH ORDINALITY AS x(l, k, m, d, n) WHERE EXISTS (SELECT 1 FROM doc) ORDER BY x.n"
    " ON CONFLICT (library_id, key, name) DO UPDATE SET df = search_speakers.df + excluded.df"
    " RETURNING 1)"
    " SELECT (SELECT count(*) FROM doc) AS written, (SELECT count(*) FROM t) AS terms,"
    " (SELECT count(*) FROM sp) AS speakers"
)


def _term_rows(terms: _Terms) -> list[tuple[str, str, str, int]]:
    """(library, key, shown, move), sorted: every statement locks rows in the same order."""
    return sorted(
        (lib, k, s, d) for lib, delta in terms.items() for k, (s, d) in delta.items() if d
    )


def _speaker_rows(speakers: _Speakers) -> list[tuple[str, str, str, int]]:
    return sorted(
        (lib, k, n, d) for lib, delta in speakers.items() for (k, n), d in delta.items() if d
    )


def _columns(rows: list[tuple[str, str, str, int]]) -> list[list[Any]]:
    return [[r[0] for r in rows], [r[1] for r in rows], [r[2] for r in rows], [r[3] for r in rows]]


async def _pg_change(
    db: Any, doc_sql: str, doc_args: list[Any], terms: _Terms, speakers: _Speakers
) -> bool:
    """The document's change (``doc_sql``, RETURNING a row when it applied) and the
    dictionaries' moves in one statement; whether it applied."""
    n = len(doc_args)
    sql = "WITH doc AS (" + doc_sql + ")" + _PG_MOVE.format(*(f"{n + i}" for i in range(1, 9)))
    t, sp = _term_rows(terms), _speaker_rows(speakers)
    row = await db.fetchrow(sql, *doc_args, *_columns(t), *_columns(sp))
    return bool(row["written"])


async def _pg_prune(db: Any, terms: _Terms, speakers: _Speakers) -> None:
    """The words and names no document holds any longer removed, their rows locked in
    order. Its own statement: a row can change once a statement, and the moves' statement
    changed these. A count it finds above 0 again (a document counted it since) stays."""
    gone = [(lib, k) for lib, delta in terms.items() for k, (_, d) in delta.items() if d < 0]
    if gone:
        gone.sort()
        await db.execute(
            "DELETE FROM search_terms s USING (SELECT st.library_id, st.term"
            " FROM search_terms st JOIN unnest($1::uuid[], $2::text[]) AS x(l, t)"
            " ON st.library_id = x.l AND st.term = x.t WHERE st.df <= 0"
            " ORDER BY st.library_id, st.term FOR UPDATE OF st) g"
            " WHERE s.library_id = g.library_id AND s.term = g.term AND s.df <= 0",
            [g[0] for g in gone], [g[1] for g in gone],
        )  # fmt: skip
    left = sorted((lib, k, m) for lib, d in speakers.items() for (k, m), v in d.items() if v < 0)
    if left:
        await db.execute(
            "DELETE FROM search_speakers s USING (SELECT ss.library_id, ss.key, ss.name"
            " FROM search_speakers ss"
            " JOIN unnest($1::uuid[], $2::text[], $3::text[]) AS x(l, k, m)"
            " ON ss.library_id = x.l AND ss.key = x.k AND ss.name = x.m WHERE ss.df <= 0"
            " ORDER BY ss.library_id, ss.key, ss.name FOR UPDATE OF ss) g"
            " WHERE s.library_id = g.library_id AND s.key = g.key AND s.name = g.name"
            " AND s.df <= 0",
            [x[0] for x in left], [x[1] for x in left], [x[2] for x in left],
        )  # fmt: skip


def _retryable(exc: BaseException) -> bool:
    """A deadlock or a serialization failure: the statement changed nothing, try again."""
    return getattr(exc, "sqlstate", None) in ("40P01", "40001")


async def _pg_write(db: Any, doc: dict[str, Any]) -> None:
    cols = ("video_id", *_FIELDS, "terms_counted", "built_at")
    for _ in range(_PG_TRIES):
        cur = await _current(db, doc["video_id"])
        terms, speakers = await _deltas(db, cur, doc)
        vals = [uid(doc["video_id"]), *(doc[f] for f in _FIELDS), True, to_ts(db, now())]
        if cur is None:
            marks = ", ".join(f"${i}" for i in range(1, len(cols) + 1))
            doc_sql = (
                f"INSERT INTO video_search_docs ({', '.join(cols)}) VALUES ({marks})"
                " ON CONFLICT (video_id) DO NOTHING RETURNING 1"
            )
            args = vals
        else:
            sets = ", ".join(f"{c} = ${i}" for i, c in enumerate(cols[1:], start=2))
            doc_sql = (
                f"UPDATE video_search_docs SET {sets}"
                f" WHERE video_id = $1 AND xmin::text = ${len(cols) + 1} RETURNING 1"
            )
            args = [*vals, str(cur["row_version"])]
        try:
            if await _pg_change(db, doc_sql, args, terms, speakers):
                await _pg_prune(db, terms, speakers)
                return
        except Exception as exc:
            if not _retryable(exc):
                raise
    raise RuntimeError(f"video {doc['video_id']}: its document kept changing while it was written")


async def _pg_drop(db: Any, video_id: Any) -> bool:
    for _ in range(_PG_TRIES):
        row = await _current(db, video_id)
        if row is None:
            return False
        terms, speakers = await _deltas(db, row, None)
        doc_sql = (
            "DELETE FROM video_search_docs WHERE video_id = $1 AND xmin::text = $2 RETURNING 1"
        )
        try:
            args = [uid(video_id), str(row["row_version"])]
            if await _pg_change(db, doc_sql, args, terms, speakers):
                await _pg_prune(db, terms, speakers)
                return True
        except Exception as exc:
            if not _retryable(exc):
                raise
    raise RuntimeError(f"video {video_id}: its document kept changing while it was dropped")


async def _write(db: Any, doc: dict[str, Any]) -> None:
    """The document upserted and the terms dictionary moved to its words together, and on
    SQLite its FTS5 row, in one transaction: a run cut short between them would leave a
    current row whose FTS5 row or counts a retry never writes (the run finds the row
    current). On Postgres the document and the counts are one statement."""
    if is_pg(db):
        await _pg_write(db, doc)
        return
    cols = ("video_id", *_FIELDS, "terms_counted", "built_at")
    vals = [doc["video_id"], *(doc[f] for f in _FIELDS), True, to_ts(db, now())]
    marks = ", ".join(f"${i}" for i in range(1, len(cols) + 1))
    sets = ", ".join(f"{c} = excluded.{c}" for c in cols[1:])
    async with db.transaction():
        cur = await _current(db, doc["video_id"])
        await _recount(db, cur, doc)
        await db.execute(
            f"INSERT INTO video_search_docs ({', '.join(cols)}) VALUES ({marks})"
            f" ON CONFLICT (video_id) DO UPDATE SET {sets}",
            *vals,
        )
        await _write_fts(db, doc, new=cur is None)


#: FTS5 rows written since #1483 are keyed above every rowid FTS5 gave on its own before
FTS_KEY_BASE = 1 << 40


async def _write_fts(db: Any, doc: dict[str, Any], *, new: bool) -> None:
    """The document's FTS5 row (SQLite), keyed by its ``video_search_docs`` row's own rowid
    (which an upsert keeps) plus :data:`FTS_KEY_BASE`: the old row goes by a point delete.
    ``video_id`` is UNINDEXED in FTS5, so a delete by it read the whole table, and a first
    backfill of a large library was quadratic (#1483). A new document has no FTS5 row to
    delete. A row written before (FTS5's own rowid, below the base, so never another
    document's key) goes by its video_id, once, when its video is next written."""
    rid = FTS_KEY_BASE + await db.fetchval(
        "SELECT rowid FROM video_search_docs WHERE video_id = $1", uid(doc["video_id"])
    )
    if not new:
        if await db.fetchval("SELECT 1 FROM video_search_docs_fts WHERE rowid = $1", rid):
            await db.execute("DELETE FROM video_search_docs_fts WHERE rowid = $1", rid)
        else:
            await db.execute(
                "DELETE FROM video_search_docs_fts WHERE video_id = $1", doc["video_id"]
            )
    await db.execute(
        "INSERT INTO video_search_docs_fts (rowid, video_id, title, speakers, body)"
        " VALUES ($1, $2, $3, $4, $5)",
        rid, doc["video_id"], normalize(doc["title"]), normalize(doc["speakers"]),
        normalize(doc["body"]),
    )  # fmt: skip


async def _drop(db: Any, video_id: Any) -> bool:
    """The video's document deleted (its FTS5 row with it: slot 0232's trigger), and its
    words taken off the terms dictionary."""
    if is_pg(db):
        return await _pg_drop(db, video_id)
    async with db.transaction():
        row = await _current(db, video_id)
        if row is None:
            return False
        await _recount(db, row, None)
        await db.execute("DELETE FROM video_search_docs WHERE video_id = $1", uid(video_id))
    return True


async def run(db: Any, job: Job, ctx: StageContext) -> StageResult:
    if job.subject.kind == "library":
        return await plan_library(db, job.subject.id)
    doc = await build(db, job.subject.id)
    if doc is None:
        dropped = await _drop(db, job.subject.id)
        return StageResult(
            output_hash=canonical_hash("no document"),
            outcome="changed" if dropped else "unchanged",
            summary={"keyword_index": "removed" if dropped else "no transcript"},
        )
    out = canonical_hash({f: str(doc[f]) for f in _FIELDS})
    if _same(await _current(db, job.subject.id), doc):
        return StageResult(
            output_hash=out, outcome="unchanged", summary={"keyword_index": "current"}
        )
    await _write(db, doc)
    return StageResult(
        output_hash=out,
        summary={
            "keyword_index": "written",
            "transcript_id": str(doc["transcript_id"]),
            "chars": len(doc["body"]),
            "speakers": len(doc["speakers"].splitlines()),
        },
    )


#: one page of a library's videos ($1 the library, $2 the page, $3 its start)
_PAGE = (
    "SELECT v.id FROM videos v WHERE v.library_id = $1"
    " ORDER BY v.created_at DESC, v.id LIMIT $2 OFFSET $3"
)


def _stale(v: Any, t: Any, d: Any) -> bool:
    """Whether the video's document is not what a run would leave now (no line or speaker
    is read: a speaker's new name queues its videos from the API)."""
    if v["deleted_at"] is not None or t is None:
        return d is not None
    if d is None:
        return True
    return (
        int(d["doc_version"] or 0) < KEYWORD_INDEX_VERSION
        or str(d["library_id"]) != str(v["library_id"])
        or str(d["transcript_id"]) != str(t["id"])
        or int(d["transcript_revision"] or 0) != int(t["revision"] or 0)
        or str(d["title"]) != shown_title(v)
    )


async def plan_library(db: Any, library_id: Any) -> StageResult:
    """Enqueue the library's videos whose document is stale (:func:`_stale`), one job a
    video, behind all normal work."""
    from ..enqueue import enqueue_job

    queued = offset = 0
    while queued < PLAN_BATCH:
        page = (uid(library_id), PLAN_PAGE, offset)
        videos = await db.fetch(
            "SELECT v.id, v.library_id, v.title, v.display_title, v.display_title_manual,"
            " v.filename, v.deleted_at FROM videos v"
            f" WHERE v.id IN ({_PAGE}) ORDER BY v.created_at DESC, v.id",
            *page,
        )
        if not videos:
            break
        offset += len(videos)
        transcripts: dict[str, Any] = {}
        for r in await db.fetch(
            "SELECT t.video_id, t.id, COALESCE(t.revision, 0) AS revision FROM transcripts t"
            f" WHERE t.is_active AND t.video_id IN ({_PAGE}) ORDER BY t.id",
            *page,
        ):
            transcripts.setdefault(str(r["video_id"]), r)
        docs = {
            str(r["video_id"]): r
            for r in await db.fetch(
                "SELECT d.video_id, d.library_id, d.title, d.transcript_id,"
                " d.transcript_revision, d.doc_version"
                f" FROM video_search_docs d WHERE d.video_id IN ({_PAGE})",
                *page,
            )
        }
        live = {
            str(r["subject_id"])
            for r in await db.fetch(
                "SELECT j.subject_id, j.state FROM processing_jobs j"
                " WHERE j.stage = 'keyword_index' AND j.subject_kind = 'video'"
                f"   AND j.subject_id IN ({_PAGE})",
                *page,
            )
            if r["state"] in _LIVE
        }
        for v in videos:
            vid = str(v["id"])
            if vid in live or not _stale(v, transcripts.get(vid), docs.get(vid)):
                continue
            await enqueue_job(
                db,
                subject_kind="video",
                subject_id=v["id"],
                stage="keyword_index",
                priority=BACKFILL_PRIORITY,
                reason={"why": "keyword_index_plan", "by": "system"},
            )
            queued += 1
            if queued >= PLAN_BATCH:
                break
    return StageResult(
        output_hash=canonical_hash(["plan", queued, offset]),
        outcome="changed" if queued else "unchanged",
        summary={"planned": queued, "videos": offset},
    )


async def refresh(db: Any, serving: bool) -> None:
    """A worker that serves the stage plans every library now and then (the planning job
    coalesces, and a library with nothing stale queues nothing)."""
    if not serving:
        return
    t = time.monotonic()
    if _LAST_PLAN and t - _LAST_PLAN[0] < PLAN_EVERY_S:
        return
    from ..enqueue import enqueue_job

    try:
        libs = await db.fetch("SELECT id FROM libraries")
    except Exception as exc:  # noqa: BLE001 - the next refresh plans again
        _log.warning("keyword_index_plan_failed", error=f"{type(exc).__name__}: {exc}"[:200])
        return
    failed = 0
    for r in libs:
        try:
            await enqueue_job(
                db, subject_kind="library", subject_id=r["id"], stage="keyword_index",
                # a plan already waiting at an older priority is moved to this one (a
                # coalesced trigger keeps the lowest number): the plans a 900 left behind
                # the backlog run at the next round
                priority=PLAN_PRIORITY,
                reason={"why": "keyword_index_plan", "by": "system"},
            )  # fmt: skip
        except Exception as exc:  # noqa: BLE001 - the other libraries are planned still
            failed += 1
            _log.warning("keyword_index_plan_failed", error=f"{type(exc).__name__}: {exc}"[:200])
    if not failed:  # a round that failed is tried again at the next refresh
        _LAST_PLAN[:] = [t]


IMPL = StageImpl(run=run, refresh=refresh)
