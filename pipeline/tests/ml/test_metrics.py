"""Tests for Arabic-aware WER/CER scoring (Epic 61, story 61.04)."""

from __future__ import annotations

from maktaba_pipeline.ml.metrics import (
    EvalSample,
    compare_hypotheses,
    edit_distance_ops,
    evaluate_asr,
    normalize_arabic,
    normalize_strict,
)


def test_arabic_normalization_handles_diacritics_hamza_ta_marbuta_and_persian() -> None:
    ref = "قَالَ الإِمَامُ البُخَارِيُّ: الصَّلَاةُ نُورٌ."
    hyp = "قال الامام البخارى الصلاه نور"
    assert normalize_arabic(ref) == normalize_arabic(hyp)
    assert normalize_strict(ref) != normalize_strict(hyp)
    # Persian look-alikes ی and ک fold to Arabic ي and ك
    assert normalize_arabic("کتاب یوسف") == normalize_arabic("كتاب يوسف")


def test_normalize_strict_strips_ellipsis_and_symbols_keeping_orthography() -> None:
    text = "قَالَ… *الإِمَامُ* #1 100% ٥٠٪!"
    assert normalize_strict(text) == "قَالَ الإِمَامُ 1 100 ٥٠"


def test_edit_distance_ops_exact_breakdown() -> None:
    ops = edit_distance_ops(["a", "b", "c", "d"], ["a", "x", "c", "d", "e"])
    assert ops.substitutions == 1
    assert ops.deletions == 0
    assert ops.insertions == 1
    assert ops.ref_len == 4
    assert ops.rate == 0.5


def test_evaluate_asr_per_stratum_and_strict_vs_norm() -> None:
    rep = evaluate_asr(
        [
            EvalSample(
                "s1", "قال الإمام أحمد، رحمه الله", "قال الامام احمد رحمه الله", "spk-1", 5.0
            ),
            EvalSample("s2", "الحمد لله رب العالمين", "الحمد لله العالمين", "spk-2", 4.0),
        ]
    )
    # s1 matches completely under arabic_normalized, s2 has 1 deletion of 4 ref words
    assert rep.per_stratum["spk-1"].wer_norm == 0.0
    assert rep.per_stratum["spk-1"].wer_strict > 0.0
    assert rep.per_stratum["spk-2"].wer_norm == 0.25
    assert rep.overall.samples == 2
    assert rep.overall.duration_sec == 9.0


def test_compare_hypotheses_ranks_improvements_and_regressions() -> None:
    refs = {
        "a": ("قال البخاري في صحيحه", "spk-1"),
        "b": ("باب الإيمان بالله", "spk-2"),
    }
    base = {"a": "قال البخري في صحيفه", "b": "باب الإيمان بالله"}
    cand = {"a": "قال البخاري في صحيحه", "b": "باب الامان"}
    diff = compare_hypotheses(refs, base, cand)
    assert len(diff["improvements"]) == 1
    assert diff["improvements"][0]["sample_id"] == "a"
    assert len(diff["regressions"]) == 1
    assert diff["regressions"][0]["sample_id"] == "b"
