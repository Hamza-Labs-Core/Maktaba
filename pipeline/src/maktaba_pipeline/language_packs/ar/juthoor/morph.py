"""Arabic word analysis over the Camel Morph MSA lexicon (NYU Abu Dhabi, CC BY 4.0).

A word is a prefix, a stem and a suffix the lexicon's tables allow together. The files are
the ones Juthoor's site reads (``core.json`` with the affixes and tables, ``s-*.json`` with
the stems by their first letters), and the lookup is its ``morph.js`` in Python. A stem file
is read the first time a word needs it.
"""

from __future__ import annotations

import json
import re
from collections.abc import Callable, Iterable
from dataclasses import dataclass, replace
from pathlib import Path
from typing import Any

__all__ = ["Morph", "Reading", "bare"]

_MARKS = re.compile("[\u0610-\u061a\u064b-\u065f\u0670\u06d6-\u06ed\u0640]")
_ALEF = str.maketrans("إأآٱ", "اااا")
_LOOSE = str.maketrans("إأآٱىة", "ااااي" + "ه")

FATHA, DAMMA, KASRA, SHADDA, SUKUN = "\u064e", "\u064f", "\u0650", "\u0651", "\u0652"


def bare(word: str) -> str:
    """``word`` without its marks and tatweel."""
    return _MARKS.sub("", word)


@dataclass(frozen=True, slots=True)
class Reading:
    """One way to read a word."""

    vowelled: str
    prefix: str  # «وَ/CONJ+الـ/DET»
    suffix: str
    lemma: str
    pos: str
    logprob: float
    features: str  # a verb's tense (p, i, c) then its voice (a, p)
    pattern: str
    #: False when only the hamza, «ة» or «ى» of the spelling differ
    exact: bool


# spelling rules where a prefix, a stem and a suffix meet («#» follows the article)
_JOINS = [
    (re.compile(r"#\+*([تثدذرزسشصضطظلن])"), r"\1" + SHADDA),
    (re.compile(r"#\+*"), ""),
    (re.compile("ا\\+?\u064e([ةت])"), r"ا\1"),
    (re.compile(r"\+"), ""),
    (re.compile("([\u064e\u064f\u0650])ٱ[\u064e\u064f\u0650]"), r"\1ا"),
    (re.compile("ٱ"), "ا"),
    (re.compile("\u0651+"), SHADDA),
    (re.compile("ا\u064b"), "\u064bا"),
    (re.compile("ى\u064b"), "\u064bى"),
    (re.compile("\u064fو\u0652"), "\u064fو"),
    (re.compile("\u0650ي\u0652"), "\u0650ي"),
]


def _joined(text: str) -> str:
    for rule, to in _JOINS:
        text = rule.sub(to, text)
    return text


_FORM_1 = re.compile("^1َ2[َُِ]3$|^1ُ2ِ3$")
#: verb patterns of the forms II to X
_FORM_2_TO_10 = re.compile(
    "^1[َُ]2[َِ]?ّ[َِ]?3$|^1[َُ][او]2[َِ]3$|^أ[َُ]1ْ?2[َِ]3$|^تَ1َ2ّ?[َ]?ّ?3$|^تَ1َا2َ3$"
    "|^[ٱا]ِ?نْ1َ2َ3$|^[ٱا]ِ?1ْتَ2َ3$|^[ٱا]ِ?1ْ2َ3ّ$|^[ٱا]ِ?سْتَ1ْ2َ3$"
)

#: the object pronouns: how each is vowelled, and its person
_OBJECTS = {
    "ه": ("هُ", "3MS"), "ها": ("هَا", "3FS"), "هما": ("هُمَا", "3D"), "هم": ("هُمْ", "3MP"),
    "هن": ("هُنَّ", "3FP"), "ك": ("كَ", "2MS"), "كم": ("كُمْ", "2MP"), "كن": ("كُنَّ", "2FP"),
    "ني": ("نِي", "1S"), "نا": ("نَا", "1P"),
}  # fmt: skip
_OBJECTS_LONGEST = ("هما", "ها", "هم", "هن", "كم", "كن", "ني", "نا", "ه", "ك")
_TWO_OBJECTS = re.compile("^.{4,}?(?:ه|ها|هما|هم|هن|ك|كم|كن|ني|نا)$")

_NOUN_ENDINGS = (
    ("", ""), ("ة", "َة"), ("ه", "َة"), ("ات", "َات"), ("ون", "ُونَ"), ("ين", "ِينَ"), ("ان", "َانِ"),
)  # fmt: skip
_CLITIC_VOWELS = {"ب": "بِ", "ك": "كَ", "ل": "لِ"}

_Rows = dict[str, list[list[Any]]]


def _by_first(rows: Iterable[list[Any]]) -> _Rows:
    out: _Rows = {}
    for row in rows:
        out.setdefault(row[0], []).append(row)
    return out


class Morph:
    def __init__(self, folder: Path) -> None:
        self._folder = folder
        core = self._read("core.json")
        self._prefixes, self._suffixes = _by_first(core["P"]), _by_first(core["S"])
        self._pairs = {
            name: {int(k): frozenset(v) for k, v in core["T"][name].items()}
            for name in ("AB", "BC", "AC")
        }
        self._starts: dict[str, list[str]] = core["B"]
        self._max_prefix = max(map(len, self._prefixes))
        self._max_suffix = max(map(len, self._suffixes))
        self._files: dict[str, tuple[_Rows, list[Any], list[str]]] = {}

    def _read(self, name: str) -> Any:
        return json.loads((self._folder / name).read_text(encoding="utf-8"))

    def _stems(self, first: str, second: str) -> tuple[_Rows, list[Any], list[str]] | None:
        """The file of the stems that start with these letters."""
        starts = self._starts.get(first)
        if not starts:
            return None
        i = len(starts) - 1
        while i > 0 and not (second and starts[i] <= second):
            i -= 1
        name = f"s-{ord(first):x}-{i}.json"
        if name not in self._files:
            raw = self._read(name)
            self._files[name] = (_by_first(raw["s"]), raw["l"], raw["p"])
        return self._files[name]

    # ---- the lexicon's own readings

    def lookup(self, word: str) -> list[Reading]:
        """The lexicon's readings of ``word``, whatever its hamza, «ة» and «ى»."""
        plain = bare(word).replace("ٱ", "ا")
        key = plain.translate(_LOOSE)
        n = len(key)
        out: list[Reading] = []
        for start in range(min(self._max_prefix, n - 1) + 1):
            prefixes = self._prefixes.get(key[:start])
            file = self._stems(key[start], key[start + 1 : start + 2]) if prefixes else None
            if not prefixes or file is None:
                continue
            rows, lexemes, patterns = file
            for end in range(max(start + 1, n - self._max_suffix), n + 1):
                suffixes, stems = self._suffixes.get(key[end:]), rows.get(key[start:end])
                if not suffixes or not stems:
                    continue
                for pre, stem, suf in self._allowed(prefixes, stems, suffixes):
                    vowelled = _joined("+".join(x for x in (pre[2], stem[2], suf[2]) if x))
                    lemma, _root, _gloss, pos, logprob = lexemes[stem[3]][:5]
                    out.append(
                        Reading(
                            vowelled, pre[3], suf[3], lemma, pos, logprob, stem[5],
                            patterns[stem[4]], bare(vowelled) == plain,
                        )
                    )  # fmt: skip
        return out

    def _allowed(
        self, prefixes: list[list[Any]], stems: list[list[Any]], suffixes: list[list[Any]]
    ) -> Iterable[tuple[list[Any], list[Any], list[Any]]]:
        none: frozenset[int] = frozenset()
        for pre in prefixes:
            after = self._pairs["AB"].get(pre[1], none)
            ends = self._pairs["AC"].get(pre[1], none)
            for stem in stems:
                if stem[1] in after:
                    allowed = self._pairs["BC"].get(stem[1], none) & ends
                    yield from ((pre, stem, suf) for suf in suffixes if suf[1] in allowed)

    # ---- words the tables leave out

    def readings(self, word: str) -> list[Reading]:
        """Every reading of ``word`` (no marks), the lexicon's own first."""
        steps: tuple[Callable[[str], list[Reading]], ...] = (
            self.lookup, self._two_objects, self._object, self._participle, self._spelled_oddly,
        )  # fmt: skip
        got: list[Reading] = []
        for spelling in _hamza_seats(word):
            got = next((r for step in steps if (r := step(spelling))), [])
            if got:
                break
        if any(r.exact for r in got):
            got = [r for r in got if r.exact or r.logprob > -14]
        return got

    def _spelled_oddly(self, word: str) -> list[Reading]:
        if re.search("[^و]و$", word) and (got := self.lookup(word + "ا")):
            return [replace(r, exact=True) for r in got]
        if re.search("^.{0,2}اليلة?$|^.{0,2}للي?لة?$", word):
            fixed = re.sub("ل?ليل", "لليل", word, count=1)
            return self.lookup(re.sub("اليل", "الليل", fixed, count=1))
        if word.startswith("يا") and len(word) > 3 and (got := self.lookup(word[2:])):
            return [
                replace(r, vowelled="يَا" + r.vowelled, prefix="يَا/VOC+" + r.prefix) for r in got
            ]
        if m := re.search("^([وف]?)ل([يتنأا].+)$", word):
            got = [
                r
                for r in self.lookup(m[2])
                if r.pos == "verb" and r.features[0] == "i" and not re.search("CONJ|PART", r.prefix)
            ]
            if got:
                conj = m[1] and m[1] + FATHA
                before = f"{conj}/CONJ+" if conj else ""
                return [
                    replace(
                        r,
                        vowelled=f"{conj}لَ{r.vowelled}",
                        prefix=f"{before}لَ/EMPHATIC_PART+{r.prefix}",
                    )
                    for r in got
                ]
        if re.search("[^ا]ون$", word):
            got = [r for r in self.lookup(word + "ي") if "DO:1S" in r.suffix]
            return [replace(r, vowelled=r.vowelled.removesuffix("ي"), exact=True) for r in got]
        return []

    def _object(self, word: str) -> list[Reading]:
        """A verb with an object pronoun the lexicon lacks for it."""
        for obj in _OBJECTS_LONGEST:
            if not word.endswith(obj) or len(word) - len(obj) < 3:
                continue
            verb = word[: -len(obj)]
            if verb.endswith("تمو"):
                verb = verb[:-1]
            elif verb.endswith("و"):
                verb += "ا"
            out: list[Reading] = []
            for r in self.lookup(verb):
                if r.pos != "verb" or not r.exact or "DO:" in r.suffix:
                    continue
                stem = re.sub("وا\u0652?$", "و", r.vowelled)
                stem = re.sub("تُمْ?$", "تُمُو", stem)
                vowelled, person = _OBJECTS[obj]
                if stem.endswith((KASRA, "ي")) and vowelled[0] == "ه":
                    vowelled = vowelled.replace(DAMMA, KASRA, 1)
                suffix = f"{r.suffix}+{_OBJECTS[obj][0]}/XVSUFF_DO:{person}"
                out.append(replace(r, vowelled=stem + vowelled, suffix=suffix, exact=True))
            if out:
                return out
        return []

    def _two_objects(self, word: str) -> list[Reading]:
        """A verb with two object pronouns («أعطيناكموه»)."""
        out: list[Reading] = []
        if not _TWO_OBJECTS.search(word):
            return out
        for obj, (vowelled, person) in _OBJECTS.items():
            if not word.endswith(obj):
                continue
            verb = word[: -len(obj)]
            waw = re.search("[كه]مو$", verb) is not None
            if waw:
                verb = verb[:-1]
            if len(verb) < 4:
                continue
            for r in self.lookup(verb):
                last = r.suffix.split("+")[-1].partition("/")[2]
                if (
                    r.pos != "verb"
                    or not last.startswith("XVSUFF_DO:")
                    or r.suffix.count("XVSUFF_DO") > 1
                ):
                    continue
                first, second = int(last.partition(":")[2][0]), int(person[0])
                if (
                    first > second
                    or first == second != 3
                    or (verb[-2:] in ("كم", "هم") and not waw)
                ):
                    continue
                stem = re.sub("\u0652?$", "ُو", r.vowelled, count=1) if waw else r.vowelled
                end = vowelled
                if end[0] == "ه" and stem.endswith((KASRA, KASRA + "ي")):
                    end = end.replace(DAMMA, KASRA, 1)
                suffix = f"{r.suffix}+{end}/XVSUFF_DO:{person}"
                out.append(replace(r, vowelled=stem + end, suffix=suffix, exact=True))
        return out

    def _participle(self, word: str) -> list[Reading]:
        """A participle the lexicon lacks, from its verb («مُستنهِض» from «استنهض»)."""
        m = re.search("^([وف]?)([بكل]?)(ال|(?<=ل)ل)?(.+)$", word)
        if not m:
            return []
        conj, prep, article, rest = (x or "" for x in m.groups())
        for c, p, a, body in (
            (conj, prep, article, rest),
            (conj, "", "", prep + article + rest),
            ("", "", "", word),
        ):
            tags = [c and f"{c}{FATHA}/CONJ", p and f"{p}/PREP", a and "ال/DET"]
            prefix = "+".join(t for t in tags if t)
            before = (c and c + FATHA) + _CLITIC_VOWELS.get(p, "")
            if a:
                before += "#" if p == "ل" else "ال#"
            for ending, vowelled in _NOUN_ENDINGS:
                stem = body.removesuffix(ending)
                if not body.endswith(ending) or len(stem) < 3:
                    continue
                out = [
                    replace(
                        verb,
                        vowelled=_joined(before + text + vowelled),
                        prefix=prefix,
                        suffix=vowelled and vowelled + "/NSUFF",
                        lemma=lemma,
                        pos="adj",
                        features="ms",
                        exact=True,
                    )
                    for verb, text, lemma in self._participle_stems(stem, ending)
                ]
                if out:
                    return out
        return []

    def _verbs(self, word: str, tense: str) -> list[Reading]:
        return [
            r
            for r in self.lookup(word)
            if r.pos == "verb"
            and r.features[0] == tense
            and not re.search("CONJ|PART|PREP|DO:", r.prefix + r.suffix)
        ]

    def _participle_stems(self, stem: str, ending: str) -> list[tuple[Reading, str, str]]:
        """(its verb, the participle's stem, its lemma), each lemma once."""
        found: dict[tuple[str, str], tuple[Reading, str, str]] = {}
        if stem[0] == "م":
            for tail in ("", "ي") if ending else ("",):
                if len(stem) + len(tail) <= 3:
                    continue
                for r in self._verbs("ي" + stem[1:] + tail, "i"):
                    if "IV3MS" not in r.prefix or not _FORM_2_TO_10.search(r.pattern):
                        continue
                    text = re.sub("^ي[\u064e\u064f]", "مُ", r.vowelled)
                    text = re.sub("[\u064b-\u0650\u0652]$", "", text)
                    if tail or text.endswith(("ي", "ى")):
                        if ending:
                            text = re.sub("[\u064e-\u0650]?[يى]$", "", text)
                    else:
                        vowel = KASRA if r.features[1] == "a" else FATHA
                        text = re.sub("[\u064e-\u0650]([ء-ي]\u0651?)$", vowel + r"\1", text)
                    lemma = text + ("ٍ" if tail else "")
                    found.setdefault((r.lemma, r.features[1]), (r, text, lemma))
        if len(stem) == 4 and stem[1] == "ا" and stem[0] != "ا" and ending != "ان":
            middle = "ا" if stem[2] == "ئ" else stem[2]
            for r in self._first_form(stem[0] + middle + stem[3]):
                text = f"{stem[0]}َا{stem[2]}ِ{stem[3]}"
                found.setdefault((r.lemma, "active"), (r, text, text))
        if len(stem) == 5 and stem[0] == "م" and stem[3] == "و":
            for r in self._first_form(stem[1] + stem[2] + stem[4]):
                text = f"مَ{stem[1]}ْ{stem[2]}ُو{stem[4]}"
                found.setdefault((r.lemma, "passive"), (r, text, text))
        return list(found.values())

    def _first_form(self, word: str) -> list[Reading]:
        return [
            r
            for r in self._verbs(word, "p")
            if _FORM_1.search(r.pattern) and r.features[1] == "a" and "3MS" in r.suffix
        ]


def _hamza_seats(word: str) -> list[str]:
    """``word`` as the lexicon may spell it: another seat for a hamza written alone."""
    seen = re.sub("ءا", "آ", word)
    seen = re.sub("^ء(?=[أإؤ])", "أ", seen).replace("اا", "ا")
    out: list[str] = []
    for w in (seen, word):
        out += [w, "أ" + w[1:]] if w.startswith("ء") else [w]
        if "ءو" in w:
            y = w.replace("ءو", "ؤو", 1)
            out.append(y + "ا" if y.endswith("و") else y)
        if w.endswith("ؤا"):
            out.append(re.sub("ا?ؤا$", "اء", w))
    return list(dict.fromkeys(out))
