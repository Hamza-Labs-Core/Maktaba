"""Scoped learned correction rules applied to new transcripts (Epic 61, story 61.03).

Rules live in ``correction_rules`` (slot 0242) with scope precedence:

    speaker > channel > library > global

When a transcript is created or updated, :func:`apply_rules` loads enabled rules matching
its language and scopes, then processes each segment:

- ``auto_apply`` rules replace whole-word spans (exact or Arabic-folded via
  :func:`maktaba_pipeline.transcript.edits.find_spans`), shift packed ``word_data``, record
  a durable ``transcript_edits`` row under a batch id, bump ``transcripts.revision``, and
  increment ``correction_rules.hits``.
- ``suggest`` rules emit an open ``word_flags`` row with ``near_vocabulary`` and the rule's
  replacement as the top candidate (``source: "correction_rule"``).
"""

from __future__ import annotations

from collections.abc import Sequence
from dataclasses import dataclass
from typing import Any
from uuid import uuid4

from ..engine.sql import dumps, uid
from ..text.arabic import fold
from ..word_review.db import array_param
from .edits import _word_runs, apply_text_edit, find_spans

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
    return out


def find_rule_spans(text: str, rule: CorrectionRule) -> list[tuple[int, int]]:
    """Every whole-word span (char_start, char_len) in ``text`` matched by ``rule``."""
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


async def apply_rules(
    db: Any,
    transcript_id: Any,
    *,
    library_id: Any,
    channel_id: Any | None = None,
    speaker_ids: Sequence[Any] = (),
    language: str = "ar",
    rules: Sequence[CorrectionRule] | None = None,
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

    batch_id = str(uuid4())
    rule_hits: dict[str, int] = {}

    for seg in segs:
        seq = int(seg["seq"])
        text = str(seg["text"] or "")
        data = bytes(seg["word_data"]) if seg["word_data"] else None
        changed = False

        for rule in active_rules:
            spans = find_rule_spans(text, rule)
            if not spans:
                continue
            if rule.action == "auto_apply":
                # Apply right-to-left so earlier code-point offsets stay valid.
                for cs, cl in reversed(spans):
                    before = text[cs : cs + cl]
                    if before == rule.right_text:
                        continue
                    text, data = apply_text_edit(text, data, cs, cl, rule.right_text)
                    await db.execute(
                        "INSERT INTO transcript_edits"
                        " (id, transcript_id, segment_seq, char_start, char_len,"
                        "  before, after, batch_id)"
                        " VALUES ($1, $2, $3, $4, $5, $6, $7, $8)",
                        uid(uuid4()),
                        uid(transcript_id),
                        seq,
                        cs,
                        cl,
                        before,
                        rule.right_text,
                        uid(batch_id),
                    )
                    res.auto_applied += 1
                    rule_hits[rule.id] = rule_hits.get(rule.id, 0) + 1
                    changed = True
            elif rule.action == "suggest" and tr is not None:
                for cs, cl in spans:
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
    for rid, delta in rule_hits.items():
        await db.execute(
            "UPDATE correction_rules SET hits = hits + $2, updated_at = now() WHERE id = $1",
            uid(rid),
            delta,
        )
    return res
