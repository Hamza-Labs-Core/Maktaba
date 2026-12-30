"""The Camel Morph lookup of Juthoor's words: the readings the lexicon's tables leave out."""

from __future__ import annotations

import pytest

from maktaba_pipeline.language_packs.ar.juthoor.morph import Morph, bare

from ..fixtures import arabic_with_juthoor


@pytest.fixture(scope="module")
def morph(tmp_path_factory: pytest.TempPathFactory) -> Morph:
    return Morph(arabic_with_juthoor(tmp_path_factory.mktemp("lang.ar")) / "juthoor" / "morph")


def test_marks_come_off() -> None:
    assert bare("كِتَـابٌ") == "كتاب"


@pytest.mark.parametrize(
    ("word", "pos"),
    [
        ("وسيكتبونها", "verb"),  # the lexicon's own
        ("أعطيناكموه", "verb"),  # two object pronouns
        ("المستنهض", "adj"),  # a participle made from its verb
        ("ليكتبن", "verb"),  # the emphatic «لَ»
    ],
)
def test_a_reading_spells_its_word(morph: Morph, word: str, pos: str) -> None:
    got = [r for r in morph.readings(word) if r.exact]
    assert pos in {r.pos for r in got}
    assert any(bare(r.vowelled) == word for r in got)


def test_another_spelling_is_not_exact(morph: Morph) -> None:
    got = morph.readings("المدرسه")
    assert any(bare(r.vowelled) == "المدرسة" and not r.exact for r in got)


def test_nonsense_has_no_reading(morph: Morph) -> None:
    assert morph.readings("كتسبلمن") == []
