"""Juthoor's words in the Arabic pack (Epic 52, story 52.4), on the data the release packs."""

from __future__ import annotations

import shutil
import tarfile
from pathlib import Path

import pytest

from maktaba_pipeline.language_packs.ar import ArabicPack
from maktaba_pipeline.language_packs.ar.juthoor import Juthoor
from maktaba_pipeline.language_packs.base import Known

from ..fixtures import DICTS, fake_analyser

DATA = Path(__file__).resolve().parents[4] / "tools/release/packs/data/juthoor-ar.tar.xz"


@pytest.fixture(scope="module")
def folder(tmp_path_factory: pytest.TempPathFactory) -> Path:
    out = tmp_path_factory.mktemp("lang.ar")
    for f in (DICTS / "ar").iterdir():
        shutil.copy2(f, out / f.name)
    with tarfile.open(DATA) as tar:
        tar.extractall(out / "juthoor", filter="data")
    return out


@pytest.fixture(scope="module")
def pack(folder: Path) -> ArabicPack:
    return ArabicPack(folder, analyse=fake_analyser({"يكتب"}))  # type: ignore[arg-type]


@pytest.fixture(scope="module")
def words(folder: Path) -> Juthoor:
    return Juthoor(folder / "juthoor")


@pytest.mark.parametrize(
    "word",
    [
        "اخشوشن",  # a rare classical form
        "وسيكتبونها",  # clitics on both sides
        "أعطيناكموه",  # two object pronouns
        "المستنهض",  # a participle made from its verb
        "حاسوبي",  # a nisba, or «my computer»
        "أنلزمكموها",  # the Quran's
    ],
)
def test_a_right_word_is_known(pack: ArabicPack, word: str) -> None:
    assert pack.known(word)[0] is Known.KNOWN


@pytest.mark.parametrize("word", ["أصتاذ", "المدرسه", "كتسبلمن", "شيئ", "مدرسةنا"])
def test_a_wrong_word_is_unknown(pack: ArabicPack, word: str) -> None:
    assert pack.known(word)[0] is Known.UNKNOWN


def test_the_explanation_is_the_lemma_and_part_of_speech(pack: ArabicPack) -> None:
    why = pack.known("اخشوشن")[1]
    assert why is not None and why.endswith("· verb")


def test_a_spoken_word_is_unsure_and_says_where(pack: ArabicPack) -> None:
    state, why = pack.known("بدناش")
    assert state is Known.UNSURE and why is not None and "LEV" in why


@pytest.mark.parametrize(
    ("wrong", "right"),
    [("أصتاذ", "أستاذ"), ("مدرسه", "مدرسة"), ("شيئ", "شيء"), ("مستشفا", "مستشفى")],
)
def test_the_right_word_is_suggested_first(pack: ArabicPack, wrong: str, right: str) -> None:
    assert pack.suggest(wrong, 3)[0] == right


def test_suggestions_are_words(words: Juthoor) -> None:
    got = words.near("أصتاذ", 5)
    assert got and len(got) == len(set(got)) and all(words.find(w) for w in got)


def test_without_the_analyser_nothing_is_unknown(folder: Path) -> None:
    pack = ArabicPack(folder)
    assert pack.known("المدرسة")[0] is Known.KNOWN
    assert pack.known("كتسبلمن")[0] is Known.UNSURE


def test_the_version_says_whether_the_words_are_there(pack: ArabicPack) -> None:
    plain = ArabicPack(DICTS / "ar", analyse=fake_analyser(set()))  # type: ignore[arg-type]
    assert "juthoor" in pack.version and "juthoor" not in plain.version
    assert plain.known("اخشوشن")[0] is Known.UNKNOWN
