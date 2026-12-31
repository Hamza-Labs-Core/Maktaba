"""From sentences to flags, without a database (Epic 52, story 52.6), and the library's
names they read (the gazetteer's sources, on a fake database)."""

from __future__ import annotations

import asyncio
from uuid import UUID, uuid4

from maktaba_pipeline.language_packs.en import EnglishPack
from maktaba_pipeline.language_packs.fallback import FallbackPack
from maktaba_pipeline.stt import refine
from maktaba_pipeline.stt.settings import INSERTED, Word
from maktaba_pipeline.word_review import signals
from maktaba_pipeline.word_review.gazetteer import load_names
from maktaba_pipeline.word_review.settings import WordReviewConfig, effective

from ..language_packs.fixtures import DICTS

EN = EnglishPack(DICTS / "en")


def _inp(sentences: list[signals.SentenceIn], **kw: object) -> signals.Inputs:
    return signals.Inputs(
        sentences=sentences,
        language="en",
        settings=effective(WordReviewConfig(), kw.pop("library", None)),
        pack_for=lambda script, lang: EN if script == "Latn" else FallbackPack("und"),
        audio_sec=float(kw.pop("audio", 3600.0)),  # type: ignore[arg-type]
    )


def test_adjacent_suspect_words_merge_into_one_span() -> None:
    s = signals.SentenceIn(0, 0.0, 3.0, "the sky zxq qwv is blue")
    flags = signals.check(_inp([s]))
    assert len(flags) == 1
    f = flags[0]
    assert f.original == "zxq qwv" and f.word_count == 2 and f.char_start == 8


def test_spans_stop_at_four_words() -> None:
    s = signals.SentenceIn(0, 0.0, 3.0, "zxa zxb zxc zxd zxe the sky")
    flags = signals.check(_inp([s]))
    assert [f.word_count for f in flags] == [4, 1]


def test_a_capitalised_word_mid_sentence_alone_is_not_flagged() -> None:
    s = signals.SentenceIn(0, 0.0, 3.0, "the sky Ahmadou is blue")
    assert signals.check(_inp([s])) == []


def test_low_sensitivity_flags_less() -> None:
    s = signals.SentenceIn(0, 0.0, 1.0, "the zxq")  # text only: one dictionary signal
    assert len(signals.check(_inp([s]))) == 1
    assert signals.check(_inp([s], library={"sensitivity": "low"})) == []


def test_whisper_s_confidence_without_a_curve_counts_under_the_raw_floor() -> None:
    words = [Word(0.0, 0.5, "the", 0.9), Word(0.5, 1.0, "sky", 0.28)]
    s = signals.SentenceIn(0, 0.0, 1.0, "the sky", words)
    (f,) = signals.check(_inp([s]))
    assert f.reasons == ["low_confidence"] and f.original == "sky"
    s = signals.SentenceIn(0, 0.0, 1.0, "the sky", [words[0], words[1]._replace(prob=0.35)])
    assert signals.check(_inp([s])) == []


def test_a_hallucinated_sentence_over_silence_is_one_transcript_flag() -> None:
    sentences = [
        signals.SentenceIn(
            i,
            i * 2.0,
            i * 2.0 + 1,
            "zxq the",
            [
                Word(i * 2.0, i * 2.0 + 0.5, "zxq", 0.1),
                Word(i * 2.0 + 0.5, i * 2.0 + 1, "the", 0.9),
            ],
            no_speech=0.9,
        )  # fmt: skip
        for i in range(3)
    ]
    flags = signals.check(_inp(sentences))
    assert [f.kind for f in flags] == ["transcript"]
    assert flags[0].scores["hallucinated_sentences"] == 3


def test_the_same_input_gives_the_same_flags() -> None:
    s = signals.SentenceIn(0, 0.0, 3.0, "teh sky zxq is blue")
    a, b = signals.check(_inp([s])), signals.check(_inp([s]))
    assert a == b and a


# --- the names the signals read (gazetteer.load_names, Epic 62 story 62.07) ----------------
#: the texts load_names ran before each became a fixed text of its own (a first-party
#: plugin registers each): the same texts, so the same rows
NAME_SOURCES = (
    "SELECT name FROM libraries WHERE id = $1",
    "SELECT COALESCE(name_override, name) AS name FROM series WHERE library_id = $1",
    "SELECT DISTINCT s.name FROM speakers s JOIN videos v ON v.id = s.video_id"
    " WHERE v.library_id = $1",
    "SELECT title AS name FROM youtube_channels WHERE library_id = $1",
    "SELECT title AS name FROM videos WHERE id = $1",
)


class _NamesDb:
    """Answers each source's rows by its text; ``missing`` texts raise, as a table a test
    database lacks does."""

    def __init__(self, rows: dict[str, list[dict[str, object]]], missing: set[str]) -> None:
        self.rows, self.missing = rows, missing
        self.calls: list[tuple[str, tuple[object, ...]]] = []

    async def fetch(self, sql: str, *args: object) -> list[dict[str, object]]:
        self.calls.append((sql, args))
        if sql in self.missing:
            raise RuntimeError("no such table")
        return self.rows.get(sql, [])


def test_load_names_runs_each_fixed_text_with_its_id_and_skips_a_missing_source() -> None:
    lib, vid = uuid4(), uuid4()
    db = _NamesDb(
        {
            NAME_SOURCES[0]: [{"name": "دروس الشيخ"}],
            NAME_SOURCES[1]: [{"name": "Tafsir"}, {"name": None}],
            NAME_SOURCES[2]: [{"name": "Ibn Uthaymeen"}],
            NAME_SOURCES[4]: [{"name": "Lesson 1"}],
        },
        missing={NAME_SOURCES[3]},
    )
    names = asyncio.run(load_names(db, str(lib), vid))
    assert [sql for sql, _ in db.calls] == list(NAME_SOURCES)
    # one argument each: the library for the first four, the video for the last
    assert [len(a) for _, a in db.calls] == [1] * 5
    assert [UUID(str(a[0])) for _, a in db.calls] == [lib] * 4 + [vid]
    # an empty name is skipped, and the missing channels table is no failure
    assert names == ["دروس الشيخ", "Tafsir", "Ibn Uthaymeen", "Lesson 1"]


def test_a_long_run_heard_anew_offers_its_own_words_once_and_is_looked_at_when_faint() -> None:
    new = ["the", "zxa", "zxb", "sky", "zxc", "blue", "zxd", "is"]
    sound = refine.Sound(0.0, 8.0, 2.6)  # a third of it speech
    (s,) = refine._as_sentences(
        refine._spread(0.0, 8.0, new, flags=INSERTED), refine._alts(0, new), 0.6, sound
    )
    inp = _inp([signals.SentenceIn(0, s.start, s.end, s.text, s.words, s.alt, s.no_speech_prob)])
    flags = [f for f in signals.check(inp) if f.word_count]
    assert flags
    for f in flags:
        assert all(len(c["text"].split()) <= f.word_count for c in f.candidates)
