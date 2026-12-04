"""Scoped learned correction rules applied to new transcripts (Epic 61, story 61.03).

Rules live in ``correction_rules`` (slot 0242) with scope precedence:

    speaker > channel > library > global

When a transcript is committed (``transcribe.commit_transcript`` and
``second_listen._commit``), :func:`maktaba_pipeline.transcript.edits.carry_over` runs first
and :func:`apply_rules` runs immediately after inside the same transaction:

- ``carry_over`` re-applies any live reviewer edits (including prior auto-applied rules)
  onto the new transcript first.
- ``apply_rules`` reads existing live ``transcript_edits`` on ``transcript_id`` and skips
  any span overlapping an already-edited range, so re-transcription never applies a rule
  twice, never double-counts ``correction_rules.hits``, and never clobbers a human override.
- ``auto_apply`` rules require ``match_mode == "exact"`` (any folded rule configured as
  ``auto_apply`` is downgraded to ``suggest`` as defense-in-depth against Arabic homograph
  collisions such as ``علي`` vs ``على``). Matched spans exclude surrounding punctuation so
  commas, quotes, and brackets are preserved.
- ``auto_apply`` writes durable ``transcript_edits`` with monotonic ``batch_seq`` under one
  ``batch_id``, shifts packed ``word_data``, bumps ``transcripts.revision``, increments
  ``correction_rules.hits``, and queues ``subtitle_gen`` and ``index`` follow-up jobs
  (matching Go's ``transcript.followUps``) when running outside a stage runner whose graph
  edges already schedule them.
- ``suggest`` rules emit an open ``word_flags`` row with ``near_vocabulary`` and the rule's
  replacement as the top candidate (``source: "correction_rule"``).
"""

from __future__ import annotations

from collections.abc import Sequence
from dataclasses import dataclass
from typing import Any
from uuid import uuid4

from ..engine.sql import dumps, now, to_ts, uid
from ..text.arabic import fold
from ..word_review.db import array_param
from .edits import _word_runs, apply_text_edit, find_spans, trim_punct

__all__ = [
    "SCOPE_PRECEDENCE",
    "AppliedRules",
    "CorrectionRule",
    "apply_rules",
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


def _exact_spans(text: str, wanted: str) -> list[tuple[int, int]]:
    q = wanted.strip()
    if not q or not text:
        return []
    n = max(1, len(q.split()))
    runs = _word_runs(text)
    out: list[tuple[int, int]] = []
    for i in range(len(runs) - n + 1):
        a, b = runs[i][0], runs[i + n - 1][1]
        if text[a:b] == q:
            out.append((a, b - a))
            continue
        ca, cb = trim_punct(text, a, b)
        if ca < cb and text[ca:cb] == q:
            out.append((ca, cb - ca))
    return out


def find_rule_spans(text: str, rule: CorrectionRule) -> list[tuple[int, int]]:
    """Every whole-word span (char_start, char_len) in ``text`` matched by ``rule``,
    preserving leading and trailing punctuation."""
    if rule.match_mode == "exact":
        return _exact_spans(text, rule.wrong)
    return find_spans(text, rule.wrong)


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
    try:
        rows = await db.fetch(
            "SELECT id, scope, scope_id, language, wrong, wrong_key, right_text,"
            " match_mode, action, enabled"
            " FROM correction_rules"
            " WHERE enabled = true AND language = $1",
            language,
        )
    except Exception:  # noqa: BLE001 - database without slot 0242 has no rules
        return []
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


async def _enqueue_followups(
    db: Any, video_id: Any, transcript_id: Any, seqs: list[int]
) -> None:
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
    if not active_rules:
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

    batch_id = str(uuid4())
    batch_seq = 0
    rule_hits: dict[str, int] = {}
    edited_seqs: set[int] = set()

    for seg in segs:
        seq = int(seg["seq"])
        text = str(seg["text"] or "")
        data = bytes(seg["word_data"]) if seg["word_data"] else None
        seg_protected = list(protected.get(seq, ()))
        changed = False

        for rule in active_rules:
            spans = find_rule_spans(text, rule)
            if not spans:
                continue
            # Defense-in-depth: folded auto_apply is downgraded to suggest to prevent Arabic
            # homograph rewrites (e.g. علي vs على) even if inserted outside the API.
            eff_action = (
                "auto_apply"
                if rule.action == "auto_apply" and rule.match_mode == "exact"
                else "suggest"
            )
            if eff_action == "auto_apply":
                # Apply right-to-left so earlier code-point offsets stay valid.
                for cs, cl in reversed(spans):
                    if _overlaps(cs, cl, seg_protected):
                        continue
                    before = text[cs : cs + cl]
                    if before == rule.right_text:
                        continue
                    text, data = apply_text_edit(text, data, cs, cl, rule.right_text)
                    batch_seq += 1
                    await db.execute(
                        "INSERT INTO transcript_edits"
                        " (id, transcript_id, segment_seq, char_start, char_len,"
                        "  before, after, batch_id, batch_seq)"
                        " VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)",
                        uid(uuid4()),
                        uid(transcript_id),
                        seq,
                        cs,
                        cl,
                        before,
                        rule.right_text,
                        uid(batch_id),
                        batch_seq,
                    )
                    delta = len(rule.right_text) - cl
                    seg_protected = [
                        (rs + delta, re_ + delta) if rs >= cs + cl else (rs, re_)
                        for rs, re_ in seg_protected
                    ]
                    seg_protected.append((cs, cs + max(len(rule.right_text), 1)))
                    res.auto_applied += 1
                    rule_hits[rule.id] = rule_hits.get(rule.id, 0) + 1
                    edited_seqs.add(seq)
                    changed = True
            elif tr is not None:
                for cs, cl in spans:
                    if _overlaps(cs, cl, seg_protected):
                        continue
                    orig = text[cs : cs + cl]
                    if orig == rule.right_text:
                        continue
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
                        cs,
                        cl,
                        float(seg["start_sec"]),
                        float(seg["end_sec"]),
                        orig,
                        text,
                        language,
                        array_param(db, ["near_vocabulary"]),
                        dumps({"correction_rule": rule.id, "time_estimated": True}),
                        dumps(
                            [{"text": rule.right_text, "source": "correction_rule", "score": 1.0}]
                        ),
                        fold(orig).replace(" ", ""),
                    )
                    res.suggested += 1
                    rule_hits[rule.id] = rule_hits.get(rule.id, 0) + 1

        if changed:
            await db.execute(
                "UPDATE transcript_segments SET text = $3, word_data = $4"
                " WHERE transcript_id = $1 AND seq = $2",
                uid(transcript_id),
                seq,
                text,
                data,
            )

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
