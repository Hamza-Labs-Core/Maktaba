"""The generic Hunspell pack (Epic 52, story 52.3) over small fixture dictionaries."""

from __future__ import annotations

from pathlib import Path

import pytest

from maktaba_pipeline.language_packs.base import Known
from maktaba_pipeline.language_packs.hunspell import HunspellPack
from maktaba_pipeline.language_packs.hunspell_reader import Dictionary, load

from .fixtures import DICTS


def test_a_french_misspelling_is_unknown_with_a_suggestion() -> None:
    fr = HunspellPack("fr", DICTS / "fr")
    assert fr.known("bonjoru")[0] is Known.UNKNOWN
    assert "bonjour" in fr.suggest("bonjoru", 3)
    assert fr.known("bonjoru") == fr.known("bonjoru")  # the same answer twice
    assert fr.known("mondes")[0] is Known.KNOWN  # a suffix rule
    assert fr.known("aujourd'hui")[0] is Known.KNOWN


def test_wordchars_join_words() -> None:
    fr = HunspellPack("fr", DICTS / "fr")
    assert [t.text for t in fr.tokens("aujourd'hui c'est-à-dire")] == [
        "aujourd'hui",
        "c'est-à-dire",
    ]


def test_german_and_turkish_affixes() -> None:
    de = HunspellPack("de", DICTS / "de")
    assert de.known("Hause")[0] is Known.KNOWN and de.known("Häuserx")[0] is Known.UNKNOWN
    tr = HunspellPack("tr", DICTS / "tr")
    assert tr.known("kitaplar")[0] is Known.KNOWN and tr.known("evler")[0] is Known.KNOWN
    assert tr.known("kitapler")[0] is Known.UNKNOWN


def test_a_capitalised_unknown_mid_sentence_is_unsure() -> None:
    fr = HunspellPack("fr", DICTS / "fr")
    assert fr.known_at("Dupont", True)[0] is Known.UNSURE
    assert fr.known_at("Dupont", False)[0] is Known.UNKNOWN


def test_rep_and_one_edit_suggestions_are_in_a_fixed_order() -> None:
    d = load(DICTS / "en" / "en_US.aff", DICTS / "en" / "en_US.dic")
    assert d.suggest("teh", 3)[0] == "the"
    assert d.suggest("teh", 3) == d.suggest("teh", 3)


def _load(folder: Path, aff: str, dic: str) -> Dictionary:
    (folder / "x.aff").write_text(aff, encoding="utf-8")
    (folder / "x.dic").write_text(dic, encoding="utf-8")
    return load(folder / "x.aff", folder / "x.dic")


#: as Ayaspell is written: numbered sets of flags, harakat that do not count, and suffixes
#: that bring the flags of the prefixes and suffixes that may go with them
AYASPELL = """\
FLAG long
AF 4
AF PaSa # 1
AF Pa # 2
AF PbSb # 3
AF Sa # 4
SET UTF-8
IGNORE \u064b\u064c\u064d\u064e\u064f\u0650\u0651\u0652
PFX Pa Y 1
PFX Pa 0 ال .
PFX Pb Y 1
PFX Pb 0 ب .
SFX Sa Y 1
SFX Sa ة ات/3 ة
SFX Sb Y 1
SFX Sb 0 هم .
"""


@pytest.fixture
def ayaspell(tmp_path: Path) -> Dictionary:
    return _load(tmp_path, AYASPELL, "3\nمُدَرِّسة/1\nوقت/2\nساعة/4\n")


@pytest.mark.parametrize(
    "word",
    [
        "الوقت",  # a prefix, by the number of its set
        "ساعات",  # a suffix
        "المدرسة",  # the entry's harakat do not count
        "مُدَرِّسَات",  # nor the word's
        "بساعات",  # a prefix the suffix brings
        "ساعاتهم",  # a suffix on a suffix
        "بساعاتهم",  # all three
        "المدرسات",  # both from the stem
    ],
)
def test_numbered_flags_and_the_affixes_an_affix_brings(ayaspell: Dictionary, word: str) -> None:
    assert ayaspell.lookup(word)


@pytest.mark.parametrize("word", ["الساعة", "وقتهم", "ساعةهم", "بوقت", "الساعات"])
def test_an_affix_nothing_allows_is_refused(ayaspell: Dictionary, word: str) -> None:
    assert not ayaspell.lookup(word)


def test_a_circumfix_needs_both_ends(tmp_path: Path) -> None:
    aff = """\
SET UTF-8
CIRCUMFIX X
NEEDAFFIX N
PFX A Y 1
PFX A 0 ge/X .
SFX B Y 2
SFX B 0 t/X .
SFX B 0 s .
SFX C Y 1
SFX C 0 q/N .
"""
    d = _load(tmp_path, aff, "1\nspiel/ABC\n")
    assert d.lookup("gespielt") and d.lookup("spiels")
    assert not any(map(d.lookup, ["gespiel", "spielt", "gespiels", "spielq"]))
