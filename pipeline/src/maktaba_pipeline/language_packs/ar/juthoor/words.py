"""Is this a word, and which words is a wrong one near? (Juthoor's ``check.js`` in Python.)

The folder holds:

- ``morph/``: the Camel Morph MSA lexicon (:mod:`.morph`).
- ``spoken.tsv``: spoken words: their letters, the places that say them, the usual spelling
  and ``1`` when the word is never to be suggested.
- ``misspellings.tsv``: common misspellings and what they stand for.
- ``quran.txt``: words of the Quran the lexicon lacks.

It knows words, never sentences: a real word in the wrong place passes.
"""

from __future__ import annotations

import re
from dataclasses import dataclass
from functools import lru_cache
from pathlib import Path

from .morph import Morph, Reading, bare

__all__ = ["Found", "Juthoor"]

_LETTERS = "ابتثجحخدذرزسشصضطظعغفقكلمنهويءأإئؤةىآ"


def _slip_costs() -> dict[tuple[str, str], float]:
    """What taking one letter for another costs: letters written or heard alike cost least."""
    alike = (
        (0.3, "اأإآ ىي ةه ؤو ئي ضظ ؤئءأ"),
        (0.45, "ذز ذظ ثس سص تط دض زظ ذد ثت حه قك غخ قغ عا عأ كگ جچ بپ فڤ"),
        (
            0.7,
            "صث ظز بت تث جح حخ دذ رز سش صض طظ عغ فق نت بن بي يت ين نم ها ءع لا كل رو ةت وا يا"
            " جش شص دت طض ذر دن",
        ),
    )
    out: dict[tuple[str, str], float] = {}
    for cost, groups in alike:
        for group in groups.split():
            for a in group:
                for b in group:
                    if a != b:
                        out.setdefault((a, b), cost)
    return out


_COST = _slip_costs()

# a spoken word's key: one letter for each group speakers spell either way
_SPOKEN = str.maketrans(
    {
        **dict.fromkeys("أإآٱ", "ا"),
        **{"ى": "ي", "ئ": "ي", "ة": "ه", "ؤ": "و", "ء": ""},
        **{"گ": "ك", "ڨ": "ق", "ڤ": "ف", "چ": "ج", "ژ": "ج", "پ": "ب"},
    }
)
#: what speakers put before a present verb, and where
_SPOKEN_PREFIXES: tuple[tuple[str, tuple[str, ...]], ...] = (
    ("ب", ("EG", "LEV")),
    ("ح", ("EG", "LEV")),
    ("ه", ("EG",)),
    ("ك", ("MA",)),
)
_SPOKEN_TO = re.compile("ل(?:ي|ك|ه|ها|و|نا|كم|كو|هم|هن)$")
_SPOKEN_NOT = re.compile("^م?ا?.{3,}ش$")
_NISBA = re.compile("^([وف]?(?:ال|بال|كال|لل|ب|ل|ك)?)(.{3,}?)(?:ي|ية|يا|يون|يين|يات|يتين|يتان)$")

#: readings rarer than this do not carry a guess (a peeled dialect verb, a nisba)
_COMMON = -13.5


@dataclass(frozen=True, slots=True)
class Found:
    """A word Juthoor knows."""

    #: where it is said, when it is known only as a spoken word («EG», «LEV», …)
    places: tuple[str, ...] = ()
    #: its lemma and part of speech, when the lexicon has them
    analysis: str | None = None


def _spoken_key(word: str) -> str:
    letters = re.sub("[^ا-ي]", "", word.translate(_SPOKEN))
    return re.sub(r"(.)\1\1+", r"\1", letters)


def _likeliest(readings: list[Reading]) -> Reading:
    return max(readings, key=lambda r: r.logprob)


def _ends_only(letter: str, i: int, length: int) -> bool:
    """«ة» and «ى» only end a word."""
    return letter not in "ةى" or i == length - 1


class Juthoor:
    def __init__(self, folder: Path) -> None:
        self._morph = Morph(folder / "morph")
        self._quran = frozenset(_lines(folder / "quran.txt"))
        #: a common misspelling → the word it stands for
        self.misspellings = dict(_fields(line) for line in _lines(folder / "misspellings.tsv"))
        self._spoken: dict[str, tuple[tuple[str, ...], str, bool]] = {}
        for line in _lines(folder / "spoken.tsv"):
            key, places, word, *hidden = line.split("\t")
            self._spoken[key] = (tuple(places.split(",")), word, bool(hidden))
        self._weight = lru_cache(maxsize=200_000)(self._weigh)

    # ---- is it a word

    def find(self, word: str) -> Found | None:
        """``word`` (no marks) if it is one as it is spelled, else None."""
        if word in self.misspellings:
            return None
        # «ة» or «ى» inside a word, or a bare hamza before it, is a slip
        if re.search("[ةى][ء-ي]", word) or word.startswith("ء"):
            return Found() if word in self._quran else None
        readings = self._morph.readings(word)
        # the energetic moods («يكتبن», «لنسفعا») only when nothing plainer reads it
        readings = [r for r in readings if not re.search("MOOD:[EX]", r.suffix)] or readings
        if exact := [r for r in readings if r.exact]:
            top = _likeliest(exact)
            return Found(analysis=f"{top.lemma} · {top.pos}")
        if word in self._quran:
            return Found()
        others = {bare(r.vowelled) for r in readings} - {word}
        spoken = self._spoken.get(_spoken_key(word))
        if spoken and max(map(self._weight, others), default=0.0) < 0.6:
            return Found(places=spoken[0])
        if others:
            return None  # another spelling of a word: «المدرسه»
        if nisba := self._nisba(word):
            return Found(analysis=f"{nisba.lemma} · {nisba.pos}")
        if places := self._spoken_places(word):
            return Found(places=places)
        return None

    def _nisba(self, word: str) -> Reading | None:
        """The noun «-ي» was added to: «حاسوبي» from «حاسوب»."""
        if m := _NISBA.search(word):
            for stem in (m[2], m[1] + m[2]):
                for noun in (stem, stem + "ة", stem + "ا"):
                    got = [
                        r
                        for r in self._morph.lookup(noun)
                        if r.exact
                        and r.pos == "noun"
                        and r.logprob > _COMMON
                        and not r.prefix
                        and "POSS" not in r.suffix
                    ]
                    if got:
                        return _likeliest(got)
        return None

    def _spoken_places(self, word: str) -> tuple[str, ...]:
        """Where a spoken word is said once its spoken clitics are peeled («مابيعرفوش»)."""
        if places := self._peeled(word):
            return places
        if m := re.search("^([وف]?)(ال|بال|عال|هال)?(.{2,})$", word):
            for rest in (m[3], (m[2] or "") + m[3]):
                if rest != word:
                    spoken = self._spoken.get(_spoken_key(rest))
                    if places := spoken[0] if spoken else self._peeled(rest):
                        return places
        return ()

    def _peeled(self, word: str) -> tuple[str, ...]:
        # (what is left, where such a clitic is said, whether a present verb must be left)
        tries: list[tuple[str, tuple[str, ...], bool]] = []
        negated = [word[:-1], re.sub("^ما?", "", word[:-1])] if _SPOKEN_NOT.search(word) else []
        for i, said in enumerate([word, *negated]):
            if i:
                tries.append((said, ("EG", "LEV", "MA", "LY"), False))
            stems = [said]
            to = _SPOKEN_TO.search(said)
            if to and to.start() >= 3:
                stems.append(said[: to.start()])
                tries.append((stems[1], ("EG", "LEV", "GULF", "SA"), False))
            for stem in stems:
                for prefix, places in _SPOKEN_PREFIXES:
                    if stem.startswith(prefix) and len(stem) > 3:
                        rest = stem[1:]
                        if rest[0] in "يتن":
                            tries.append((rest, places, True))
                        elif rest[0] in "اأ":
                            tries.append(("أ" + rest[1:], places, True))
                        elif prefix == "ب":
                            tries.append(("أ" + rest, places, True))
        for rest, places, present in tries:
            for r in self._morph.lookup(rest):
                if (
                    r.exact
                    and r.pos == "verb"
                    and r.logprob > _COMMON
                    and (not present or r.features[0] == "i")
                    and not re.search("CONJ|PART|PREP|CONNEC", r.prefix)
                ):
                    return places
            spoken = self._spoken.get(_spoken_key(rest)) if len(rest) > 3 else None
            if spoken:
                return spoken[0]
        return ()

    # ---- the nearest words

    def _weigh(self, word: str) -> float:
        """How common this exact spelling is, up to 1; 0 when it is no word."""
        rarity = [
            r.logprob
            - 3 * (r.pos == "noun_prop")
            - 9 * ("INTERROG" in r.prefix)
            - 4 * bool(re.search("MOOD:[EX]", r.suffix))
            - len(re.findall("CONJ|PREP|CONNEC|RC_|EMPHATIC|JUS", r.prefix))
            for r in self._morph.lookup(word)
            if r.exact
        ]
        weight = max(0.02, (max(rarity) + 18) / 14) if rarity else 0.0
        spoken = self._spoken.get(_spoken_key(word))
        return max(weight, 0.25) if spoken and spoken[1:] == (word, False) else weight

    def near(self, word: str, n: int = 5) -> list[str]:
        """The likeliest right words for a wrong one: the cheapest slip first, a common word
        before a rare one."""
        slips = _one_slip(word)
        ranked = self._ranked(slips)
        if not ranked or ranked[0][0] >= 0.95:
            for cand, cost in _wider_slips(word).items():
                slips[cand] = min(slips.get(cand, cost), cost)
            ranked = self._ranked(slips)
        return [cand for _score, cand in ranked[:n]]

    def _ranked(self, slips: dict[str, float]) -> list[tuple[float, str]]:
        return sorted(
            (cost + 0.75 * (1 - weight), cand)
            for cand, cost in slips.items()
            if len(cand) > 1 and (weight := self._weight(cand))
        )


def _lines(path: Path) -> list[str]:
    return [line for line in path.read_text(encoding="utf-8").split("\n") if line]


def _fields(line: str) -> tuple[str, str]:
    a, b = line.split("\t")
    return a, b


def _seats(word: str) -> list[tuple[int, str]]:
    """The places another hamza, «ة» or «ى» could stand."""
    return [
        (i, ch)
        for i in range(len(word))
        for ch in "أإآاىيةهؤئ"
        if _COST.get((word[i], ch)) == 0.3 and _ends_only(ch, i, len(word))
    ]


def _one_slip(word: str) -> dict[str, float]:
    """The strings one likely slip from ``word`` (or two of its hamza, «ة», «ى»)."""
    k = len(word)
    out: dict[str, float] = {}

    def put(cand: str, cost: float) -> None:
        if cand != word:
            out[cand] = min(out.get(cand, cost), cost)

    if word[-1:] in ("ا", "ى"):
        put(word[:-1] + ("ى" if word[-1] == "ا" else "ا"), 0.35)
    for i, was in enumerate(word):
        for ch in _LETTERS:
            cost = _COST.get((was, ch))
            if cost is not None and _ends_only(ch, i, k):
                put(word[:i] + ch + word[i + 1 :], cost)
        if i < k - 1:
            put(word[:i] + word[i + 1] + was + word[i + 2 :], 0.6)
        doubled = i > 0 and was == word[i - 1]
        put(word[:i] + word[i + 1 :], 0.35 if doubled else 0.6 if was in "اوي" else 0.85)
    seats = _seats(word)
    for a, (i, first) in enumerate(seats):
        for j, second in seats[a + 1 :]:
            if i != j:
                put(word[:i] + first + word[i + 1 : j] + second + word[j + 1 :], 0.5)
    return out


def _wider_slips(word: str) -> dict[str, float]:
    """A hamza, «ة» or «ى» and a letter that sounds alike; a lost letter; any letter."""
    k = len(word)
    out: dict[str, float] = {}

    def put(cand: str, cost: float) -> None:
        if cand != word:
            out[cand] = min(out.get(cand, cost), cost)

    for i, seat in _seats(word):
        for j, was in enumerate(word):
            for ch in _LETTERS if i != j else "":
                cost = _COST.get((was, ch), 9)
                if cost <= 0.45 and _ends_only(ch, j, k):
                    letters = list(word)
                    letters[i], letters[j] = seat, ch
                    put("".join(letters), cost + 0.25)
    for i in range(k + 1):
        for ch in _LETTERS:
            if _ends_only(ch, i, k + 1):
                doubled = ch in word[max(0, i - 1) : i + 1]
                put(word[:i] + ch + word[i:], 0.6 if ch in "اوي" else 0.4 if doubled else 0.9)
            if i < k and _ends_only(ch, i, k):
                put(word[:i] + ch + word[i + 1 :], 1.0)
    return out
