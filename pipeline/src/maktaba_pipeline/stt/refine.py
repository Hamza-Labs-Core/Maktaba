"""A second listener for the words: Whisper's transcript, corrected by Cohere's.

On lectures Cohere Transcribe Arabic hears the words better than Whisper turbo (a blind
listening test of 20 spots where they disagreed: Cohere right 17 times, turbo 0, the
other 3 Cohere's word misspelt), but it spells loosely (no hamza, «ه» for «ة») and
invents text over Quran recitation. So each stretch of the transcript (up to
:data:`CHUNK_SEC`, whole sentences) is heard again by Cohere and the two are aligned
word by word on folded spelling:

- where they agree, Whisper's word stays (its spelling and its timing);
- where they disagree, Cohere's words replace Whisper's, respelt the way Whisper spells
  the same word elsewhere in the file or, failing that, the way the Arabic dictionary
  (CAMeL Tools' MSA analyser) spells it; they share the replaced words' time;
- where Cohere heard nothing (or, at a stretch's edges, fewer words), Whisper's words stay:
  Cohere drops words at the edges, so a gap in its text is no evidence that nothing was said;
- words Whisper heard as a run of the Quran (:func:`~maktaba_pipeline.classify.quran.verse_runs`)
  are never replaced;
- where the two barely agree over a whole stretch (below :data:`MIN_AGREEMENT`) one of them
  went astray, and :func:`choose` says which: on noisy speech it is mostly Whisper, over
  recitation, music and silence Cohere, which invents text there. What tells them apart is
  whether anybody speaks (:mod:`.vad`), whether recitation is around, and whether Cohere hears
  the same again when the stretch is cut elsewhere: what it invents changes with the cut,
  what was said does not. Neither Whisper's confidence nor real words tell: the credits it
  makes up over silence are sure of themselves, and all that is invented is fluent Arabic;
- a sentence without words, or whose words are not all of its text, keeps Whisper's, and no
  stretch runs over it: what is heard is only what is merged;
- where Whisper wrote nothing for :data:`MIN_TWICE_SEC` or more and somebody speaks, Cohere is
  asked too, and what it hears twice is put in, marked :data:`INSERTED`;
- where Cohere's two hearings of such a stretch or pause do not agree, and the second does not
  take Whisper's side, a third listener
  (``light``: TinyASR, story 54.55, while its plugin is on) can confirm the first. It is
  another model, so what Cohere invents it does not hear too. It is a witness only: the words
  are Cohere's, no better or worse than its own where the two agree, and its text alone is
  never taken (where it agrees with neither, four of its words in five were wrong, and it says
  the same twice of French too).

The module is pure Python: the recogniser, the dictionary and what tells speech from silence
are passed in, so the stage owns the models and the tests need none of them.
"""

from __future__ import annotations

import bisect
import difflib
import math
import re
import zlib
from collections import Counter
from collections.abc import Callable, Iterable, Sequence
from dataclasses import dataclass, field, replace
from itertools import accumulate
from typing import Any, Protocol

from ..classify.quran import verse_runs
from ..text.arabic import fold
from .settings import HEARD_DIFFERENTLY, INSERTED, QURAN, SAMPLE_RATE, Sentence, Transcript, Word
from .vad import WINDOW, VadSettings, chunks_from_probs, speech_listener
from .word_data import covers, spoken

__all__ = [
    "Alt",
    "CHUNK_SEC",
    "Light",
    "MIN_AGREEMENT",
    "Dictionary",
    "RefineStats",
    "Speller",
    "choose",
    "chunks",
    "merge_words",
    "refine",
]

#: the longest stretch Cohere hears at once (it decodes 30 s windows; whole sentences)
CHUNK_SEC = 28.0

#: below this word agreement one of the two went astray, and :func:`choose` says which
MIN_AGREEMENT = 0.5

#: two hearings share too little below this to be of the same words (Cohere's two of noisy
#: speech mostly share a half to all)
MIN_REPEAT = 1 / 3

#: the least of a stretch that must be speech for Cohere to be believed against Whisper, or
#: where Whisper wrote nothing: 20 s of an instrument have a fifth at most, and of faint talk
#: from across a room a third and more
MIN_SPEECH = 0.3

#: the shortest stretch heard twice (each half needs a few words), so also the shortest pause
#: of Whisper's that is listened to
MIN_TWICE_SEC = 4.0

#: the longest pieces a pause of Whisper's is heard in, first and (what is left) again
GAP_SEC = (CHUNK_SEC, 8.0)

#: two hearings must share this much to be believed where Whisper wrote nothing: what Cohere
#: invents over recitation, music and noise, and passes for speech, shared under 0.3
MIN_REPEAT_ALONE = 0.4

#: the words a second of speech can hold: fast speech has 4 or 5, and under one is recitation,
#: or a credit made up over it
WORDS_PER_SEC = (1.0, 6.0)

#: text that compresses more than this goes round in circles (Whisper's own measure; a clear
#: half minute of Arabic reaches 2.5, a loop starts above 3)
MAX_COMPRESSION = 3.0

#: with more of its words vowelled than this, Cohere took what it heard for recitation: it
#: leaves speech bare
MAX_VOWELLED = 0.25

#: with more of its words in runs of a verse than this, it is recitation: a verse quoted in a
#: debate was under 0.3 of its stretch
MAX_VERSE = 1 / 3

#: this many words in a row that both heard, none longer than this (s), say where they are in
#: a stretch where Whisper is not believed: one alone can be chance, or drawn over a silence
ANCHOR_WORDS = 2
MAX_WORD_SEC = 1.5

#: faint speech heard twice is still speech: above 0.6 the word review takes a sentence for one
#: made up over silence and passes over its words, the ones that need a look most
MAX_NO_SPEECH = 0.5

#: a third listener confirms Cohere's text only when the two share this many words: fewer can
#: be chance, or a verse both misheard (over recitation it hears what Cohere hears)
MIN_CONFIRMED_WORDS = 4

#: recitation this near (s) makes a stretch one of recitation: then Whisper alone is believed
RECITATION_NEAR_SEC = 30.0

#: a word as heard: :attr:`Sentence.words` (indexes as ``(start, end, text)``)
TimedWord = Word


@dataclass(frozen=True, slots=True)
class Alt:
    """Where the second listen replaced words (Epic 52, story 52.1): ``n`` words from
    index ``i`` of the merged output, what Whisper heard there and what Cohere heard."""

    i: int
    n: int
    whisper: str
    cohere: str


#: what Cohere writes for what is no word: «@@@@موسيقى» (a noise), «غير_واضح» (unclear)
_NO_WORD = re.compile(r"@@|_|♪")
#: one letter held on and on: it does this over a long recited vowel
_HELD = re.compile(r"([^\W\d_])\1{4,}")


#: credits of the recordings it learnt from, which it writes over recitation, the same each
#: time it is asked (folded)
_CREDITS = ("محمد راتب النابلسي", "موسوعه النابلسي", "سبل الوصول وعلامات القبول")
#: the number of a verse: «56] ثم كلا سيعلمون»
_VERSE_NO = re.compile(r"\d\]")
_ARABIC = re.compile("[\u0621-\u064a]")
#: a short vowel, inside a word (speech has them at a word's end at most: «شكرًا»)
_VOWELLED = re.compile("[\u064b-\u0652\u0670]")


def heard_words(text: str) -> str:
    """What Cohere heard, without its notes on noises and held letters."""
    words = (w.replace("#", "") for w in text.split() if not _NO_WORD.search(w))
    return " ".join(w for w in words if w and not _HELD.search(w))


_EDGE = re.compile(r"^([^\w]*)(.*?)([^\w]*)$", re.S)


def _key(token: str) -> str:
    """A token's folded core: what two spellings of one word share."""
    return fold(token).replace(" ", "")


class Dictionary(Protocol):
    def spell(self, word: str) -> str | None:
        """The dictionary's spelling of ``word`` (hamzas, «ة», «ى» restored), or None."""
        ...


class Speller:
    """Spells a word Cohere heard: as the library's vocabulary spells it (Epic 52, story
    52.10), else as Whisper spelt it in this file, else as the dictionary does, else as
    heard. Only hamza / «ة» / «ى» forms ever change: a candidate must fold to the same
    letters."""

    def __init__(
        self,
        whisper_words: Sequence[str],
        dictionary: Dictionary | None,
        vocabulary: Sequence[str] = (),
    ) -> None:
        self._vocab: dict[str, str] = {}
        for term in vocabulary:
            for part in term.split():
                core = _EDGE.match(part)
                word = core.group(2) if core else part
                if word:
                    self._vocab.setdefault(_key(word), word)
        self._known: dict[str, Counter[str]] = {}
        for token in whisper_words:
            core = _EDGE.match(token)
            word = core.group(2) if core else token
            if word:
                self._known.setdefault(_key(word), Counter())[word] += 1
        self._dictionary = dictionary

    def spell(self, token: str) -> str:
        m = _EDGE.match(token)
        if m is None or not m.group(2):
            return token
        lead, word, trail = m.groups()
        key = _key(word)
        meant = self._vocab.get(key)
        if meant:
            return lead + meant + trail
        seen = self._known.get(key)
        if seen:
            return lead + seen.most_common(1)[0][0] + trail
        if self._dictionary is not None:
            spelt = self._dictionary.spell(word)
            if spelt and _key(spelt) == key:
                return lead + spelt + trail
        return token


def _spread(
    start: float,
    end: float,
    words: list[str],
    probs: Sequence[float | None] = (),
    flags: int = 0,
    speech: Sequence[tuple[float, float]] = (),
) -> list[TimedWord]:
    """Words sharing ``start``..``end`` evenly (Cohere gives no timings), or what of it is
    ``speech`` where that is known. ``probs``: the probability each keeps (the Whisper word
    it replaced), ``flags`` their bits."""
    if not words:
        return []
    said = [(max(a, start), min(b, end)) for a, b in speech if min(b, end) > max(a, start)]
    if sum(b - a for a, b in said) * WORDS_PER_SEC[1] < len(words):
        said = [(start, max(start, end))]  # too little speech to hold them
    # each word is in the run its middle falls in, so none is drawn over a pause
    step = sum(b - a for a, b in said) / len(words)
    held = [0] * len(said)
    k, before = 0, 0.0
    for i in range(len(words)):
        while k < len(said) - 1 and (i + 0.5) * step > before + said[k][1] - said[k][0]:
            before += said[k][1] - said[k][0]
            k += 1
        held[k] += 1
    times = [
        (a + i * (b - a) / n, a + (i + 1) * (b - a) / n)
        for (a, b), n in zip(said, held, strict=True)
        for i in range(n)
    ]
    return [
        Word(round(a, 3), round(b, 3), w, probs[min(i, len(probs) - 1)] if probs else None, flags)
        for i, (w, (a, b)) in enumerate(zip(words, times, strict=True))
    ]


def merge_words(
    whisper: Sequence[TimedWord],
    cohere_text: str,
    locked: Sequence[bool],
    speller: Speller,
    alts: list[Alt] | None = None,
    places: list[tuple[int, int]] | None = None,
) -> tuple[list[TimedWord], int]:
    """Whisper's words with Cohere's where they disagree, and how many words changed.

    ``locked[i]`` keeps Whisper's word ``i`` whatever Cohere heard (a verse; marked
    :data:`QURAN`). A replaced word keeps the probability of the Whisper word it replaced
    and is marked :data:`HEARD_DIFFERENTLY`; a word Whisper missed is :data:`INSERTED`,
    with no probability. ``alts`` collects each replaced span (Epic 52, story 52.1),
    ``places`` the first and last of the Whisper words each word stands for: its own where
    it is kept, those it lies between where it is inserted."""
    heard = cohere_text.split()
    a = [_key(w[2]) for w in whisper]
    b = [_key(w) for w in heard]
    out: list[TimedWord] = []
    at: list[tuple[int, int]] = []
    changed = 0
    sm = difflib.SequenceMatcher(None, a, b, autojunk=False)
    for op, i1, i2, j1, j2 in sm.get_opcodes():
        if any(locked[i1:i2]):
            out.extend(_mark(whisper[i1:i2], locked[i1:i2]))
            at.extend((i, i) for i in range(i1, i2))
            continue
        if op == "equal":
            out.extend(whisper[i1:i2])
            at.extend((i, i) for i in range(i1, i2))
            continue
        new = [speller.spell(w) for w in heard[j1:j2] if _key(w)]
        if not new:  # Cohere heard nothing here (or only punctuation differs)
            out.extend(whisper[i1:i2])
            at.extend((i, i) for i in range(i1, i2))
            continue
        if (i1 == 0 or i2 == len(a)) and len(new) < sum(map(bool, a[i1:i2])):
            # Cohere drops words at the edges of a stretch: fewer there are not a correction
            out.extend(whisper[i1:i2])
            at.extend((i, i) for i in range(i1, i2))
            continue
        # punctuation of Whisper's own at either end is no word that was replaced
        lead, trail = i1, i2
        while i1 < i2 and not a[i1]:
            i1 += 1
        while i1 < i2 and not a[i2 - 1]:
            i2 -= 1
        if i1 == i2:
            i1 = i2 = trail  # only punctuation: the words go after it
        out.extend(whisper[lead:i1])
        at.extend((i, i) for i in range(lead, i1))
        if i2 > i1:
            start, end = whisper[i1][0], whisper[i2 - 1][1]
            probs = [_prob(w) for w in whisper[i1:i2]]
            bits = HEARD_DIFFERENTLY
        else:  # Whisper missed words here: they go in the gap between its neighbours
            start = whisper[i1 - 1][1] if i1 > 0 else (whisper[0][0] if whisper else 0.0)
            end = whisper[i1][0] if i1 < len(whisper) else start
            probs, bits = [], INSERTED
        if alts is not None:
            alts.append(
                Alt(
                    len(out),
                    len(new),
                    " ".join(w[2].strip() for w in whisper[i1:i2]),
                    " ".join(new),
                )
            )
        out.extend(_spread(start, end, new, probs, bits))
        lo, hi = (i1, i2 - 1) if i2 > i1 else (max(0, i1 - 1), min(i1, len(whisper) - 1))
        own = [i for i in range(i1, i2) if a[i]]
        if len(own) == len(new):  # one for one
            at.extend((i, i) for i in own)
        else:
            at.extend((lo, hi) for _ in new)
        changed += max(i2 - i1, len(new))
        out.extend(whisper[i2:trail])
        at.extend((i, i) for i in range(i2, trail))
    if places is not None:
        places.extend(at)
    return out, changed


def _prob(w: Any) -> float | None:
    return w.prob if isinstance(w, Word) else None


def _mark(words: Sequence[Any], locked: Sequence[bool]) -> list[TimedWord]:
    """``words`` as they are, the verse's ones marked :data:`QURAN`."""
    out: list[TimedWord] = []
    for w, lock in zip(words, locked, strict=True):
        word = w if isinstance(w, Word) else Word(w[0], w[1], w[2])
        out.append(word._replace(flags=word.flags | QURAN) if lock else word)
    return out


def chunks(sentences: Sequence[Sentence], limit: float = CHUNK_SEC) -> list[list[int]]:
    """The sentences, in order, grouped into stretches of at most ``limit`` seconds (a
    longer sentence is a stretch on its own). A sentence whose words do not cover it
    (:func:`~.word_data.covers`) is left out: there is nothing to align it on. No stretch
    runs over one: what it says would be merged into its neighbours. One of punctuation
    alone says nothing: it is left out, and ends no stretch."""
    out: list[list[int]] = []
    cur: list[int] = []
    usable = [covers(s.text, s.words) for s in sentences]
    unheard = _merged(
        (s.start, s.end)
        for s, ok in zip(sentences, usable, strict=True)
        if not ok and spoken(s.text)
    )
    for i, s in enumerate(sentences):
        if not spoken(s.text):  # punctuation alone: nothing to hear, so it ends no stretch
            continue
        if not usable[i] or _hits(unheard, *_span(s)):
            if cur:
                out.append(cur)
                cur = []
            continue
        if cur and _hits(unheard, _span(sentences[cur[0]])[0], _span(s)[1]):
            out.append(cur)
            cur = []
        if cur and s.end - sentences[cur[0]].start > limit:
            out.append(cur)
            cur = []
        cur.append(i)
    if cur:
        out.append(cur)
    return out


def _span(s: Sentence) -> tuple[float, float]:
    """Where the sentence's own words are: its bounds can take in a word it lost."""
    words = s.words or []
    return (words[0][0], words[-1][1]) if words else (s.start, s.end)


def _merged(spans: Iterable[tuple[float, float]]) -> list[tuple[float, float]]:
    out: list[tuple[float, float]] = []
    for a, b in sorted(spans):
        if out and a <= out[-1][1]:
            out[-1] = (out[-1][0], max(out[-1][1], b))
        else:
            out.append((a, b))
    return out


def _hits(spans: Sequence[tuple[float, float]], a: float, b: float) -> bool:
    """One of ``spans`` (apart, in order) overlaps ``a``..``b`` (not only touches it)."""
    k = bisect.bisect_left(spans, b, key=lambda x: x[0])
    return k > 0 and spans[k - 1][1] > a


@dataclass(slots=True)
class RefineStats:
    model: str
    stretches: int = 0
    #: stretches that kept Whisper's text: the two disagreed too much
    kept: int = 0
    #: ...and those that took Cohere's all the same (:func:`choose`)
    preferred: int = 0
    #: places where Whisper wrote nothing and words were put in, and those words
    gaps: int = 0
    gap_words: int = 0
    #: stretches and pauses the third listener was asked about, and those it confirmed
    #: (they are among ``preferred`` and ``gaps``); why it could not be asked
    third_asked: int = 0
    third_confirmed: int = 0
    third_failed: str = ""
    words: int = 0
    changed: int = 0
    #: words never replaced because Whisper heard them as a run of the Quran
    quran_words: int = 0
    errors: list[str] = field(default_factory=list)

    def as_dict(self) -> dict[str, Any]:
        return {
            "model": self.model,
            "stretches": self.stretches,
            "kept": self.kept,
            "words": self.words,
            "changed": self.changed,
            "quran_words": self.quran_words,
            **({"preferred": self.preferred} if self.preferred else {}),
            **({"gaps": self.gaps, "gap_words": self.gap_words} if self.gaps else {}),
            **(
                {"third_asked": self.third_asked, "third_confirmed": self.third_confirmed}
                if self.third_asked
                else {}
            ),
            **({"third_failed": self.third_failed} if self.third_failed else {}),
            **({"errors": self.errors[:5]} if self.errors else {}),
        }


def _agreement(one: str, other: str) -> float:
    a = [_key(w) for w in one.split()]
    b = [_key(w) for w in other.split()]
    if not a and not b:
        return 1.0
    return difflib.SequenceMatcher(None, a, b, autojunk=False).ratio()


def _plausible(text: str, speech_sec: float) -> bool:
    """``text`` can be what somebody said in ``speech_sec`` of speech: neither too few words
    for it nor too many, not the same ones over and over, not a credit, not recitation, and
    Arabic (all this recogniser is good for: it writes a song's English down too)."""
    words = text.split()
    raw = text.encode()
    least, most = WORDS_PER_SEC
    return (
        bool(words)
        and least * speech_sec <= len(words) <= most * speech_sec
        and 2 * sum(bool(_ARABIC.search(w)) for w in words) >= len(words)
        and len(raw) <= MAX_COMPRESSION * len(zlib.compress(raw))
        and sum(bool(_VOWELLED.search(w[:-2])) for w in words) <= MAX_VOWELLED * len(words)
        and not _VERSE_NO.search(text)
        and not any(credit in fold(text) for credit in _CREDITS)
        and not _verse(words)
    )


def _verse(words: Sequence[str]) -> bool:
    """Whether ``words`` are recitation: it is Whisper's to write, never as Cohere spells it. A
    verse quoted in speech is a small part of what is said."""
    keys = [k for k in map(_key, words) if k]
    return sum(verse_runs(keys, 3)) > MAX_VERSE * len(keys)


def choose(whisper: str, heard: str, others: Sequence[str], sound: Sound) -> bool:
    """Whether Cohere's text ``heard`` is to be believed over Whisper's (empty: it wrote
    nothing) for a stretch on which they barely agree.

    ``others`` are more hearings of the same audio, each a vote: Cohere's own of the stretch
    cut elsewhere, and any other recogniser's. One is for Cohere when it is nearer to
    ``heard`` than Whisper is to either, and shares :data:`MIN_REPEAT` of its words (where
    Whisper wrote nothing, :data:`MIN_REPEAT_ALONE`). Cohere needs more than half of them, on
    speech (``sound``) that is not recitation. The same twice is not enough alone: over
    recitation it can write one credit each time (:func:`_plausible`)."""
    if sound.recited or sound.share < MIN_SPEECH or not _plausible(heard, sound.speech_sec):
        return False
    least = MIN_REPEAT if whisper else MIN_REPEAT_ALONE
    votes = 0
    for other in others:
        against = max(_agreement(whisper, heard), _agreement(whisper, other)) if whisper else 0.0
        near = _agreement(heard, other)
        votes += near >= least and near > against
    return 2 * votes > len(others)


def _sentence_text(words: Sequence[TimedWord]) -> str:
    return " ".join(w[2].strip() for w in words if w[2].strip())


#: stretches handed to the recogniser at once (it batches them on the GPU)
BATCH = 32


@dataclass(slots=True)
class _Stretch:
    group: list[int]
    whisper: list[TimedWord]
    locked: list[bool]
    #: its audio, in samples
    a: int
    b: int


@dataclass(frozen=True, slots=True)
class Sound:
    """What a stretch of audio is, whatever the words: where somebody speaks in it
    (:mod:`.vad`; seconds on the transcript's timeline), and whether it is recitation."""

    start: float
    end: float
    speech_sec: float
    runs: tuple[tuple[float, float], ...] = ()
    recited: bool = False
    #: where to cut it in two: its quietest moment near the middle
    cut: float = 0.0

    @property
    def share(self) -> float:
        return self.speech_sec / (self.end - self.start) if self.end > self.start else 0.0


#: pauses shorter than this do not part speech (the placing of words, the ends of a gap)
_RUNS = VadSettings(min_silence_ms=700, speech_pad_ms=200)
_STEP = WINDOW / SAMPLE_RATE


class _Listener:
    """Where somebody speaks in ``audio``, asked for a part of it at a time."""

    def __init__(self, audio: Any, probs: Callable[[Any], list[float]]) -> None:
        self._audio, self._probs = audio, probs

    def __call__(self, a: int, b: int, recited: bool = False) -> Sound:
        lead = min(a, WINDOW * 32) // WINDOW  # a second before it, for the model to settle
        probs = self._probs(self._audio[a - lead * WINDOW : b])[lead:]
        at = a / SAMPLE_RATE
        runs = [
            (at + x / SAMPLE_RATE, at + y / SAMPLE_RATE)
            for x, y in chunks_from_probs(probs, b - a, _RUNS)
        ]
        n = len(probs)
        # a quarter of the speech at least on each side, and of the time where that can be
        spoke = [0, *accumulate(p >= _RUNS.threshold for p in probs)]
        shared = [i for i in range(n) if 4 * min(spoke[i], spoke[n] - spoke[i]) >= spoke[n]]
        middle = [i for i in shared if n // 4 <= i < n - n // 4] or shared or [n // 2]
        cut = min(middle, key=lambda i: (sum(probs[max(0, i - 3) : i + 4]), abs(i - n // 2)))
        said = sum(p >= _RUNS.threshold for p in probs) * _STEP
        return Sound(at, b / SAMPLE_RATE, said, tuple(runs), recited, at + cut * _STEP)


def _near_recitation(words: Sequence[TimedWord]) -> Callable[[float, float], bool]:
    """Says of a stretch whether half the words in and around it are a verse's."""
    starts = [w.start for w in words]
    verse = [0]
    for w in words:
        verse.append(verse[-1] + bool(w.flags & QURAN))

    def recited(a: float, b: float) -> bool:
        i = bisect.bisect_left(starts, a - RECITATION_NEAR_SEC)
        j = bisect.bisect_right(starts, b + RECITATION_NEAR_SEC)
        return j > i and 2 * (verse[j] - verse[i]) >= j - i

    return recited


class _Ears:
    """The recogniser, a batch at a time: an error is kept, and what it hit is None."""

    def __init__(self, recognise: Callable[[list[Any]], list[str]], stats: RefineStats) -> None:
        self._recognise, self._stats = recognise, stats

    def __call__(self, audio: Any, spans: Sequence[tuple[int, int]]) -> list[str | None]:
        out: list[str | None] = []
        for k in range(0, len(spans), BATCH):
            batch = spans[k : k + BATCH]
            try:
                texts = self._recognise([audio[a:b] for a, b in batch])
            except Exception as exc:  # noqa: BLE001 - these stretches keep Whisper's words
                self._stats.errors.append(f"{type(exc).__name__}: {exc}")
                out.extend([None] * len(batch))
                continue
            out.extend(heard_words(t) for _, t in zip(batch, texts, strict=True))
        return out

    def again(self, audio: Any, sounds: Sequence[Sound]) -> list[str | None]:
        """Each stretch once more, in two halves."""
        spans = [
            (int(x * SAMPLE_RATE), int(y * SAMPLE_RATE))
            for s in sounds
            for x, y in ((s.start, s.cut), (s.cut, s.end))
        ]
        half = self(audio, spans)
        pairs = zip(half[::2], half[1::2], strict=True)
        return [None if x is None or y is None else _joined(x, y) for x, y in pairs]


#: a third listener: the words it hears in each stretch (seconds of the file)
Light = Callable[[Sequence[tuple[float, float]]], Sequence[Sequence[Word]]]


class _Witness:
    """The third listener, asked only about what Cohere wrote and did not repeat. Without one,
    or once it failed, it confirms nothing: every stretch goes as it would without it."""

    def __init__(self, light: Light | None, stats: RefineStats) -> None:
        self._light, self._stats = light, stats

    def __call__(self, asked: Sequence[tuple[Sound, str, str]]) -> list[float | None]:
        """For each stretch (its sound, Whisper's text, Cohere's): how alike it and Cohere
        heard it where it confirms Cohere's (:func:`choose`), else None."""
        if self._light is None or not asked:
            return [None] * len(asked)
        try:
            words = self._light([(s.start, s.end) for s, _, _ in asked])
            texts = [_sentence_text(w) for _, w in zip(asked, words, strict=True)]
        except Exception as exc:  # noqa: BLE001 - it only adds to what two listeners settled
            self._stats.third_failed = f"{type(exc).__name__}: {exc}"[:300]
            self._light = None
            return [None] * len(asked)
        self._stats.third_asked += len(asked)
        out = [
            _agreement(heard, text) if _confirms(whisper, heard, text, s) else None
            for (s, whisper, heard), text in zip(asked, texts, strict=True)
        ]
        self._stats.third_confirmed += sum(x is not None for x in out)
        return out


def _unsettled(whisper: str, heard: str, again: str | None) -> bool:
    """Whether Cohere's second hearing ``again``, which did not repeat ``heard``, leaves a
    question for the third listener: not where it is nearer to Whisper's text, or gave none
    (:func:`_joined`: a line it writes whatever it hears)."""
    return bool(again) and not (
        whisper and _agreement(whisper, again or "") > _agreement(heard, again or "")
    )


def _confirms(whisper: str, heard: str, third: str, sound: Sound) -> bool:
    """Whether the third listener's text confirms Cohere's: it is its vote (:func:`choose`),
    but on :data:`MIN_CONFIRMED_WORDS` words, and with no verse in either text, nor one half
    right (its words two by two: a third of what is said at most, most of what is recited). It
    can hear recitation, so its agreement does not say that this is speech, and a verse is
    Whisper's to write, never as these two spell it."""
    a, b = ([k for w in t.split() if (k := _key(w))] for t in (heard, third))
    same = difflib.SequenceMatcher(None, a, b, autojunk=False).get_matching_blocks()
    return (
        sum(m.size for m in same) >= MIN_CONFIRMED_WORDS
        and not any(any(verse_runs(x)) for x in (a, b))
        and not any(sum(verse_runs(x, 2)) > MAX_VERSE * len(x) for x in (a, b))
        and choose(whisper, heard, [third], sound)
    )


def _settled(
    places: Sequence[tuple[Sound, str, str]], second: Sequence[str | None], witness: _Witness
) -> list[float | None]:
    """For each place (its sound, Whisper's text, Cohere's), how alike Cohere's text and the
    hearing that settles for it are: Cohere's own ``second``, else the third listener's. None:
    neither does."""
    sure: list[float | None] = [
        _agreement(heard, again)
        if again is not None and choose(whisper, heard, [again], sound)
        else None
        for (sound, whisper, heard), again in zip(places, second, strict=True)
    ]
    left = [
        i
        for i, (_, whisper, heard) in enumerate(places)
        if sure[i] is None and _unsettled(whisper, heard, second[i])
    ]
    for i, x in zip(left, witness([places[i] for i in left]), strict=True):
        sure[i] = x
    return sure


def _joined(one: str, other: str) -> str:
    """Two halves' texts as one, or nothing where they are the same or one is empty: nobody
    says it all in each half, or in one of them alone (the cut is at a pause near the middle),
    it is a line Cohere writes whatever it hears."""
    if not one or not other or _agreement(one, other) >= MIN_AGREEMENT:
        return ""
    return f"{one} {other}"


def refine(
    result: Transcript,
    audio: Any,
    recognise: Callable[[list[Any]], list[str]],
    dictionary: Dictionary | None,
    model: str,
    vocabulary: Sequence[str] = (),
    listener: Callable[[], Callable[[Any], list[float]] | None] = speech_listener,
    light: Light | None = None,
) -> RefineStats:
    """Correct ``result``'s words in place with what ``recognise`` hears in each
    stretch of ``audio`` (16 kHz mono, on the transcript's own timeline). ``recognise``
    hears a list of stretches and returns their texts in the same order. ``listener`` gives
    what tells speech from silence (:func:`.vad.speech_listener`), asked for only when the two
    barely agree somewhere or Whisper wrote nothing for a while; where it gives None, Whisper
    is believed there. ``light`` is a third listener, or None: it hears only the stretches
    where Cohere has likely text that it did not repeat."""
    stats = RefineStats(model=model)
    sentences = result.sentences
    all_words = [w for s in sentences for w in (s.words or [])]
    speller = Speller([w[2] for w in all_words], dictionary, vocabulary)
    locked_all = verse_runs([_key(w[2]) for w in all_words])
    # the verse's words are marked whether or not their stretch is heard again
    k = 0
    for s in sentences:
        if s.words:
            s.words = _mark(s.words, locked_all[k : k + len(s.words)])
            k += len(s.words)
    first: dict[int, int] = {}  # sentence -> index of its first word in all_words
    n = 0
    for i, s in enumerate(sentences):
        first[i] = n
        n += len(s.words or [])
    todo: list[_Stretch] = []
    groups = chunks(sentences)
    said = [spoken(s.text) for s in sentences]
    for group in groups:
        stats.stretches += 1
        whisper = [w for i in group for w in (sentences[i].words or [])]
        # by sentence: a stretch passes over one of punctuation alone, which can have words
        locked = [
            lock
            for i in group
            for lock in locked_all[first[i] : first[i] + len(sentences[i].words or [])]
        ]
        stats.words += len(whisper)
        stats.quran_words += sum(locked)
        # a quarter second more, for the last word's end, stopping before the next sentence
        # starts so neither a left-out sentence nor the next stretch's first word is heard
        after = next((i for i in range(group[-1] + 1, len(sentences)) if said[i]), None)
        a = max(0, int(_span(sentences[group[0]])[0] * SAMPLE_RATE))
        end_s = int(_span(sentences[group[-1]])[1] * SAMPLE_RATE)
        b = end_s + SAMPLE_RATE // 4
        if after is not None:
            b = max(end_s, min(b, int(_span(sentences[after])[0] * SAMPLE_RATE)))
        b = min(len(audio), b)
        if b - a >= SAMPLE_RATE // 2:
            todo.append(_Stretch(group, whisper, locked, a, b))
    ears = _Ears(recognise, stats)
    witness = _Witness(light, stats)
    recited = _near_recitation([w for s in sentences for w in (s.words or [])])
    probs: list[Callable[[Any], list[float]] | None] = []  # asked for once, if at all

    def sound(a: int, b: int) -> Sound | None:
        if not probs:
            probs.append(listener())
        if probs[0] is None:
            return None
        near = recited(a / SAMPLE_RATE, b / SAMPLE_RATE)
        try:
            return _Listener(audio, probs[0])(a, b, near)
        except Exception as exc:  # noqa: BLE001 - without it Whisper is believed
            stats.errors.append(f"{type(exc).__name__}: {exc}")
            probs[0] = None
            return None

    doubted: list[tuple[_Stretch, str, Sound]] = []
    for st, text in zip(todo, ears(audio, [(st.a, st.b) for st in todo]), strict=True):
        if text is None:
            stats.kept += 1
        elif _agreement(_sentence_text(st.whisper), text) >= MIN_AGREEMENT:
            alts: list[Alt] = []
            places: list[tuple[int, int]] = []
            merged, changed = merge_words(st.whisper, text, st.locked, speller, alts, places)
            if changed:
                stats.changed += changed
                _redistribute(sentences, st.group, merged, alts, places)
        elif (
            text
            and not any(st.locked)
            and st.b - st.a >= MIN_TWICE_SEC * SAMPLE_RATE
            and (what := sound(st.a, st.b)) is not None
            and choose("", text, [text], what)  # else no second hearing can save it
        ):
            doubted.append((st, text, what))
        else:
            stats.kept += 1
    instead: dict[int, list[Sentence]] = {}  # by the first sentence they replace
    gone: set[int] = set()
    open_ = [(what, _sentence_text(st.whisper), text) for st, text, what in doubted]
    sure = _settled(open_, ears.again(audio, [d[2] for d in doubted]), witness)
    for (st, text, what), alike in zip(doubted, sure, strict=True):
        if alike is not None:
            stats.preferred += 1
            words, alts = _instead(st.whisper, text, what, speller)
            stats.changed += sum(a.n for a in alts)
            words = _mark(words, verse_runs([_key(w.text) for w in words]))
            instead[st.group[0]] = _as_sentences(words, alts, alike, what)
            gone.update(range(st.group[0], st.group[-1] + 1))
        else:
            stats.kept += 1
    result.sentences = [
        s for i, old in enumerate(sentences) for s in instead.get(i, [] if i in gone else [old])
    ]

    for new in instead.values():
        result.sentences = _give_way(result.sentences, new[0].start, new[-1].end)
    _fill_gaps(result, audio, ears, sound, speller, stats, witness)

    # merging drops no word, but a replacement's time can move a short sentence's only
    # word into its neighbour: the emptied sentence goes
    result.sentences = [s for s in result.sentences if s.text]
    return stats


def _gaps(sentences: Sequence[Sentence], end: float) -> list[tuple[float, float]]:
    """Where nothing is written for :data:`MIN_TWICE_SEC` or more. A sentence whose words are
    not all of its text has none inside it: what is missing there is written."""
    spans = _merged(
        span
        for s in sentences
        if spoken(s.text)  # a "..." over a pause is not what was said in it
        for span in (
            [(w.start, w.end) for w in s.words]
            if s.words and covers(s.text, s.words)
            else [(s.start, s.end), _span(s)]
        )
    )
    edges = [0.0, *(t for span in spans for t in span), end]
    return [(a, b) for a, b in zip(edges[::2], edges[1::2], strict=True) if b - a >= MIN_TWICE_SEC]


def _windows(runs: Sequence[tuple[float, float]], limit: float) -> list[tuple[float, float]]:
    """The speech in a gap as stretches of at most ``limit`` seconds, ended at its pauses."""
    out: list[tuple[float, float]] = []
    for a, b in runs:
        if out and b - out[-1][0] <= limit:
            out[-1] = (out[-1][0], b)
            continue
        n = math.ceil((b - a) / limit)
        step = (b - a) / n
        out.extend((a + i * step, a + (i + 1) * step) for i in range(n))
    return [(a, b) for a, b in out if b - a >= MIN_TWICE_SEC]


def _fill_gaps(
    result: Transcript,
    audio: Any,
    ears: _Ears,
    sound: Callable[[int, int], Sound | None],
    speller: Speller,
    stats: RefineStats,
    witness: _Witness,
) -> None:
    """Hear the speech Whisper wrote nothing for, and put in what is heard twice. What is not,
    is heard once more in shorter pieces: Cohere loses its way in a long faint one."""
    sentences = result.sentences
    if not any(spoken(s.text) for s in sentences):
        return
    todo: list[Sound] = []
    for start, end in _gaps(sentences, len(audio) / SAMPLE_RATE):
        gap = sound(int(start * SAMPLE_RATE), int(end * SAMPLE_RATE))
        if gap is None:
            return
        todo.append(gap)
    tried: set[tuple[float, float]] = set()
    for limit in GAP_SEC:
        spans = [w for gap in todo for w in _windows(gap.runs, limit) if w not in tried]
        tried.update(spans)
        found = [sound(int(a * SAMPLE_RATE), int(b * SAMPLE_RATE)) for a, b in spans]
        heard = _heard_twice(
            [g for g in found if g is not None and not g.recited], audio, ears, witness
        )
        for g, text, sure in heard:
            words = [speller.spell(w) for w in text.split() if _key(w)]
            placed = _spread(g.start, g.end, words, flags=INSERTED, speech=g.runs)
            placed = _mark(placed, verse_runs([_key(w.text) for w in placed]))
            placed = _unwritten(placed, sentences)
            if placed:
                stats.gaps += 1
                stats.gap_words += len(placed)
                _insert(sentences, placed, sure, g)
        todo = [_without(gap, [g for g, _, _ in heard]) for gap in todo]


def _unwritten(words: list[TimedWord], sentences: Sequence[Sentence]) -> list[TimedWord]:
    """``words`` heard in a pause without those written just before it or just after: Whisper's
    times can be wrong, and then what it wrote is heard in a pause that is none."""
    before: list[str] = []
    after: list[str] = []
    for s in sentences:
        for w in s.words or [Word(s.start, s.end, w) for w in s.text.split()]:
            if key := _key(w.text):
                (before if w.start < words[0].start else after).append(key)
    keys = [_key(w.text) for w in words]
    reach = len(keys) + max(ANCHOR_WORDS, len(keys) // 2)
    first = _overlap(before[-reach:], keys)
    last = _overlap(after[:reach][::-1], keys[::-1])
    return words[first : max(first, len(keys) - last)]


def _overlap(written: Sequence[str], heard: Sequence[str]) -> int:
    """How many of ``heard``'s first words are ``written``'s last: three in four the same (a set
    phrase said again after a few new words is not), up to a run that ends it, give or take
    :data:`ANCHOR_WORDS` or half the run, or up to one word at the very edge."""
    sm = difflib.SequenceMatcher(None, written, heard, autojunk=False)
    same = cut = 0
    for i, j, n in sm.get_matching_blocks():
        same += n
        rest = len(written) - i - n
        run = n >= ANCHOR_WORDS and rest <= max(ANCHOR_WORDS, n // 2)
        if (run or (n and not j and not rest)) and 4 * same >= 3 * (j + n):
            cut = j + n
    return cut


def _without(gap: Sound, filled: Sequence[Sound]) -> Sound:
    """``gap`` with the speech that is not ``filled`` yet."""
    left = tuple(r for r in gap.runs if not any(g.start < r[1] and r[0] < g.end for g in filled))
    return replace(gap, runs=left)


def _heard_twice(
    places: Sequence[Sound], audio: Any, ears: _Ears, witness: _Witness
) -> list[tuple[Sound, str, float]]:
    """Those of ``places`` where Cohere hears the same twice, or the third listener hears it
    too: Cohere's text, and how alike the two hearings are."""
    first = ears(audio, [(int(g.start * SAMPLE_RATE), int(g.end * SAMPLE_RATE)) for g in places])
    likely = [(g, t) for g, t in zip(places, first, strict=True) if t and choose("", t, [t], g)]
    second = ears.again(audio, [g for g, _ in likely])
    sure = _settled([(g, "", t) for g, t in likely], second, witness)
    return [(g, t, x) for (g, t), x in zip(likely, sure, strict=True) if x is not None]


def _alts(at: int, new: Sequence[str], was: Sequence[str] = ()) -> list[Alt]:
    """What each word of a run heard anew stands for: the run can be a whole stretch, and the
    word review offers what is recorded for a word as its correction."""
    n, m = len(new), len(was)
    return [
        Alt(at + i, 1, " ".join(was[i * m // n : (i + 1) * m // n]), w) for i, w in enumerate(new)
    ]


def _instead(
    whisper: Sequence[TimedWord], text: str, what: Sound, speller: Speller
) -> tuple[list[TimedWord], list[Alt]]:
    """Cohere's words for a stretch where it is believed over Whisper, and what each run of
    them replaced. Words both heard keep Whisper's spelling and probability; its times are
    kept where the two share :data:`ANCHOR_WORDS` in a row (elsewhere they are as wrong as its
    words), and between those the words are placed where somebody speaks."""
    heard = [w for w in text.split() if _key(w)]
    sm = difflib.SequenceMatcher(
        None, [_key(w.text) for w in whisper], [_key(w) for w in heard], autojunk=False
    )
    words: list[TimedWord] = []
    alts: list[Alt] = []
    for op, i1, i2, j1, j2 in sm.get_opcodes():
        if op == "equal":
            words.extend(w._replace(flags=0) for w in whisper[i1:i2])
            continue
        probs = [w.prob for w in whisper[i1:i2]]
        new = [speller.spell(w) for w in heard[j1:j2]]
        words.extend(_spread(0, 0, new, probs, HEARD_DIFFERENTLY if probs else INSERTED))
        alts.extend(_alts(j1, new, [w.text.strip() for w in whisper[i1:i2]]))
    done, at = 0, what.start
    for i, j, n in sm.get_matching_blocks():  # the last one is empty, at the end
        anchor = whisper[i : i + n]
        if n and (
            n < ANCHOR_WORDS
            or any(w.end - w.start > MAX_WORD_SEC for w in anchor)
            # no time for the words before it, or after: Whisper's times are wrong here
            or (anchor[0].start - at) * WORDS_PER_SEC[1] < j - done
            # (a stretch ends at a whole sample, up to a millisecond before its last word)
            or (what.end - anchor[-1].end + 0.001) * WORDS_PER_SEC[1] < len(words) - j - n
        ):
            continue
        until = max(at, anchor[0].start) if anchor else what.end
        placed = _spread(at, until, [w.text for w in words[done:j]], speech=what.runs)
        words[done:j] = [
            w._replace(start=p.start, end=p.end) for w, p in zip(words[done:j], placed, strict=True)
        ]
        done, at = j + n, anchor[-1].end if anchor else until
    return words, alts


#: a sentence ends here: at a full stop, a pause, or (for a subtitle's sake) this long
_ENDS = re.compile(r"[.؟?!…][^\w\s]*$")
_PAUSE_SEC = 0.5
_SENTENCE_SEC = 8.0


def _as_sentences(
    words: Sequence[TimedWord], alts: Sequence[Alt], sure: float, what: Sound
) -> list[Sentence]:
    """``words`` of Cohere's as sentences, as sure as its two hearings were of each other."""
    starts = [0]
    for i in range(1, len(words)):
        last, w = words[i - 1], words[i]
        if (
            _ENDS.search(last.text)
            or w.start - last.end >= _PAUSE_SEC
            or w.end - words[starts[-1]].start > _SENTENCE_SEC
        ):
            starts.append(i)
    out: list[Sentence] = []
    for a, b in zip(starts, [*starts[1:], len(words)], strict=True):
        alt = [
            {"i": x.i - a, "n": x.n, "whisper": x.whisper, "cohere": x.cohere}
            for x in alts
            if a <= x.i < b
        ]
        part = list(words[a:b])
        out.append(
            Sentence(
                start=part[0].start,
                end=max(part[-1].end, part[0].start + 0.01),
                text=_sentence_text(part),
                avg_logprob=math.log(max(sure, 0.01)),
                no_speech_prob=min(MAX_NO_SPEECH, 1 - what.share),
                words=part,
                alt=alt or None,
            )
        )
    return out


def _give_way(sentences: Sequence[Sentence], start: float, end: float) -> list[Sentence]:
    """``sentences`` with nothing over the words from ``start`` to ``end``: a "..." there goes,
    and a sentence whose own end or start is not its words' is held to them."""
    for s in sentences:
        if s.words and s.words[-1].end <= start:
            s.end = min(s.end, start)
        elif s.words and s.words[0].start >= end:
            s.start = max(s.start, end)
    return [s for s in sentences if spoken(s.text) or s.end <= start or s.start >= end]


def _insert(sentences: list[Sentence], words: list[TimedWord], sure: float, what: Sound) -> None:
    """``words`` where nothing was written: inside the sentence they fall in, else as
    sentences of their own."""
    start = words[0].start
    for s in sentences:
        k = sum(w.end <= start + 0.001 for w in s.words or [])  # (times are rounded)
        if s.words and 0 < k < len(s.words):
            for alt in s.alt or []:
                alt["i"] += len(words) if alt["i"] >= k else 0
            new = [
                {"i": k + i, "n": 1, "whisper": "", "cohere": w.text} for i, w in enumerate(words)
            ]
            s.alt = sorted([*(s.alt or []), *new], key=lambda x: int(x["i"]))
            s.words = [*s.words[:k], *words, *s.words[k:]]
            s.text = _sentence_text(s.words)
            return
    end = words[-1].end
    sentences[:] = _give_way(sentences, start, end)
    at = sum(_span(s)[0] < start for s in sentences)
    sentences[at:at] = _as_sentences(words, _alts(0, [w.text for w in words]), sure, what)


def _redistribute(
    sentences: list[Sentence],
    group: list[int],
    merged: list[TimedWord],
    alts: Sequence[Alt],
    places: Sequence[tuple[int, int]],
) -> None:
    """Give each sentence of the stretch back its words, its text and where the second
    listen replaced words (:attr:`Sentence.alt`, index in the sentence). A kept word stays
    in its sentence, whatever its time; a replacement goes by time among the sentences of
    the words it stands for (``places``, :func:`merge_words`)."""
    owner = [g for g, i in enumerate(group) for _ in sentences[i].words or []]
    bounds = [(sentences[i].start, sentences[i].end) for i in group]
    per: list[list[TimedWord]] = [[] for _ in group]
    where: list[tuple[int, int]] = []  # merged index -> (sentence of the group, index in it)
    k = 0
    for w, (lo, hi) in zip(merged, places, strict=True):
        mid = (w[0] + w[1]) / 2
        k = max(k, owner[lo])
        while k < owner[hi] and mid >= bounds[k + 1][0]:
            k += 1
        where.append((k, len(per[k])))
        per[k].append(w)
    found: list[list[dict[str, Any]]] = [[] for _ in group]
    for a in alts:
        if a.i < len(where):
            g, i = where[a.i]
            found[g].append({"i": i, "n": a.n, "whisper": a.whisper, "cohere": a.cohere})
    for g, (idx, words) in enumerate(zip(group, per, strict=True)):
        s = sentences[idx]
        if words == s.words:
            continue
        s.words = words
        s.text = _sentence_text(words)
        s.alt = found[g] or None
