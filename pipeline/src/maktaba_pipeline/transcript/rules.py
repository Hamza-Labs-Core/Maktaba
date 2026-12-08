"""Scoped learned correction rules applied to new transcripts (Epic 61, story 61.03).

Rules live in ``correction_rules`` (slot 0242) with scope precedence:

    speaker > channel > library > global

When a transcript is committed (``transcribe.commit_transcript`` and
``second_listen._commit``), :func:`maktaba_pipeline.transcript.edits.carry_over` runs first
and :func:`apply_rules` runs immediately after inside a savepoint of the same transaction:

- ``carry_over`` re-applies any live reviewer edits (including prior auto-applied rules)
  onto the new transcript first.
- ``apply_rules`` reads existing live ``transcript_edits`` on ``transcript_id`` and undone
  ``transcript_edits`` across prior transcripts of the same video so re-transcription never
  applies a rule twice, never double-counts ``correction_rules.hits``, never clobbers a human
  override, and never re-applies an auto-rule edit the reviewer explicitly undid.
- ``auto_apply`` rules require ``match_mode == "exact"`` (any folded rule configured as
  ``auto_apply`` is downgraded to ``suggest`` as defense-in-depth against Arabic homograph
  collisions such as ``علي`` vs ``على``). Matched spans exclude surrounding punctuation so
  commas, quotes, and brackets are preserved.
- Each segment's word runs and folded keys are precomputed once, all non-overlapping rule
  matches are resolved in scope-precedence order, and ``auto_apply`` / ``suggest`` actions
  are computed in one right-to-left pass so ``word_flags`` offsets and contexts always match
  the post-edit segment text.
- ``auto_apply`` writes durable ``transcript_edits`` with monotonic ``batch_seq`` under one
  ``batch_id``, shifts packed ``word_data``, bumps ``transcripts.revision``, increments
  ``correction_rules.hits``, and queues ``subtitle_gen`` and ``index`` follow-up jobs
  (matching Go's ``transcript.followUps``) when running outside a stage runner whose graph
  edges already schedule them.
- ``suggest`` rules emit an open ``word_flags`` row with ``near_vocabulary`` and the rule's
  replacement as the top candidate (``source: "correction_rule"``), counting ``hits`` only
  when the same rule/term was not already suggested on a prior transcript of the video.
"""

from __future__ import annotations

from collections.abc import Sequence
from dataclasses import dataclass
from typing import Any
from uuid import uuid4

from ..engine.sql import dumps, loads, now, to_ts, uid
from ..text.arabic import fold
from ..word_review.db import array_param
from .edits import WINDOW_S, _word_runs, apply_text_edit, trim_punct

__all__ = [
    "SCOPE_PRECEDENCE",
    "AppliedRules",
    "CorrectionRule",
    "MARK_BATCH",
    "apply_rules",
    "clear_uncovered_marks",
    "find_rule_spans",
    "load_rules",
]

SCOPE_PRECEDENCE: dict[str, int] = {
    "speaker": 0,
    "channel": 1,
    "library": 2,
    "global": 3,
}


@dataclass(frozen=True, slots=True)
class CorrectionRule:
    id: str
    scope: str
    scope_id: str | None
    language: str
    wrong: str
    wrong_key: str
    right_text: str
    match_mode: str = "folded"  # exact | folded
    action: str = "suggest"  # suggest | auto_apply
    enabled: bool = True


@dataclass(slots=True)
class AppliedRules:
    auto_applied: int = 0
    suggested: int = 0
    batch_id: str | None = None


@dataclass(frozen=True, slots=True)
class _PreparedRule:
    rule: CorrectionRule
    query: str
    n_words: int
    folded_key: str
    first_folded: str
    eff_action: str  # auto_apply | suggest


@dataclass(frozen=True, slots=True)
class _PreparedSegment:
    text: str
    runs: list[tuple[int, int]]
    folded: list[str]
    by_first: dict[str, list[int]]


@dataclass(frozen=True, slots=True)
class _PlannedMatch:
    cs: int
    cl: int
    rule: CorrectionRule
    eff_action: str


def _fkey(text: str) -> str:
    return fold(text).replace(" ", "")


def _prepare_rule(rule: CorrectionRule) -> _PreparedRule | None:
    q = rule.wrong.strip()
    if not q:
        return None
    parts = q.split()
    n = len(parts)
    fk = _fkey(q)
    if rule.match_mode != "exact" and not fk:
        return None
    first_fk = _fkey(parts[0])
    # Defense-in-depth: folded auto_apply is downgraded to suggest to prevent Arabic
    # homograph rewrites (e.g. علي vs على) even if inserted outside the API.
    eff_action = (
        "auto_apply" if rule.action == "auto_apply" and rule.match_mode == "exact" else "suggest"
    )
    return _PreparedRule(
        rule=rule,
        query=q,
        n_words=n,
        folded_key=fk,
        first_folded=first_fk,
        eff_action=eff_action,
    )


def _prepare_segment(text: str) -> _PreparedSegment:
    runs = _word_runs(text)
    folded = [_fkey(text[a:b]) for a, b in runs]
    by_first: dict[str, list[int]] = {}
    for idx, fk in enumerate(folded):
        by_first.setdefault(fk, []).append(idx)
    return _PreparedSegment(text=text, runs=runs, folded=folded, by_first=by_first)


def _match_prepared(seg: _PreparedSegment, pr: _PreparedRule) -> list[tuple[int, int]]:
    runs = seg.runs
    n = pr.n_words
    max_start = len(runs) - n
    if max_start < 0:
        return []
    candidates = seg.by_first.get(pr.first_folded, ()) if pr.first_folded else range(max_start + 1)
    text = seg.text
    out: list[tuple[int, int]] = []
    if pr.rule.match_mode == "exact":
        q = pr.query
        for i in candidates:
            if i > max_start:
                continue
            a, b = runs[i][0], runs[i + n - 1][1]
            if text[a:b] == q:
                out.append((a, b - a))
                continue
            ca, cb = trim_punct(text, a, b)
            if ca < cb and text[ca:cb] == q:
                out.append((ca, cb - ca))
        return out
    folded = seg.folded
    want_key = pr.folded_key
    for i in candidates:
        if i > max_start:
            continue
        if (folded[i] if n == 1 else "".join(folded[i : i + n])) == want_key:
            a, b = runs[i][0], runs[i + n - 1][1]
            ca, cb = trim_punct(text, a, b)
            if ca < cb:
                out.append((ca, cb - ca))
    return out


def find_rule_spans(text: str, rule: CorrectionRule) -> list[tuple[int, int]]:
    """Every whole-word span (char_start, char_len) in ``text`` matched by ``rule``,
    preserving leading and trailing punctuation."""
    if not text:
        return []
    pr = _prepare_rule(rule)
    if pr is None:
        return []
    return _match_prepared(_prepare_segment(text), pr)


def _rank_rules(rules: Sequence[CorrectionRule]) -> list[CorrectionRule]:
    """Order by scope precedence (speaker > channel > library > global), deduplicating
    identical (wrong_key, match_mode) so narrower scopes win."""
    ordered = sorted(
        (r for r in rules if r.enabled),
        key=lambda r: (SCOPE_PRECEDENCE.get(r.scope, 99), r.wrong_key, r.id),
    )
    seen: set[tuple[str, str]] = set()
    out: list[CorrectionRule] = []
    for r in ordered:
        k = (r.wrong_key, r.match_mode)
        if k in seen:
            continue
        seen.add(k)
        out.append(r)
    return out


def _overlaps(cs: int, cl: int, ranges: Sequence[tuple[int, int]]) -> bool:
    ce = cs + cl
    return any(cs < re_ and ce > rs for rs, re_ in ranges)


async def load_rules(
    db: Any,
    *,
    library_id: Any,
    channel_id: Any | None = None,
    speaker_ids: Sequence[Any] = (),
    language: str = "ar",
) -> list[CorrectionRule]:
    """Load enabled correction rules applicable to a transcript, ordered by scope precedence."""
    rows = await db.fetch(
        "SELECT id, scope, scope_id, language, wrong, wrong_key, right_text,"
        " match_mode, action, enabled"
        " FROM correction_rules"
        " WHERE enabled = true AND language = $1",
        language,
    )
    lib_s = str(library_id) if library_id else None
    chan_s = str(channel_id) if channel_id else None
    spk_set = {str(s) for s in speaker_ids if s}
    matched: list[CorrectionRule] = []
    for r in rows:
        scope = str(r["scope"])
        sid = str(r["scope_id"]) if r["scope_id"] is not None else None
        if not (
            scope == "global"
            or (scope == "library" and sid == lib_s)
            or (scope == "channel" and chan_s and sid == chan_s)
            or (scope == "speaker" and sid in spk_set)
        ):
            continue
        matched.append(
            CorrectionRule(
                id=str(r["id"]),
                scope=scope,
                scope_id=sid,
                language=str(r["language"]),
                wrong=str(r["wrong"]),
                wrong_key=str(r["wrong_key"]),
                right_text=str(r["right_text"]),
                match_mode=str(r["match_mode"]),
                action=str(r["action"]),
                enabled=bool(r["enabled"]),
            )
        )
    return _rank_rules(matched)


async def _enqueue_followups(db: Any, video_id: Any, transcript_id: Any, seqs: list[int]) -> None:
    """Queue the same follow-up jobs Go's transcript.followUps queues (subtitle_gen + index)."""
    if getattr(db, "engine_relay", None) is not None:
        # Inside a plugin stage runner (transcribe / second_listen), downstream graph edges
        # already schedule subtitle_gen and index when the stage completes.
        return
    from ..engine.enqueue import enqueue_job

    reason = {"why": "correction_rule", "by": "pipeline"}
    await enqueue_job(
        db,
        subject_kind="video",
        subject_id=video_id,
        stage="subtitle_gen",
        reason=reason,
    )
    await enqueue_job(
        db,
        subject_kind="video",
        subject_id=video_id,
        stage="index",
        reason=reason,
        payload={"transcript_id": str(transcript_id), "seqs": seqs},
    )


async def apply_rules(
    db: Any,
    transcript_id: Any,
    *,
    library_id: Any,
    channel_id: Any | None = None,
    speaker_ids: Sequence[Any] = (),
    language: str = "ar",
    rules: Sequence[CorrectionRule] | None = None,
    enqueue_followups: bool = True,
) -> AppliedRules:
    """Apply matching correction rules to all segments of ``transcript_id``."""
    active_rules = (
        _rank_rules(rules)
        if rules is not None
        else await load_rules(
            db,
            library_id=library_id,
            channel_id=channel_id,
            speaker_ids=speaker_ids,
            language=language,
        )
    )
    res = AppliedRules()
    prepared_rules = [pr for r in active_rules if (pr := _prepare_rule(r)) is not None]
    if not prepared_rules:
        return res

    tr = await db.fetchrow(
        "SELECT video_id, audio_track_id FROM transcripts WHERE id = $1",
        uid(transcript_id),
    )
    segs = list(
        await db.fetch(
            "SELECT seq, start_sec, end_sec, text, word_data"
            " FROM transcript_segments"
            " WHERE transcript_id = $1 ORDER BY seq",
            uid(transcript_id),
        )
    )
    if not segs:
        return res

    # Spans already touched by live edits on this transcript (e.g. from carry_over on
    # re-transcription) are protected so rules never double-apply or overwrite human fixes.
    existing = await db.fetch(
        "SELECT segment_seq, char_start, after FROM transcript_edits"
        " WHERE transcript_id = $1 AND undone_at IS NULL",
        uid(transcript_id),
    )
    protected: dict[int, list[tuple[int, int]]] = {}
    for row in existing:
        cs = int(row["char_start"])
        after_s = str(row["after"] or "")
        protected.setdefault(int(row["segment_seq"]), []).append((cs, cs + max(len(after_s), 1)))

    # Track undone edits and prior suggest flags on this video so re-transcription neither
    # re-applies an auto-rule edit the user undid nor double-counts suggest hits.
    undone_edits: list[tuple[str, str, str, float]] = []
    current_flag_positions: set[tuple[int, int]] = set()
    prior_suggest_hits: list[tuple[str, str, float]] = []
    if tr is not None:
        undone_rows = await db.fetch(
            "SELECT e.before, e.after, s.start_sec"
            " FROM transcript_edits e"
            " JOIN transcripts t ON t.id = e.transcript_id"
            " JOIN transcript_segments s"
            "   ON s.transcript_id = e.transcript_id AND s.seq = e.segment_seq"
            " WHERE t.video_id = $1 AND e.undone_at IS NOT NULL",
            uid(tr["video_id"]),
        )
        for row in undone_rows:
            before_s = str(row["before"] or "")
            undone_edits.append(
                (before_s, _fkey(before_s), str(row["after"] or ""), float(row["start_sec"]))
            )
        flag_rows = await db.fetch(
            "SELECT transcript_id, segment_seq, char_start, start_sec, scores, key"
            " FROM word_flags"
            " WHERE video_id = $1 AND kind = 'word'",
            uid(tr["video_id"]),
        )
        tid_s = str(transcript_id)
        for row in flag_rows:
            if str(row["transcript_id"]) == tid_s:
                current_flag_positions.add((int(row["segment_seq"]), int(row["char_start"])))
                continue
            sc = loads(row["scores"]) if row["scores"] is not None else None
            if isinstance(sc, dict) and sc.get("correction_rule"):
                prior_suggest_hits.append(
                    (
                        str(sc["correction_rule"]),
                        str(row["key"] or ""),
                        float(row["start_sec"] or 0.0),
                    )
                )

    def _was_undone(seg_start: float, orig: str, right_text: str) -> bool:
        if not undone_edits:
            return False
        orig_key = _fkey(orig)
        return any(
            abs(seg_start - u_start) <= WINDOW_S
            and u_after == right_text
            and (u_before == orig or (orig_key and u_key == orig_key))
            for u_before, u_key, u_after, u_start in undone_edits
        )

    def _already_suggested(rule_id: str, key: str, seg_start: float) -> bool:
        return any(
            p_rid == rule_id and p_key == key and abs(seg_start - p_start) <= WINDOW_S
            for p_rid, p_key, p_start in prior_suggest_hits
        )

    batch_id = str(uuid4())
    batch_seq = 0
    rule_hits: dict[str, int] = {}
    edited_seqs: set[int] = set()

    for seg in segs:
        seq = int(seg["seq"])
        seg_start = float(seg["start_sec"])
        text = str(seg["text"] or "")
        data = bytes(seg["word_data"]) if seg["word_data"] else None
        if not text:
            continue

        # 1. Precompute word runs & folded keys once for this segment, then resolve all
        #    non-overlapping rule matches in scope-precedence order.
        prep = _prepare_segment(text)
        claimed = list(protected.get(seq, ()))
        planned: list[_PlannedMatch] = []
        for pr in prepared_rules:
            spans = _match_prepared(prep, pr)
            if not spans:
                continue
            for cs, cl in spans:
                if _overlaps(cs, cl, claimed):
                    continue
                orig = text[cs : cs + cl]
                if orig == pr.rule.right_text:
                    continue
                if pr.eff_action == "auto_apply" and _was_undone(
                    seg_start, orig, pr.rule.right_text
                ):
                    claimed.append((cs, cs + max(cl, 1)))
                    continue
                if pr.eff_action == "suggest" and tr is None:
                    continue
                claimed.append((cs, cs + max(cl, 1)))
                planned.append(_PlannedMatch(cs=cs, cl=cl, rule=pr.rule, eff_action=pr.eff_action))

        if not planned:
            continue

        # 2. One right-to-left pass: apply auto_apply edits right-to-left (preserving earlier
        #    offsets and UndoBatch reverse batch_seq order) while shifting already-recorded
        #    right-side suggest offsets by each edit's delta.
        planned.sort(key=lambda m: m.cs, reverse=True)
        pending_suggests: list[tuple[int, int, CorrectionRule]] = []
        changed = False

        for m in planned:
            if m.eff_action == "auto_apply":
                before = text[m.cs : m.cs + m.cl]
                if before == m.rule.right_text:
                    continue
                text, data = apply_text_edit(text, data, m.cs, m.cl, m.rule.right_text)
                batch_seq += 1
                await db.execute(
                    "INSERT INTO transcript_edits"
                    " (id, transcript_id, segment_seq, char_start, char_len,"
                    "  before, after, batch_id, batch_seq)"
                    " VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)",
                    uid(uuid4()),
                    uid(transcript_id),
                    seq,
                    m.cs,
                    m.cl,
                    before,
                    m.rule.right_text,
                    uid(batch_id),
                    batch_seq,
                )
                delta = len(m.rule.right_text) - m.cl
                if delta != 0 and pending_suggests:
                    pending_suggests = [
                        (s_cs + delta, s_cl, s_rule)
                        if s_cs >= m.cs + m.cl
                        else (s_cs, s_cl, s_rule)
                        for s_cs, s_cl, s_rule in pending_suggests
                    ]
                res.auto_applied += 1
                rule_hits[m.rule.id] = rule_hits.get(m.rule.id, 0) + 1
                edited_seqs.add(seq)
                changed = True
            else:
                pending_suggests.append((m.cs, m.cl, m.rule))

        if changed:
            await db.execute(
                "UPDATE transcript_segments SET text = $3, word_data = $4"
                " WHERE transcript_id = $1 AND seq = $2",
                uid(transcript_id),
                seq,
                text,
                data,
            )

        # 3. Emit suggest word_flags using the final post-edit segment text and shifted offsets.
        if tr is not None and pending_suggests:
            for s_cs, s_cl, rule in reversed(pending_suggests):
                if (seq, s_cs) in current_flag_positions:
                    continue
                orig = text[s_cs : s_cs + s_cl]
                if orig == rule.right_text:
                    continue
                key = _fkey(orig)
                await db.execute(
                    "INSERT INTO word_flags"
                    " (id, kind, transcript_id, video_id, library_id, audio_track_id,"
                    "  segment_seq, char_start, char_len, start_sec, end_sec,"
                    "  original, context, language, reasons, scores, priority,"
                    "  candidates, key, status)"
                    " VALUES ($1, 'word', $2, $3, $4, $5, $6, $7, $8, $9, $10,"
                    "  $11, $12, $13, $14, $15, 0.85, $16, $17, 'open')"
                    " ON CONFLICT (transcript_id, segment_seq, char_start) DO NOTHING",
                    uid(uuid4()),
                    uid(transcript_id),
                    uid(tr["video_id"]),
                    uid(library_id),
                    tr["audio_track_id"],
                    seq,
                    s_cs,
                    s_cl,
                    seg_start,
                    float(seg["end_sec"]),
                    orig,
                    text,
                    language,
                    array_param(db, ["near_vocabulary"]),
                    dumps({"correction_rule": rule.id, "time_estimated": True}),
                    dumps([{"text": rule.right_text, "source": "correction_rule", "score": 1.0}]),
                    key,
                )
                current_flag_positions.add((seq, s_cs))
                res.suggested += 1
                if not _already_suggested(rule.id, key, seg_start):
                    rule_hits[rule.id] = rule_hits.get(rule.id, 0) + 1

    if res.auto_applied > 0:
        res.batch_id = batch_id
        await db.execute(
            "UPDATE transcripts SET revision = revision + 1 WHERE id = $1",
            uid(transcript_id),
        )
        if enqueue_followups and tr is not None:
            await _enqueue_followups(db, tr["video_id"], transcript_id, sorted(edited_seqs))
    ts = to_ts(db, now())
    for rid, delta in rule_hits.items():
        await db.execute(
            "UPDATE correction_rules SET hits = hits + $2, updated_at = $3 WHERE id = $1",
            uid(rid),
            delta,
            ts,
        )
    return res


# --- rules_skipped marks (Epic 62 story 62.10) ---------------------------------------------

#: how many marks one clearing batch takes, each batch its own transaction
MARK_BATCH = 5000

#: One batch of the marks nothing will ever catch up: a transcript marked
#: ``rules_skipped`` (made while review was off) that no enabled automatic rule covers (none
#: for its library, its speakers, or globally, in its language: what the commit would have
#: applied), or that a catch-up never visits (no longer active, or its video deleted). No
#: cursor: each batch takes the next marks still there, since a cleared row leaves the
#: partial index ``transcripts_rules_skipped_idx`` (slot 0248). A folded ``auto_apply`` rule
#: only suggests (:func:`apply_rules`), so it covers nothing; a channel rule names no video
#: the commit resolves (it passes no channel). The same statement as the Go host op's
#: (``api/internal/plugins/hostops/review/catchup.go``).
_CLEAR_UNCOVERED = """
UPDATE transcripts SET metadata = metadata - 'rules_skipped'
 WHERE id IN (
   SELECT t.id FROM transcripts t JOIN videos v ON v.id = t.video_id
    WHERE t.metadata->>'rules_skipped' = 'true'
      AND (NOT t.is_active OR v.deleted_at IS NOT NULL OR NOT EXISTS (
        SELECT 1 FROM correction_rules r
         WHERE r.enabled AND r.action = 'auto_apply' AND r.match_mode = 'exact'
           AND r.language = t.language
           AND (r.scope = 'global'
                OR (r.scope = 'library' AND r.scope_id = v.library_id)
                OR (r.scope = 'speaker' AND r.scope_id IN (
                      SELECT s.id FROM speakers s WHERE s.video_id = t.video_id)))))
    LIMIT $1)
RETURNING id
"""


async def clear_uncovered_marks(db: Any, *, batch: int = MARK_BATCH) -> int:
    """Clear, in batches of ``batch`` (each its own transaction, so no long lock on
    ``transcripts``), the ``rules_skipped`` marks no catch-up run would ever clear (see
    :data:`_CLEAR_UNCOVERED`); with no enabled automatic rule at all, every mark. Postgres
    only: a SQLite home marks nothing. Answers how many were cleared."""
    if getattr(db, "dialect", "") != "postgres":
        return 0
    total = 0
    while True:
        async with db.transaction():
            rows = await db.fetch(_CLEAR_UNCOVERED, batch)
        total += len(rows)
        if len(rows) < batch:
            return total
