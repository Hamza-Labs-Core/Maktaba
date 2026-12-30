"""Juthoor's words on their own (Epic 52, story 52.4), on the data the release packs."""

from __future__ import annotations

import pytest

from maktaba_pipeline.language_packs.ar.juthoor import Juthoor

from ..fixtures import arabic_with_juthoor


@pytest.fixture(scope="module")
def words(tmp_path_factory: pytest.TempPathFactory) -> Juthoor:
    return Juthoor(arabic_with_juthoor(tmp_path_factory.mktemp("lang.ar")) / "juthoor")


@pytest.mark.parametrize(
    "word",
    [
        "اخشوشن",  # a rare classical form
        "وسيكتبونها",  # clitics on both sides
        "حاسوبي",  # a nisba, or «my computer»
        "أنلزمكموها",  # the Quran's
    ],
)
def test_a_right_word_is_found(words: Juthoor, word: str) -> None:
    found = words.find(word)
    assert found is not None and not found.places


@pytest.mark.parametrize("word", ["أصتاذ", "المدرسه", "كتسبلمن", "شيئ", "مدرسةنا"])
def test_a_wrong_word_is_not(words: Juthoor, word: str) -> None:
    assert words.find(word) is None


def test_a_spoken_word_has_its_places(words: Juthoor) -> None:
    found = words.find("بدناش")
    assert found is not None and "LEV" in found.places


def test_a_letter_that_sounds_alike_is_the_nearest(words: Juthoor) -> None:
    got = words.near("أصتاذ", 5)
    assert got[0] == "أستاذ" and len(got) == len(set(got))
    assert all(words.find(w) for w in got)
