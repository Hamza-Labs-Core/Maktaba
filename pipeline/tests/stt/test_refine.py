"""The second listen (stt/refine.py): Whisper's words corrected by Cohere's."""

from __future__ import annotations

import dataclasses
import math
from typing import Any

import pytest
from maktaba_fp_transcription.stages import transcribe as stage

from maktaba_pipeline.classify.quran import verse_runs
from maktaba_pipeline.stt import refine as rf
from maktaba_pipeline.stt.settings import (
    HEARD_DIFFERENTLY,
    INSERTED,
    QURAN,
    SAMPLE_RATE,
    Sentence,
    Transcript,
    Word,
)
from maktaba_pipeline.text.arabic import fold


class FakeDictionary:
    def __init__(self, spellings: dict[str, str]) -> None:
        self.spellings = spellings

    def spell(self, word: str) -> str | None:
        return self.spellings.get(word)


def timed(text: str, start: float = 0.0, step: float = 0.5, prob: float = 0.9) -> list[Word]:
    return [
        Word(start + i * step, start + (i + 1) * step, w, prob) for i, w in enumerate(text.split())
    ]


def sentence(text: str, start: float = 0.0, step: float = 0.5) -> Sentence:
    words = timed(text, start, step)
    return Sentence(start, words[-1][1], text, -0.1, 0.01, words)


def no_speller() -> rf.Speller:
    return rf.Speller([], None)


# ------------------------------------------------------------------ verse runs


def test_verse_runs_marks_recitation_and_not_speech() -> None:
    words = fold("قال الشيخ والسماء ذات البروج واليوم الموعود ثم سكت").split()
    marks = verse_runs(words)
    assert marks == [False, False, True, True, True, True, True, False, False]


def test_verse_runs_ignores_short_matches() -> None:
    assert not any(verse_runs(fold("قال الله تعالى").split()))


# ------------------------------------------------------------------ spelling


def test_speller_prefers_whisper_spelling_in_the_same_file() -> None:
    sp = rf.Speller(["الأرض", "خليفة", "خليفة"], FakeDictionary({"خليفه": "خليفهx"}))
    assert sp.spell("الارض") == "الأرض"
    assert sp.spell("خليفه،") == "خليفة،"  # punctuation kept around the word


def test_speller_falls_back_to_the_dictionary() -> None:
    sp = rf.Speller([], FakeDictionary({"بحفنه": "بحفنة"}))
    assert sp.spell("بحفنه") == "بحفنة"


def test_speller_refuses_a_dictionary_word_with_other_letters() -> None:
    sp = rf.Speller([], FakeDictionary({"تبغون": "تبعون"}))
    assert sp.spell("تبغون") == "تبغون"


def test_speller_keeps_unknown_words() -> None:
    assert rf.Speller([], FakeDictionary({})).spell("ملوش") == "ملوش"


# ------------------------------------------------------------------ merging


def test_merge_keeps_whisper_where_they_agree() -> None:
    w = timed("قال الإمام مالك")
    merged, changed = rf.merge_words(w, "قال الامام مالك", [False] * 3, no_speller())
    assert merged == w and changed == 0


def test_merge_takes_cohere_where_they_disagree_on_the_same_time() -> None:
    w = timed("أن الله لا يعيب جل وعلا")
    merged, changed = rf.merge_words(w, "أن الله لا يغيب جل وعلا", [False] * 6, no_speller())
    assert [x[2] for x in merged] == ["أن", "الله", "لا", "يغيب", "جل", "وعلا"]
    assert merged[3][:2] == w[3][:2] and changed == 1


def test_merge_spreads_several_words_over_the_replaced_ones() -> None:
    w = timed("وقيل لأي بك خليفة")
    merged, _ = rf.merge_words(w, "وقيل لأبي بكر خليفة", [False] * 4, no_speller())
    assert [x[2] for x in merged] == ["وقيل", "لأبي", "بكر", "خليفة"]
    assert merged[1][0] == w[1][0] and merged[2][1] == w[2][1]


def test_merge_puts_missed_words_in_the_gap() -> None:
    w = [Word(0.0, 0.5, "قال"), Word(2.0, 2.5, "خليفة")]
    merged, changed = rf.merge_words(w, "قال رسول الله خليفة", [False] * 2, no_speller())
    assert [x[2] for x in merged] == ["قال", "رسول", "الله", "خليفة"]
    assert merged[1][0] == 0.5 and merged[2][1] == 2.0 and changed == 2


def test_merge_never_touches_a_verse() -> None:
    w = timed("والسماء ذات البروج")
    merged, changed = rf.merge_words(w, "والسماء ذات البروز", [True] * 3, no_speller())
    assert [x.as_tuple() for x in merged] == [x.as_tuple() for x in w] and changed == 0
    assert all(x.flags & QURAN for x in merged)  # Epic 52: marked as a verse run


def test_merge_ignores_punctuation_only_differences() -> None:
    w = timed("نعم ؟")
    merged, changed = rf.merge_words(w, "نعم", [False] * 2, no_speller())
    assert merged == w and changed == 0


def test_merge_respells_what_cohere_heard() -> None:
    w = timed("أخذ بحثنة من التمر")
    sp = rf.Speller([x[2] for x in w], FakeDictionary({"بحفنه": "بحفنة"}))
    merged, _ = rf.merge_words(w, "اخذ بحفنه من التمر", [False] * 4, sp)
    assert [x[2] for x in merged] == ["أخذ", "بحفنة", "من", "التمر"]


# ------------------------------------------------------------------ stretches


def test_chunks_group_whole_sentences_up_to_the_limit() -> None:
    ss = [sentence("ا ب", 0), sentence("ج د", 10), sentence("ه و", 25), sentence("ز", 40)]
    ss.insert(2, Sentence(20, 21, "بلا كلمات", -1, 0.9, None))  # no words: splits the stretch
    assert rf.chunks(ss, limit=28) == [[0, 1], [3, 4]]
    assert rf.chunks(ss, limit=10) == [[0], [1], [3], [4]]
    ss[2].text = "…"  # nothing said there: it ends no stretch
    assert rf.chunks(ss, limit=28) == [[0, 1, 3], [4]]


def transcript(*ss: Sentence) -> Transcript:
    return Transcript(list(ss), 60.0, "ar", "turbo", 1.0)


def silence(sec: float = 60.0) -> list[float]:
    return [0.0] * int(sec * SAMPLE_RATE)


def test_refine_corrects_words_and_reports() -> None:
    t = transcript(sentence("أن الله لا يعيب جل وعلا", 0), sentence("وقيل لأي بك خليفة", 5))
    stats = rf.refine(t, silence(), lambda _a: ["أن الله لا يغيب جل وعلا وقيل لأبي بكر خليفة"],
                      None, "cohere")  # fmt: skip
    assert [s.text for s in t.sentences] == ["أن الله لا يغيب جل وعلا", "وقيل لأبي بكر خليفة"]
    assert stats.as_dict() == {
        "model": "cohere", "stretches": 1, "kept": 0, "words": 10, "changed": 3,
        "quran_words": 0,
    }  # fmt: skip


def test_refine_keeps_whisper_when_the_two_barely_agree() -> None:
    t = transcript(sentence("والسماء ذات البروج واليوم الموعود"))
    before = [s.text for s in t.sentences]
    stats = rf.refine(t, silence(), lambda _a: ["سورة الأعراف الدرس الثاني"], None, "cohere")
    assert [s.text for s in t.sentences] == before and stats.kept == 1


def test_refine_survives_a_failing_recogniser() -> None:
    t = transcript(sentence("قال الشيخ كلاما طويلا"))

    def boom(_a: Any) -> list[str]:
        raise RuntimeError("GPU")

    stats = rf.refine(t, silence(), boom, None, "cohere")
    assert t.sentences[0].text == "قال الشيخ كلاما طويلا"
    assert stats.kept == 1 and stats.errors == ["RuntimeError: GPU"]


def test_refine_never_drops_words_cohere_did_not_hear() -> None:
    # Cohere loses words at the edge of a stretch: a gap in its text is not silence
    t = transcript(sentence("قال الشيخ في الدرس الأول كلاما", 0), sentence("بلا عقل ولا وعي", 4))
    stats = rf.refine(t, silence(), lambda _a: ["قال الشيخ في الدرس الأول كلاما"], None, "c")
    assert [s.text for s in t.sentences] == ["قال الشيخ في الدرس الأول كلاما", "بلا عقل ولا وعي"]
    assert stats.changed == 0


def test_merge_keeps_whisper_where_cohere_heard_nothing() -> None:
    w = timed("هذا كلام بلا عقل ولا وعي")
    merged, changed = rf.merge_words(w, "هذا كلام", [False] * 6, no_speller())
    assert merged == w and changed == 0


def test_refine_hears_the_stretch_of_audio_it_corrects() -> None:
    t = transcript(sentence("ا ب ج", 2.0, 1.0))
    seen: list[int] = []

    def hear(stretches: list[Any]) -> list[str]:
        seen.extend(len(a) for a in stretches)
        return ["ا ب ج"] * len(stretches)

    rf.refine(t, list(range(10 * SAMPLE_RATE)), hear, None, "cohere")
    assert seen == [3 * SAMPLE_RATE + SAMPLE_RATE // 4]


# ------------------------------------------------- what its words do not cover (issue #1756)


def test_a_sentence_its_words_do_not_cover_is_left_out() -> None:
    ss = [sentence("ا ب", 0), sentence("ج د", 1), sentence("ه و", 2), sentence("ز ح", 3)]
    ss[1].words = ss[1].words[1:]  # type: ignore[index]  # «ج» has no slot
    assert rf.chunks(ss) == [[0], [2, 3]]
    t = transcript(*ss)
    stats = rf.refine(t, silence(), lambda xs: ["ا ب", "ه و ز ط"][: len(xs)], None, "c")
    assert [s.text for s in t.sentences] == ["ا ب", "ج د", "ه و", "ز ط"] and stats.stretches == 2


def test_no_stretch_hears_a_sentence_left_out() -> None:
    ss = [sentence("ا ب", 0), sentence("ج د", 1), sentence("ه و", 2), sentence("ز ح", 3)]
    ss[1].words = None
    ss[1].end = 2.5  # runs into the next one, which is left out too
    seen: list[tuple[float, float]] = []

    def hear(stretches: list[Any]) -> list[str]:
        seen.extend((a[0] / SAMPLE_RATE, (a[-1] + 1) / SAMPLE_RATE) for a in stretches)
        return [""] * len(stretches)

    rf.refine(transcript(*ss), range(10 * SAMPLE_RATE), hear, None, "c")
    # no quarter second more before the one left out
    assert seen == [(0.0, 1.0), (3.0, 4.25)]


def test_punctuation_alone_left_out_takes_no_audio_from_the_others() -> None:
    ss = [sentence("ا ب", 0), Sentence(1.0, 1.1, "؟", -0.1, 0.0, [Word(1.0, 1.1, "؟", 0.9)])]
    seen: list[int] = []

    def hear(stretches: list[Any]) -> list[str]:
        seen.extend(len(a) for a in stretches)
        return [""] * len(stretches)

    rf.refine(transcript(*ss), silence(), hear, None, "c")
    assert seen == [SAMPLE_RATE + SAMPLE_RATE // 4]


def test_a_verse_after_a_worded_full_stop_in_its_stretch_keeps_every_word_locked() -> None:
    dot = Sentence(1.0, 1.2, ".", -0.1, 0.0, [Word(1.0, 1.2, ".", 0.9)])
    verse = "والسماء ذات البروج واليوم الموعود"
    t = transcript(sentence("قال الشيخ", 0), dot, sentence(verse, 1.5), sentence("ثم سكت", 5))
    assert rf.chunks(t.sentences) == [[0, 2, 3]]
    stats = rf.refine(
        t, silence(), lambda _a: ["قال الشيخ والسماء ذات البروج واليوم الموعوج ثم سكن"], None, "c"
    )
    assert [s.text for s in t.sentences] == ["قال الشيخ", ".", verse, "ثم سكن"]
    flags = [[bool(w.flags & QURAN) for w in s.words or []] for s in t.sentences]
    assert flags == [[False] * 2, [False], [True] * 5, [False] * 2]
    assert stats.quran_words == 5 and stats.changed == 1


def test_a_kept_word_stays_in_its_sentence_whatever_its_time() -> None:
    a, b = sentence("ا ب", 0), sentence("ج د", 1)
    a.words = [Word(0.0, 1.2, "ا", 0.9), Word(1.2, 1.4, "ب", 0.9)]  # past the next one's start
    t = transcript(a, b)
    rf.refine(t, silence(), lambda _a: ["ا ب ج ط"], None, "c")
    assert [s.text for s in t.sentences] == ["ا ب", "ج ط"]


def test_fewer_words_at_a_stretch_s_edge_are_no_correction() -> None:
    w = timed("قال الشيخ كلاما طويلا")
    merged, changed = rf.merge_words(w, "قال الشيخ كلام", [False] * 4, no_speller())
    assert merged == w and changed == 0
    merged, _ = rf.merge_words(w, "قال الشيخ كلام طويل", [False] * 4, no_speller())
    assert [x.text for x in merged] == ["قال", "الشيخ", "كلام", "طويل"]


def test_punctuation_beside_a_replaced_word_stays() -> None:
    w = timed('قال " لأي خليفة')
    places: list[tuple[int, int]] = []
    merged, _ = rf.merge_words(w, "قال لأبي خليفة", [False] * 4, no_speller(), None, places)
    assert [x.text for x in merged] == ["قال", '"', "لأبي", "خليفة"]
    assert places == [(0, 0), (1, 1), (2, 2), (3, 3)]


def test_stretch_tail_stops_before_the_next_stretch_starts() -> None:
    """Issue #1765 (item 3): the extra quarter second at a stretch's end must not reach into
    the next stretch and hear its first short word twice, while keeping the full tail when a
    gap follows."""
    s1 = sentence("ا ب", 0.0, step=14.0)  # 0..28.0 (fills a stretch)
    s2 = sentence("ج د", 28.0, step=0.1)  # 28.0..28.2: short first word right at boundary
    s3 = sentence("ه و", 60.0, step=1.0)  # 60.0..62.0: big gap before it
    seen: list[tuple[float, float]] = []

    def hear(stretches: list[Any]) -> list[str]:
        seen.extend((a[0] / SAMPLE_RATE, (a[-1] + 1) / SAMPLE_RATE) for a in stretches)
        return [""] * len(stretches)

    rf.refine(transcript(s1, s2, s3), range(70 * SAMPLE_RATE), hear, None, "c")
    # s1 stops at 28.0 (not 28.25) so it never reaches into s2's short first word
    assert seen[0] == (0.0, 28.0)

    # with s2 long enough to be heard and a 1 s gap before s3, s2 gets its full 0.25 s tail
    s2b = sentence("ج د ه", 28.0, step=0.2)  # 28.0..28.6
    s3b = sentence("و ز", 60.0, step=1.0)
    seen.clear()
    rf.refine(transcript(s1, s2b, s3b), range(70 * SAMPLE_RATE), hear, None, "c")
    assert seen == [(0.0, 28.0), (28.0, 28.85), (60.0, 62.25)]


# ------------------------------------------------------------------ the stage


def test_refine_is_on_by_default_and_can_be_switched_off(
    monkeypatch: pytest.MonkeyPatch,
) -> None:
    monkeypatch.delenv("MAKTABA_STT_REFINE", raising=False)
    monkeypatch.delenv("MAKTABA_STT_REFINE_MODEL", raising=False)
    assert stage.refine_model() == "CohereLabs/cohere-transcribe-arabic-07-2026"
    monkeypatch.setenv("MAKTABA_STT_REFINE_MODEL", "x/y")
    assert stage.refine_model() == "x/y"
    monkeypatch.setenv("MAKTABA_STT_REFINE", "0")
    assert stage.refine_model() is None


def test_a_worker_without_the_model_keeps_whisper(monkeypatch: pytest.MonkeyPatch) -> None:
    from maktaba_pipeline.stt import cohere

    def missing(model: str, share: Any = None, settings: Any = None, **_k: Any) -> Any:
        raise RuntimeError("gated repo")

    monkeypatch.setattr(cohere, "recogniser", missing)
    t = transcript(sentence("قال الشيخ"))
    out = stage._refine(t, silence(), "m")
    assert out == {"model": "m", "source": "skipped", "skipped": "RuntimeError: gated repo"}
    assert t.sentences[0].text == "قال الشيخ"


def test_refine_hears_a_files_stretches_together_in_order() -> None:
    t = transcript(sentence("لا يعيب جل وعلا", 0), sentence("وقيل لأي بك خليفة", 40))
    calls: list[int] = []

    def hear(stretches: list[Any]) -> list[str]:
        calls.append(len(stretches))
        return ["لا يغيب جل وعلا", "وقيل لأبي بكر خليفة"]

    stats = rf.refine(t, silence(), hear, None, "c")
    assert calls == [2] and stats.stretches == 2
    assert [s.text for s in t.sentences] == ["لا يغيب جل وعلا", "وقيل لأبي بكر خليفة"]


def test_a_merge_error_keeps_the_transcript(monkeypatch: pytest.MonkeyPatch) -> None:
    from maktaba_pipeline.stt import cohere

    monkeypatch.setattr(
        cohere, "recogniser", lambda _m, _share=None, _ws=None, **_k: lambda _s: ["x"]
    )
    monkeypatch.setattr(cohere, "dictionary", lambda: None)

    def broken(*_a: Any, **_k: Any) -> Any:
        raise ValueError("bug")

    monkeypatch.setattr(rf, "refine", broken)
    t = transcript(sentence("قال الشيخ"))
    assert stage._refine(t, silence(), "m") == {
        "model": "m",
        "source": "hf",
        "failed": "ValueError: bug",
    }
    assert t.sentences[0].text == "قال الشيخ"


def test_a_missing_dictionary_is_recorded(monkeypatch: pytest.MonkeyPatch) -> None:
    from maktaba_pipeline.stt import cohere

    monkeypatch.setattr(cohere, "recogniser", lambda *_a, **_k: lambda _s: ["قال الشيخ"])
    monkeypatch.setattr(cohere, "dictionary", lambda: None)
    out = stage._refine(transcript(sentence("قال الشيخ")), silence(), "m")
    assert out["dictionary"] == "unavailable" and out["source"] == "hf"


def test_the_camel_data_folder_is_made_before_camel_tools_needs_it(tmp_path: Any) -> None:
    from maktaba_pipeline import model_dirs

    env = {"CAMELTOOLS_DATA": str(tmp_path / "models" / "camel_tools")}
    model_dirs.ensure_camel_data(env)
    assert (tmp_path / "models" / "camel_tools").is_dir()
    model_dirs.ensure_camel_data({})  # unset: CAMeL Tools' own default, nothing made


# ------------------------------------------------------------------ Epic 52, story 52.1


def test_a_replaced_word_keeps_whisper_s_probability_and_is_marked() -> None:
    w = timed("وقيل لأي بك خليفة", prob=0.4)
    alts: list[rf.Alt] = []
    merged, changed = rf.merge_words(w, "وقيل لأبي بكر خليفة", [False] * 4, no_speller(), alts)
    assert changed == 2
    assert [x.flags for x in merged] == [0, HEARD_DIFFERENTLY, HEARD_DIFFERENTLY, 0]
    assert merged[1].prob == 0.4 and merged[2].prob == 0.4
    assert alts == [rf.Alt(1, 2, "لأي بك", "لأبي بكر")]


def test_an_inserted_word_has_no_probability() -> None:
    w = [Word(0.0, 0.5, "قال", 0.9), Word(2.0, 2.5, "خليفة", 0.9)]
    alts: list[rf.Alt] = []
    merged, _ = rf.merge_words(w, "قال رسول خليفة", [False] * 2, no_speller(), alts)
    assert merged[1].flags == INSERTED and merged[1].prob is None
    assert alts == [rf.Alt(1, 1, "", "رسول")]


def test_a_low_agreement_stretch_marks_nothing() -> None:
    s = sentence("ذهب الولد الى المدرسة مبكرا اليوم")
    result = Transcript([s], 3.0, "ar", "m", 0.0)
    rf.refine(result, [0.0] * (SAMPLE_RATE * 4), lambda xs: ["كلام مختلف تماما هنا"] * len(xs),
              None, "m")  # fmt: skip
    assert result.sentences[0].alt is None
    assert all(w.flags == 0 for w in result.sentences[0].words or [])


def test_refine_records_what_each_listener_heard_per_sentence() -> None:
    s = sentence("ذهب الولد الى المدرسه مبكرن")
    result = Transcript([s], 3.0, "ar", "m", 0.0)
    heard = "ذهب الولد الى المدرسة مبكرا"
    rf.refine(result, [0.0] * (SAMPLE_RATE * 4), lambda xs: [heard] * len(xs), None, "m")
    out = result.sentences[0]
    assert out.alt == [{"i": 4, "n": 1, "whisper": "مبكرن", "cohere": "مبكرا"}]
    assert out.words is not None and out.words[4].flags == HEARD_DIFFERENTLY


def test_a_vocabulary_spelling_wins_within_the_same_letters() -> None:
    sp = rf.Speller(["تيميه"], FakeDictionary({}), vocabulary=["ابن تيمية"])
    assert sp.spell("تيميه") == "تيمية"
    assert sp.spell("تيمور") == "تيمور"  # other letters: never respelt


# ------------------------------------------------- where the two barely agree, and where
# Whisper wrote nothing: whom to believe. The audio is 1 where somebody speaks, 0 elsewhere.

WHISPER = "كتاب قديم فوق الطاولة وبجانبه مصباح صغير مكسور"
COHERE = "ذهبنا أمس إلى السوق واشترينا خبزا وجبنا ثم رجعنا إلى البيت مشيا"
OTHER = "سافر المهندس بالقطار نحو المدينة البعيدة ليلا وحده دون حقيبة"
CREDIT = "لفضيلة الدكتور محمد راتب النابلسي"
VERSE = "والسماء ذات البروج واليوم الموعود"


def speech(*spans: tuple[float, float], total: float = 40.0) -> list[float]:
    audio = [0.0] * int(total * SAMPLE_RATE)
    for a, b in spans:
        i, j = int(a * SAMPLE_RATE), int(b * SAMPLE_RATE)
        audio[i:j] = [1.0] * (j - i)
    return audio


def hears_speech() -> Any:
    return lambda audio: [0.9 * audio[i * 512] for i in range(len(audio) // 512)]


class Hearings:
    """A recogniser that gives ``texts`` in the order it is asked."""

    def __init__(self, *texts: str) -> None:
        self.texts, self.secs = list(texts), []  # type: ignore[var-annotated]

    def __call__(self, stretches: list[Any]) -> list[str]:
        self.secs.extend(len(a) / SAMPLE_RATE for a in stretches)
        return [self.texts.pop(0) for _ in stretches]


def disagree(
    *heard: str,
    whisper: str = WHISPER,
    audio: list[float] | None = None,
    listener: Any = None,
    light: Any = None,
) -> tuple[Transcript, rf.RefineStats, Hearings]:
    """A stretch of 8 s that Whisper heard as ``whisper``, and Cohere as ``heard``."""
    n = len(whisper.split())
    t = Transcript([sentence(whisper, 0, 8.0 / n)], 8.25, "ar", "turbo", 1.0)
    hear = Hearings(*heard)
    audio = speech((0, 8.25), total=8.25) if audio is None else audio
    stats = rf.refine(t, audio, hear, None, "c", listener=listener or hears_speech, light=light)
    return t, stats, hear


def halves(text: str) -> tuple[str, str]:
    words = text.split()
    return " ".join(words[: len(words) // 2]), " ".join(words[len(words) // 2 :])


def text_of(t: Transcript) -> str:
    return " ".join(s.text for s in t.sentences)


def test_what_cohere_hears_twice_on_speech_is_believed_over_whisper() -> None:
    t, stats, hear = disagree(COHERE, *halves(COHERE))
    assert text_of(t) == COHERE
    assert stats.preferred == 1 and stats.kept == 0 and stats.as_dict()["preferred"] == 1
    assert len(hear.secs) == 3 and sum(hear.secs[1:]) == pytest.approx(hear.secs[0], abs=0.01)
    words = [w for s in t.sentences for w in s.words or []]
    assert all(w.flags == HEARD_DIFFERENTLY and w.prob == 0.9 for w in words)
    assert (
        t.sentences[0].alt is not None
        and " ".join(a["whisper"] for s in t.sentences for a in s.alt or [] if a["whisper"])
        == WHISPER
    )


@pytest.mark.parametrize(
    ("heard", "again"),
    [
        (COHERE, OTHER),  # another text when cut elsewhere: made up
        (COHERE, WHISPER),  # the second hearing sides with Whisper
        (CREDIT, CREDIT),  # the credit it writes over recitation, each time it is asked
        (CREDIT + " " + COHERE, CREDIT + " " + COHERE),
        (COHERE, COHERE + " " + COHERE),  # all of it in each half: a line it always writes
        ("سكت الرجل طويلا", "سكت الرجل طويلا"),  # three words in 8 s of speech
        ("يا رب " * 11 + "نعم سيدي " * 11,) * 2,  # round in circles
        (COHERE + " " + OTHER + " " + WHISPER + " " + COHERE + " " + OTHER,) * 2,  # 7 a second
        ("ذَهَبَ الوَلَدُ إِلَى السُّوقِ مُبَكِّرًا وَاشتَرَى خُبزًا كَثِيرًا لَهُم وَعَادَ",) * 2,  # as recitation is
        ("5] ذهبنا أمس إلى السوق واشترينا خبزا وجبنا ثم رجعنا",) * 2,  # a verse's number
        ("i keep my breath and let the lamp go down slowly",) * 2,  # a song's English
        (VERSE + " وشاهد ومشهود قتل أصحاب الأخدود",) * 2,  # a verse Whisper misheard
        ("والسماء ذات البروج كلام وشاهد ومشهود قتل كلام آخر",) * 2,  # half of it in short runs
        ("@@@@موسيقى", "@@@@موسيقى"),
        ("", ""),
    ],
)
def test_what_cohere_invents_never_replaces_whisper(heard: str, again: str) -> None:
    t, stats, _ = disagree(heard, *halves(again))
    assert text_of(t) == WHISPER and stats.kept == 1 and stats.preferred == 0
    assert t.sentences[0].alt is None


def test_a_verse_quoted_in_speech_is_believed_and_marked() -> None:
    quote = " ".join(COHERE.split()[:10] + VERSE.split()[:4])
    for t in (disagree(quote, *halves(quote))[0], gap(quote, *halves(quote))[0]):
        words = {w.text: w.flags for s in t.sentences for w in s.words or []}
        assert quote in text_of(t)
        assert all(words[w] & QURAN for w in VERSE.split()[:4]) and not words["السوق"] & QURAN


def test_a_sentence_that_starts_before_its_words_is_held_to_them() -> None:
    text = "انتهى الدرس اليوم"
    late = Sentence(8.1, 31.0, text, -0.1, 0.0, timed(text, 29.0))
    t = Transcript([sentence(WHISPER, 0, 1.0), late], 31.0, "ar", "m", 0.0)
    hear = Hearings(COHERE, text, *halves(COHERE))
    rf.refine(t, speech((0, 9), total=31.0), hear, None, "c", listener=hears_speech)
    assert text_of(t) == f"{COHERE} {text}"
    assert 8.1 < t.sentences[-2].end <= t.sentences[-1].start


def test_a_sentence_of_punctuation_gives_way_to_believed_words() -> None:
    dots = Sentence(8.1, 9.0, "...", -1, 0.0, None)
    t = Transcript([sentence(WHISPER, 0, 1.0), dots], 9.0, "ar", "m", 0.0)
    hear = Hearings(COHERE, *halves(COHERE))
    rf.refine(t, speech((0, 9), total=9.0), hear, None, "c", listener=hears_speech)
    assert text_of(t) == COHERE


def test_a_line_heard_in_one_half_alone_is_not_heard_twice() -> None:
    for both in ((COHERE, ""), ("", COHERE)):
        t, stats, _ = disagree(COHERE, *both)
        assert text_of(t) == WHISPER and stats.preferred == 0


def test_whisper_is_believed_where_nobody_speaks() -> None:
    t, stats, hear = disagree(COHERE, *halves(COHERE), audio=speech((0, 2), total=8.25))
    assert text_of(t) == WHISPER and stats.kept == 1
    assert len(hear.secs) == 1  # not worth a second hearing


def test_whisper_is_believed_on_a_machine_that_cannot_tell_speech() -> None:
    t, stats, hear = disagree(COHERE, *halves(COHERE), listener=lambda: None)
    assert text_of(t) == WHISPER and stats.kept == 1 and len(hear.secs) == 1


def test_a_failing_speech_detector_costs_only_what_it_was_asked_for() -> None:
    def broken(_audio: Any) -> list[float]:
        raise ValueError("bad model")

    t, stats, _ = disagree(COHERE, *halves(COHERE), listener=lambda: broken)
    assert text_of(t) == WHISPER and stats.errors == ["ValueError: bad model"]


def test_whisper_is_believed_beside_recitation_and_where_it_heard_a_verse() -> None:
    near = Sentence(9, 14, VERSE, -0.1, 0.0, timed(VERSE + " " + VERSE, 9, 0.5))
    near.text = VERSE + " " + VERSE
    t = Transcript([sentence(WHISPER, 0, 1.0), near], 14.5, "ar", "m", 0.0)
    hear = Hearings(COHERE, near.text, *halves(COHERE))
    # two stretches: one sentence of no words between them
    t.sentences.insert(1, Sentence(8.2, 8.8, "كلام", -1, 0.0, None))
    stats = rf.refine(t, speech((0, 14.5), total=14.5), hear, None, "c", listener=hears_speech)
    assert t.sentences[0].text == WHISPER and stats.preferred == 0 and len(hear.secs) == 2

    mixed = VERSE + " " + WHISPER + " ثم قام المعلم وكتب على اللوح الكبير"
    t2, stats2, _ = disagree(COHERE, *halves(COHERE), whisper=mixed)
    assert text_of(t2) == mixed and stats2.preferred == 0


def test_a_short_stretch_is_not_heard_twice() -> None:
    t = transcript(sentence("كتاب قديم فوق الطاولة", 0))  # 2 s
    hear = Hearings("ذهبنا أمس إلى السوق")
    rf.refine(t, speech((0, 2.25), total=2.25), hear, None, "c", listener=hears_speech)
    assert t.sentences[0].text == "كتاب قديم فوق الطاولة" and len(hear.secs) == 1


def test_a_third_recogniser_votes() -> None:
    sound = rf.Sound(0.0, 8.0, 8.0)
    assert rf.choose(WHISPER, COHERE, [COHERE], sound)
    assert rf.choose(WHISPER, COHERE, [COHERE, COHERE], sound)
    assert not rf.choose(WHISPER, COHERE, [COHERE, WHISPER], sound)  # a tie keeps Whisper's
    assert rf.choose(WHISPER, COHERE, [OTHER, COHERE, COHERE], sound)
    # half of Cohere's words, but nearer to Whisper's
    first, last = halves(COHERE)
    assert not rf.choose(f"{first} {last} كلام", COHERE, [f"{first} شيء {last} كلام"], sound)
    assert not rf.choose(WHISPER, COHERE, [], sound)


class Light:
    """A third listener that hears ``text`` in every stretch, or fails."""

    def __init__(self, text: str | Exception) -> None:
        self.text, self.asked = text, []  # type: ignore[var-annotated]

    def __call__(self, stretches: Any) -> list[list[Word]]:
        self.asked.append(list(stretches))
        if isinstance(self.text, Exception):
            raise self.text
        return [timed(self.text, a, 0.1) for a, _ in stretches]


def shape(t: Transcript) -> list[Any]:
    return [(s.start, s.end, s.text, s.words, s.alt, s.avg_logprob) for s in t.sentences]


UNSURE = (COHERE, *halves(OTHER))  # Cohere does not hear the same again


def test_a_third_listener_confirms_what_cohere_did_not_repeat() -> None:
    # it hears most of Cohere's words: Cohere's text is taken, not its own
    light = Light(COHERE.replace("خبزا", "عنبا"))
    t, stats, _ = disagree(*UNSURE, light=light)
    assert text_of(t) == COHERE and (stats.preferred, stats.kept) == (1, 0)
    assert light.asked == [[(0.0, 8.25)]]
    assert stats.as_dict()["third_asked"] == stats.as_dict()["third_confirmed"] == 1
    # as sure as those two were of each other
    assert math.exp(t.sentences[0].avg_logprob) == pytest.approx(12 / 13, abs=0.01)

    light = Light(COHERE)
    t, stats, _ = gap(*UNSURE, *(["كلام غيره تماما هنا"] * 9), light=light)
    assert " ".join(s.text for s in t.sentences[1:-1]) == COHERE and stats.gaps == 1
    assert len(light.asked) == 1 and light.asked[0][0][0] == pytest.approx(5.8, abs=0.1)


def test_a_third_listener_is_not_asked_what_is_settled() -> None:
    light = Light(OTHER)
    # Cohere heard it twice: its vote cannot take that away
    t, stats, _ = disagree(COHERE, *halves(COHERE), light=light)
    assert text_of(t) == COHERE and "third_asked" not in stats.as_dict()
    # the two agree on the stretch; nobody speaks; a credit
    disagree(WHISPER, light=light)
    disagree(COHERE, audio=speech((0, 2), total=8.25), light=light)
    disagree(CREDIT, light=light)
    gap(COHERE, *halves(COHERE), light=light)
    assert light.asked == []


@pytest.mark.parametrize(
    ("heard", "third"),
    [
        (COHERE, OTHER),  # it agrees with neither: its text alone is not taken
        (COHERE, WHISPER),
        (COHERE, ""),
        # three words the same, of a short text: chance, or a verse both misheard
        ("حكايات الكتاب المبين ذلك", "آيات الكتاب المبين ذلك"),
        # a verse in what either heard: it is Whisper's to write
        (" ".join(COHERE.split()[:10]) + " " + VERSE,) * 2,
        (COHERE, " ".join(COHERE.split()[:10]) + " " + VERSE),
    ],
)
def test_a_third_listener_lets_nothing_else_in(heard: str, third: str) -> None:
    t, stats, _ = disagree(heard, *halves(OTHER), light=Light(third))
    assert text_of(t) == WHISPER and stats.preferred == 0 and stats.third_confirmed == 0
    t, stats, _ = gap(heard, *halves(OTHER), *(["كلام غيره تماما هنا"] * 9), light=Light(third))
    assert len(t.sentences) == 2 and stats.gaps == 0


def test_a_third_listener_on_recitation_confirms_nothing() -> None:
    sound = rf.Sound(0.0, 8.0, 8.0)
    assert rf._confirms(WHISPER, COHERE, COHERE, sound)
    assert not rf._confirms(WHISPER, COHERE, COHERE, dataclasses.replace(sound, recited=True))
    assert not rf._confirms("", f"{CREDIT} {COHERE}", f"{CREDIT} {COHERE}", sound)
    assert not rf._confirms("", COHERE, COHERE, rf.Sound(0.0, 40.0, 8.0))  # mostly no speech
    # a verse in either text alone: Cohere's, or its own
    plain = " ".join(COHERE.split()[:10])
    assert rf._confirms("", plain, plain, sound)
    assert not rf._confirms("", f"{plain} {VERSE}", plain, sound)
    assert not rf._confirms("", plain, f"{plain} {VERSE}", sound)
    quoted = f"{COHERE} {' '.join(VERSE.split()[:4])}"  # a small part of what is said
    assert not rf._confirms("", quoted, COHERE, sound)
    assert not rf._confirms("", COHERE, quoted, sound)
    # a verse both misheard: no four words of it in a row are right
    wrong = "والسماء ذات القصور واليوم الموعود وشاهد ومنشور قتل أصحاب الأنهار النار ذات"
    assert not any(verse_runs([rf._key(w) for w in wrong.split()]))
    assert not rf._confirms("", wrong, wrong, sound)
    # a short text needs as many words the same as a long one
    short = rf.Sound(0.0, 4.0, 4.0)
    assert not rf._confirms("", "ذهبنا أمس إلى السوق", "ذهبنا أمس إلى المطار", short)
    assert rf._confirms("", "ذهبنا أمس إلى السوق", "ذهبنا أمس إلى السوق معا", short)


def test_believed_words_are_placed_by_what_both_heard_and_where_somebody_speaks() -> None:
    # Whisper drew one word over 5 s and heard only the end right
    w = [
        Word(0.0, 5.0, "ترجمة", 0.9),
        *timed("رجعنا إلى البيت مشيا", 10.0, 0.5),
    ]
    sound = rf.Sound(0.0, 12.0, 6.0, runs=((2.0, 6.0), (10.0, 12.0)))
    words, alts = rf._instead(
        w, "خرجنا نشتري خبزا وجبنا ثم رجعنا إلى البيت مشيا", sound, no_speller()
    )
    assert [x.text for x in words[5:]] == ["رجعنا", "إلى", "البيت", "مشيا"]
    assert [x.start for x in words[5:]] == [10.0, 10.5, 11.0, 11.5]
    assert words[0].start == 2.0 and words[4].end == 6.0  # not over the silence before 2 s
    assert [x.flags for x in words] == [HEARD_DIFFERENTLY] * 5 + [0] * 4
    # said word by word: the review offers what a word's mark says as its correction
    assert [(x.i, x.n, x.cohere) for x in alts] == [
        (i, 1, w) for i, w in enumerate(["خرجنا", "نشتري", "خبزا", "وجبنا", "ثم"])
    ]
    assert "".join(x.whisper for x in alts) == "ترجمة"


def test_a_word_is_never_drawn_over_a_pause() -> None:
    words = rf._spread(0, 30, ["كلمة"] * 21, speech=((4.0, 9.0), (20.0, 25.5)))
    assert len(words) == 21 and max(w.end - w.start for w in words) < 1
    assert words[0].start == 4.0 and words[-1].end == 25.5
    assert all(w.end <= 9.0 or w.start >= 20.0 for w in words)
    # too little speech to hold them: the whole of it
    few = rf._spread(0, 4, ["كلمة"] * 8, speech=((0.0, 0.1),))
    assert few[-1].end == 4.0


@pytest.mark.parametrize("early", [True, False])
def test_what_both_heard_with_no_time_for_the_words_beside_it_places_nothing(early: bool) -> None:
    same = timed("خبزا وجبنا", 0.0 if early else 7.2, 0.4)
    other = [Word(3.0, 3.5, "كلام", 0.9)]
    w = [*same, *other] if early else [*other, *same]
    more = "ذهبنا أمس إلى السوق الكبير ومعنا أخي الصغير."
    text = f"{more} خبزا وجبنا" if early else f"خبزا وجبنا {more}"
    sound = rf.Sound(0.0, 8.0, 8.0, runs=((0.0, 8.0),))
    words, _ = rf._instead(w, text, sound, no_speller())
    assert [x.start for x in words] == [pytest.approx(0.8 * i) for i in range(10)]


def test_a_word_drawn_over_a_silence_places_nothing() -> None:
    w = [Word(1.0, 1.5, "نشتري", 0.9), Word(1.5, 7.5, "خبزا", 0.9), *timed("كلام آخر", 7.5, 0.2)]
    sound = rf.Sound(0.0, 10.0, 10.0, runs=((0.0, 10.0),))
    words, _ = rf._instead(w, "خرجنا نشتري خبزا من البيت", sound, no_speller())
    assert [x.start for x in words] == [0.0, 2.0, 4.0, 6.0, 8.0]


def test_one_word_both_heard_places_nothing() -> None:
    w = [Word(0.0, 0.5, "البيت", 0.9), *timed("كلام آخر لا يشبهه", 1.0, 0.5)]
    sound = rf.Sound(0.0, 8.0, 8.0, runs=((0.0, 8.0),))
    words, _ = rf._instead(w, "خرجنا نشتري خبزا من البيت", sound, no_speller())
    assert [x.start for x in words] == [0.0, 1.6, 3.2, 4.8, 6.4]


def test_believed_words_become_sentences_that_fit_a_subtitle() -> None:
    long = " ".join(f"كلمة{c}" for c in "ابتثجحخدذرزسشصضطظعغفقكلمنهوي")
    sound = rf.Sound(0.0, 28.0, 28.0)
    words = rf._spread(0.0, 28.0, long.split())
    out = rf._as_sentences(words, rf._alts(0, long.split(), ["واحد"]), 0.6, sound)
    assert max(s.end - s.start for s in out) <= 8.0 and " ".join(s.text for s in out) == long
    assert "".join(a["whisper"] for s in out for a in s.alt or []) == "واحد"
    for s in out:
        for a in s.alt or []:
            its = (s.words or [])[a["i"] : a["i"] + a["n"]]
            assert [w.text for w in its] == a["cohere"].split()
    two = rf._as_sentences(rf._spread(0.0, 4.0, ["انتهى.", "وبعد"]), [], 0.6, sound)
    assert [s.text for s in two] == ["انتهى.", "وبعد"]


def gap(
    *heard: str,
    between: tuple[str, str] = ("بدأ الدرس الأول", "انتهى الدرس اليوم"),
    said: tuple[float, float] = (6.0, 14.0),
    light: Any = None,
) -> tuple[Transcript, rf.RefineStats, Hearings]:
    """Whisper wrote at 0-1.5 s and from 32 s, and nothing between; somebody speaks in ``said``."""
    t = Transcript([sentence(between[0], 0), sentence(between[1], 32)], 34.5, "ar", "m", 0.0)
    hear = Hearings(*between, *heard)
    audio = speech((0, 1.5), said, (32, 33.5), total=34.5)
    return t, rf.refine(t, audio, hear, None, "c", listener=hears_speech, light=light), hear


def test_a_third_listener_does_not_outvote_a_second_hearing_for_whisper() -> None:
    for again in (halves(WHISPER), (COHERE, COHERE), (COHERE, "")):  # Whisper's; no hearing
        light = Light(COHERE)
        t, stats, _ = disagree(COHERE, *again, light=light)
        assert text_of(t) == WHISPER and stats.kept == 1 and light.asked == []


def test_the_stage_gives_the_second_listen_its_witness(monkeypatch: pytest.MonkeyPatch) -> None:
    from maktaba_pipeline.stt import cohere, tinyasr

    def heard(light: Any) -> tuple[str, dict[str, Any]]:
        hear = Hearings(*UNSURE)
        monkeypatch.setattr(cohere, "recogniser", lambda *_a, **_k: hear)
        monkeypatch.setattr(cohere, "dictionary", lambda: None)
        monkeypatch.setattr(rf.refine, "__defaults__", ((), hears_speech, None))
        n = len(WHISPER.split())
        t = Transcript([sentence(WHISPER, 0, 8.0 / n)], 8.25, "ar", "turbo", 1.0)
        out = stage._refine(t, speech((0, 8.25), total=8.25), "m", light=light)
        return text_of(t), out

    text, out = heard(Light(COHERE))
    assert text == COHERE and out["third_confirmed"] == 1
    assert out["third_model"] == tinyasr.MODEL
    text, out = heard(None)
    assert text == WHISPER and not any(k.startswith("third") for k in out)


@pytest.mark.parametrize("make", [disagree, gap])
def test_without_a_third_listener_that_works_nothing_changes(make: Any) -> None:
    texts = [*UNSURE, *(["كلام غيره تماما هنا"] * 9)]
    without, before, _ = make(*texts)
    light = Light(RuntimeError("it ended"))
    failed, after, _ = make(*texts, light=light)
    assert shape(failed) == shape(without) and len(light.asked) == 1  # not asked again
    assert after.as_dict() == {**before.as_dict(), "third_failed": "RuntimeError: it ended"}
    short, stats, _ = make(*texts, light=lambda _stretches: [])  # fewer answers than stretches
    assert shape(short) == shape(without) and "ValueError" in stats.third_failed


def test_speech_whisper_wrote_nothing_for_is_put_in() -> None:
    t, stats, _ = gap(COHERE, *halves(COHERE))
    n = len(COHERE.split())
    assert [t.sentences[0].text, t.sentences[-1].text] == ["بدأ الدرس الأول", "انتهى الدرس اليوم"]
    middle = t.sentences[1:-1]
    assert " ".join(s.text for s in middle) == COHERE
    assert (stats.gaps, stats.gap_words) == (1, n) and stats.as_dict()["gap_words"] == n
    words = [w for s in middle for w in s.words or []]
    assert all(w.flags == INSERTED and w.prob is None for w in words)
    assert words[0].start >= 5.7 and words[-1].end <= 14.3  # where somebody speaks
    ends = [(s.start, s.end) for s in t.sentences]
    assert all(a[1] <= b[0] for a, b in zip(ends, ends[1:], strict=False))
    assert middle[0].alt == [
        {"i": i, "n": 1, "whisper": "", "cohere": w} for i, w in enumerate(middle[0].text.split())
    ]


@pytest.mark.parametrize(
    ("heard", "again"),
    [
        (COHERE, OTHER),
        (CREDIT, CREDIT),
        ("@@@@ضوضاء", "@@@@ضوضاء"),
        (COHERE, ""),
        # a verse is Whisper's to write, whatever is said after it
        (VERSE + " وشاهد ومشهود ثم رجعنا إلى البيت مشيا مع أخي الصغير",) * 2,
        (VERSE + " وشاهد ومشهود قتل أصحاب الأخدود", VERSE + " وشاهد ومشهود قتل أصحاب الأخدود"),
    ],
)
def test_nothing_is_invented_in_a_pause_of_whisper_s(heard: str, again: str) -> None:
    t, stats, _ = gap(heard, *halves(again), *(["كلام غيره تماما هنا"] * 9))
    assert len(t.sentences) == 2 and stats.gaps == 0 and "gaps" not in stats.as_dict()


def test_what_whisper_wrote_at_the_wrong_time_is_not_written_twice() -> None:
    # 22 words said evenly over 12 s; Whisper has them all, the first 20 within 5 s
    said = (COHERE + " " + OTHER).split()[:22]
    w = [*timed(" ".join(said[:20]), 0, 0.25), *timed(" ".join(said[20:]), 11, 0.5)]
    t = Transcript([Sentence(0, 12, " ".join(said), -0.1, 0.0, w)], 12.0, "ar", "m", 0.0)
    pause = " ".join(said[9:20])
    hear = Hearings(" ".join(said), pause, *halves(pause), "", "")
    stats = rf.refine(
        t,
        speech((0, 12), total=12.0),
        hear,
        None,
        "c",
        listener=lambda: lambda a: [0.9] * (len(a) // 512),
    )
    assert len(hear.secs) >= 4 and text_of(t) == " ".join(said) and stats.gaps == 0


def test_only_what_is_new_beside_the_words_around_a_pause_is_put_in() -> None:
    whole = f"الدرس الأول {COHERE} انتهى الدرس"
    t, stats, _ = gap(whole, *halves(whole))
    assert text_of(t) == f"بدأ الدرس الأول {COHERE} انتهى الدرس اليوم"
    assert stats.gap_words == len(COHERE.split())
    assert rf._overlap(["كلام", "ثم"], ["ثم", "قال"]) == 1
    assert rf._overlap(["ثم", "كلام"], ["ثم", "قال"]) == 0
    assert rf._overlap(["ثم", "خرج"], (OTHER + " ثم خرج").split()) == 0  # said again, later
    assert rf._overlap(["قال", "ثم", "خرج", "من", "البيت", "مسرعا"], ["ثم", "خرج", "وعاد"]) == 0


def test_a_set_phrase_said_again_takes_no_new_words_with_it() -> None:
    written = ["قال", "ذلك", "رسول", "الله", "صلى", "الله", "عليه", "وسلم"]
    assert (
        rf._overlap(
            written, ["ثم", "إن", "النبي", "صلى", "الله", "عليه", "وسلم", "خرج", "مع", "أصحابه"]
        )
        == 0
    )
    assert (
        rf._overlap(written, ["وكان", "الصحابة", "عند", "النبي", "صلى", "الله", "عليه", "وسلم"])
        == 0
    )


def test_words_written_early_on_both_sides_of_a_pause_are_not_written_twice() -> None:
    said = (COHERE + " " + OTHER).split()
    # three words written before the pause are said after it
    assert rf._overlap(said[:18], said[7:15]) == 8
    assert rf._overlap(said[:18], said[7:9]) == 0  # two words, nine before the end


def test_a_stretch_is_cut_where_both_halves_have_speech() -> None:
    listen = rf._Listener(speech((0, 10.8), total=22.0), hears_speech())
    sound = listen(0, 22 * SAMPLE_RATE)
    assert 2.7 <= sound.cut <= 8.2
    assert 5.4 < rf._Listener(speech((0, 22), total=22.0), hears_speech())(0, 352000).cut < 16.6
    assert rf._Listener(speech(total=8.0), hears_speech())(0, 128000).cut == pytest.approx(4, abs=1)


def test_words_both_heard_at_the_very_end_place_the_others() -> None:
    w = [Word(1.0, 1.5, "كلام", 0.9), *timed("خبزا وجبنا", 6.107, 1.0)]
    sound = rf.Sound(0.0, int(8.107 * SAMPLE_RATE) / SAMPLE_RATE, 8.0, runs=((0.0, 8.107),))
    words, _ = rf._instead(w, "ذهبنا أمس واشترينا خبزا وجبنا", sound, no_speller())
    assert words[3].start == 6.107


def test_faint_speech_put_in_is_still_reviewed() -> None:
    sound = rf.Sound(0.0, 10.0, 3.2)
    (s,) = rf._as_sentences(rf._spread(0, 6, COHERE.split()[:8]), [], 0.6, sound)
    assert s.no_speech_prob <= 0.6  # above it the review skips the sentence


def test_speech_after_recitation_in_one_long_pause_is_put_in() -> None:
    verse = VERSE + " وشاهد ومشهود"
    t = Transcript([sentence(verse, 0)], 70.0, "ar", "m", 0.0)
    audio = speech((0, 4), (8, 14), (50, 58), total=70.0)
    hear = Hearings(verse, COHERE, *halves(COHERE))
    stats = rf.refine(t, audio, hear, None, "c", listener=hears_speech)
    assert stats.gaps == 1 and text_of(t) == f"{verse} {COHERE}" and hear.texts == []
    assert t.sentences[1].start > 49


def test_a_sentence_of_punctuation_hides_no_speech_and_none_overlap() -> None:
    first = sentence("بدأ الدرس الأول", 0)
    first.end = 9.0  # later than its last word
    dots = Sentence(2, 29, "...", -1, 0.0, None)
    t = Transcript([first, dots, sentence("انتهى الدرس اليوم", 32)], 34.5, "ar", "m", 0.0)
    hear = Hearings("بدأ الدرس الأول", "انتهى الدرس اليوم", COHERE, *halves(COHERE))
    audio = speech((0, 1.5), (6, 14), (32, 33.5), total=34.5)
    rf.refine(t, audio, hear, None, "c", listener=hears_speech)
    assert text_of(t) == f"بدأ الدرس الأول {COHERE} انتهى الدرس اليوم"
    ends = [(s.start, s.end) for s in t.sentences]
    assert all(a[1] <= b[0] for a, b in zip(ends, ends[1:], strict=False))


def test_silence_and_short_pauses_are_not_listened_to() -> None:
    _, stats, hear = gap(said=(6.0, 6.0))
    assert len(hear.secs) == 2 and stats.gaps == 0
    _, _, hear = gap(said=(6.0, 8.0))
    assert len(hear.secs) == 2


def test_a_pause_in_recitation_is_not_listened_to() -> None:
    _, stats, hear = gap(COHERE, *halves(COHERE), between=(VERSE, "وشاهد ومشهود قتل أصحاب"))
    assert len(hear.secs) == 2 and stats.gaps == 0


def test_a_long_pause_cohere_loses_its_way_in_is_heard_in_pieces() -> None:
    t = Transcript([sentence("بدأ الدرس الأول", 0)], 26.0, "ar", "m", 0.0)
    audio = speech((0, 2), (5, 12), (15, 22), total=26.0)
    hear = Hearings("بدأ الدرس الأول", "@@@@ضوضاء", COHERE, OTHER, *halves(COHERE), "", "")
    stats = rf.refine(t, audio, hear, None, "c", listener=hears_speech)
    assert hear.secs[1] > 15 and max(hear.secs[2:4]) < 8
    assert stats.gaps == 1 and text_of(t) == "بدأ الدرس الأول " + COHERE


def test_words_put_in_inside_a_sentence_keep_its_marks_in_place() -> None:
    first, last = timed("قال المعلم", 0, 0.5), timed("ثم خرج مسرعن", 18, 0.5)
    s = Sentence(0, 19.5, "قال المعلم ثم خرج مسرعن", -0.1, 0.0, [*first, *last])
    t = Transcript([s], 20.0, "ar", "m", 0.0)
    audio = speech((0, 1), (6, 14), (18, 19.5), total=20.0)
    hear = Hearings("قال المعلم ثم خرج مسرعا", COHERE, *halves(COHERE))
    rf.refine(t, audio, hear, None, "c", listener=hears_speech)
    assert [x.text for x in t.sentences] == [f"قال المعلم {COHERE} ثم خرج مسرعا"]
    n = len(COHERE.split())
    assert t.sentences[0].alt == [
        *({"i": 2 + i, "n": 1, "whisper": "", "cohere": w} for i, w in enumerate(COHERE.split())),
        {"i": n + 4, "n": 1, "whisper": "مسرعن", "cohere": "مسرعا"},
    ]


def test_a_sentence_whose_words_are_not_all_there_has_no_pause_inside() -> None:
    whole = "قال المعلم كلاما طويلا ثم خرج"
    s = Sentence(0, 19, whole, -0.1, 0.0, [*timed("قال المعلم", 0, 0.5), *timed("خرج", 18.5, 0.5)])
    t = Transcript([s], 20.0, "ar", "m", 0.0)
    hear = Hearings()
    rf.refine(t, speech((0, 20), total=20.0), hear, None, "c", listener=hears_speech)
    assert t.sentences[0].text == whole and hear.secs == []


def test_cohere_s_notes_on_noises_are_no_words() -> None:
    t = transcript(sentence("قال الشيخ خليفة"))
    rf.refine(t, silence(), lambda _a: ["قال الشيخ @@@@موسيقى خليفة"], None, "c")
    assert t.sentences[0].text == "قال الشيخ خليفة"
    assert rf.heard_words("####قال غير_واضح... الشيخ كااااااا ♪♪") == "قال الشيخ"
    assert rf.heard_words("دفع 1000000 دينار") == "دفع 1000000 دينار"  # digits are no held letter
