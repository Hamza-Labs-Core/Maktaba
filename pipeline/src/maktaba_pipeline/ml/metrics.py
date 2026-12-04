"""Arabic-aware ASR WER and CER scoring (Epic 61, story 61.04).

Pure Python, deterministic, zero external ML dependencies.

Two normalization modes:
- ``strict``: Unicode NFC, collapse whitespace, strip ASCII and Arabic punctuation while
  preserving hamza, ta-marbuta, ya/alef-maqsura, and diacritics.
- ``arabic_normalized``: reuses :func:`maktaba_pipeline.text.arabic.fold` (strips harakat,
  tatweel, and bidi controls; unifies ``أ/إ/آ/ٱ → ا``, ``ة → ه``, ``ى/ئ/ی → ي``,
  ``ؤ → و``, ``ک → ك``; Latin digits; strips punctuation).
"""

from __future__ import annotations

import re
import unicodedata
from collections.abc import Iterable, Mapping, Sequence
from dataclasses import dataclass, field
from typing import Any

from ..text.arabic import fold

__all__ = [
    "EditCounts",
    "EvalReport",
    "EvalSample",
    "SampleDiff",
    "StratumMetrics",
    "compare_hypotheses",
    "edit_distance_ops",
    "evaluate_asr",
    "normalize_arabic",
    "normalize_strict",
]

_PUNCT_RE = re.compile(r"[.,!?;:،؛؟()\[\]{}«»\"'“”‘’\-—–_/\\…*#%٪]+")


def normalize_strict(text: str) -> str:
    """NFC + strip punctuation + collapse whitespace (keeps hamza/harakat/ta-marbuta)."""
    s = unicodedata.normalize("NFC", text or "")
    s = _PUNCT_RE.sub(" ", s)
    return " ".join(s.split())


def normalize_arabic(text: str) -> str:
    """Arabic-normalized comparison form (harakat/tatweel/hamza/ta-marbuta/ya folded)."""
    return fold(text or "")


@dataclass(frozen=True, slots=True)
class EditCounts:
    substitutions: int
    deletions: int
    insertions: int
    ref_len: int

    @property
    def edits(self) -> int:
        return self.substitutions + self.deletions + self.insertions

    @property
    def rate(self) -> float:
        if self.ref_len == 0:
            return 0.0 if self.edits == 0 else 1.0
        return self.edits / self.ref_len


def edit_distance_ops(ref: Sequence[str], hyp: Sequence[str]) -> EditCounts:
    """Exact minimum edit distance returning (substitutions, deletions, insertions, ref_len)."""
    n, m = len(ref), len(hyp)
    # dp[j] stores (total_edits, sub, del, ins)
    prev: list[tuple[int, int, int, int]] = [(j, 0, 0, j) for j in range(m + 1)]
    for i in range(1, n + 1):
        r_tok = ref[i - 1]
        cur: list[tuple[int, int, int, int]] = [(i, 0, i, 0)]
        for j in range(1, m + 1):
            cost_sub = 0 if r_tok == hyp[j - 1] else 1
            p_diag = prev[j - 1]
            cand_sub = (p_diag[0] + cost_sub, p_diag[1] + cost_sub, p_diag[2], p_diag[3])
            p_up = prev[j]
            cand_del = (p_up[0] + 1, p_up[1], p_up[2] + 1, p_up[3])
            p_left = cur[j - 1]
            cand_ins = (p_left[0] + 1, p_left[1], p_left[2], p_left[3] + 1)
            best = cand_sub
            if cand_del[0] < best[0]:
                best = cand_del
            if cand_ins[0] < best[0]:
                best = cand_ins
            cur.append(best)
        prev = cur
    _, subs, dels, ins = prev[m]
    return EditCounts(substitutions=subs, deletions=dels, insertions=ins, ref_len=n)


def _char_seq(text: str) -> list[str]:
    return [c for c in text if not c.isspace()]


@dataclass(frozen=True, slots=True)
class EvalSample:
    """One reference + hypothesis pair to score."""

    sample_id: str
    reference: str
    hypothesis: str
    stratum: str = "default"
    duration_sec: float = 0.0


@dataclass(slots=True)
class StratumMetrics:
    samples: int = 0
    duration_sec: float = 0.0
    strict_w_sub: int = 0
    strict_w_del: int = 0
    strict_w_ins: int = 0
    strict_w_ref: int = 0
    strict_c_edits: int = 0
    strict_c_ref: int = 0
    norm_w_sub: int = 0
    norm_w_del: int = 0
    norm_w_ins: int = 0
    norm_w_ref: int = 0
    norm_c_edits: int = 0
    norm_c_ref: int = 0

    def add(self, ref: str, hyp: str, duration_sec: float = 0.0) -> None:
        self.samples += 1
        self.duration_sec += max(0.0, duration_sec)

        rs, hs = normalize_strict(ref), normalize_strict(hyp)
        sw = edit_distance_ops(rs.split(), hs.split())
        sc = edit_distance_ops(_char_seq(rs), _char_seq(hs))
        self.strict_w_sub += sw.substitutions
        self.strict_w_del += sw.deletions
        self.strict_w_ins += sw.insertions
        self.strict_w_ref += sw.ref_len
        self.strict_c_edits += sc.edits
        self.strict_c_ref += sc.ref_len

        rn, hn = normalize_arabic(ref), normalize_arabic(hyp)
        nw = edit_distance_ops(rn.split(), hn.split())
        nc = edit_distance_ops(_char_seq(rn), _char_seq(hn))
        self.norm_w_sub += nw.substitutions
        self.norm_w_del += nw.deletions
        self.norm_w_ins += nw.insertions
        self.norm_w_ref += nw.ref_len
        self.norm_c_edits += nc.edits
        self.norm_c_ref += nc.ref_len

    @staticmethod
    def _ratio(num: int, den: int) -> float:
        if den == 0:
            return 0.0 if num == 0 else 1.0
        return round(num / den, 6)

    @property
    def wer_strict(self) -> float:
        return self._ratio(
            self.strict_w_sub + self.strict_w_del + self.strict_w_ins, self.strict_w_ref
        )

    @property
    def cer_strict(self) -> float:
        return self._ratio(self.strict_c_edits, self.strict_c_ref)

    @property
    def wer_norm(self) -> float:
        return self._ratio(self.norm_w_sub + self.norm_w_del + self.norm_w_ins, self.norm_w_ref)

    @property
    def cer_norm(self) -> float:
        return self._ratio(self.norm_c_edits, self.norm_c_ref)

    def as_dict(self) -> dict[str, Any]:
        return {
            "samples": self.samples,
            "duration_sec": round(self.duration_sec, 2),
            "wer_strict": self.wer_strict,
            "cer_strict": self.cer_strict,
            "wer_norm": self.wer_norm,
            "cer_norm": self.cer_norm,
            "strict_words": {
                "ref": self.strict_w_ref,
                "sub": self.strict_w_sub,
                "del": self.strict_w_del,
                "ins": self.strict_w_ins,
            },
            "norm_words": {
                "ref": self.norm_w_ref,
                "sub": self.norm_w_sub,
                "del": self.norm_w_del,
                "ins": self.norm_w_ins,
            },
        }


@dataclass(frozen=True, slots=True)
class SampleDiff:
    sample_id: str
    stratum: str
    reference: str
    baseline: str
    candidate: str
    baseline_wer_norm: float
    candidate_wer_norm: float
    delta_wer_norm: float  # negative is an improvement

    def as_dict(self) -> dict[str, Any]:
        return {
            "sample_id": self.sample_id,
            "stratum": self.stratum,
            "reference": self.reference,
            "baseline": self.baseline,
            "candidate": self.candidate,
            "baseline_wer_norm": round(self.baseline_wer_norm, 6),
            "candidate_wer_norm": round(self.candidate_wer_norm, 6),
            "delta_wer_norm": round(self.delta_wer_norm, 6),
        }


@dataclass(slots=True)
class EvalReport:
    overall: StratumMetrics = field(default_factory=StratumMetrics)
    per_stratum: dict[str, StratumMetrics] = field(default_factory=dict)

    def as_dict(self) -> dict[str, Any]:
        return {
            "overall": self.overall.as_dict(),
            "per_stratum": {k: v.as_dict() for k, v in sorted(self.per_stratum.items())},
        }


def evaluate_asr(samples: Iterable[EvalSample]) -> EvalReport:
    """Score a collection of reference/hypothesis pairs overall and per stratum."""
    report = EvalReport()
    for s in samples:
        report.overall.add(s.reference, s.hypothesis, s.duration_sec)
        st = report.per_stratum.setdefault(s.stratum, StratumMetrics())
        st.add(s.reference, s.hypothesis, s.duration_sec)
    return report


def compare_hypotheses(
    refs: Mapping[str, tuple[str, str]],
    baseline: Mapping[str, str],
    candidate: Mapping[str, str],
    *,
    top_k: int = 20,
) -> dict[str, Any]:
    """Compare baseline vs candidate hypotheses on shared sample ids.

    ``refs`` maps ``sample_id -> (reference_text, stratum)``.
    Returns overall metrics for both, delta, and top improvements/regressions.
    """
    base_samples: list[EvalSample] = []
    cand_samples: list[EvalSample] = []
    diffs: list[SampleDiff] = []

    for sid, (ref_text, stratum) in sorted(refs.items()):
        b_hyp = baseline.get(sid, "")
        c_hyp = candidate.get(sid, "")
        base_samples.append(EvalSample(sid, ref_text, b_hyp, stratum))
        cand_samples.append(EvalSample(sid, ref_text, c_hyp, stratum))

        rn = normalize_arabic(ref_text).split()
        bw = edit_distance_ops(rn, normalize_arabic(b_hyp).split()).rate
        cw = edit_distance_ops(rn, normalize_arabic(c_hyp).split()).rate
        if abs(cw - bw) > 1e-9:
            diffs.append(
                SampleDiff(
                    sample_id=sid,
                    stratum=stratum,
                    reference=ref_text,
                    baseline=b_hyp,
                    candidate=c_hyp,
                    baseline_wer_norm=bw,
                    candidate_wer_norm=cw,
                    delta_wer_norm=cw - bw,
                )
            )

    base_rep = evaluate_asr(base_samples)
    cand_rep = evaluate_asr(cand_samples)
    improvements = sorted(diffs, key=lambda d: d.delta_wer_norm)[:top_k]
    regressions = sorted(diffs, key=lambda d: d.delta_wer_norm, reverse=True)[:top_k]

    return {
        "baseline": base_rep.as_dict(),
        "candidate": cand_rep.as_dict(),
        "delta": {
            "wer_strict": round(cand_rep.overall.wer_strict - base_rep.overall.wer_strict, 6),
            "cer_strict": round(cand_rep.overall.cer_strict - base_rep.overall.cer_strict, 6),
            "wer_norm": round(cand_rep.overall.wer_norm - base_rep.overall.wer_norm, 6),
            "cer_norm": round(cand_rep.overall.cer_norm - base_rep.overall.cer_norm, 6),
        },
        "improvements": [d.as_dict() for d in improvements if d.delta_wer_norm < 0],
        "regressions": [d.as_dict() for d in regressions if d.delta_wer_norm > 0],
    }
