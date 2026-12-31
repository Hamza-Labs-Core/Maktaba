"""The real pack ``tool.tinyasr`` (Epic 54 story 54.55) on the machine it was built for:
``MAKTABA_TEST_TINYASR_PACK`` names the unpacked pack and ``MAKTABA_TEST_TINYASR_CLIPS`` a
folder with the speech tests' public-domain clips as 16 kHz mono float32 (``ar.f32``,
``en.f32``). CI's tinyasr job runs it on each platform; elsewhere it is skipped."""

from __future__ import annotations

import asyncio
import os
import re
import subprocess
import sys
import textwrap
import time
import unicodedata
from collections.abc import Iterator
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

import numpy as np
import pytest

from maktaba_pipeline.stt import tinyasr

PACK = os.environ.get("MAKTABA_TEST_TINYASR_PACK", "")
CLIPS = Path(os.environ.get("MAKTABA_TEST_TINYASR_CLIPS", "."))
ASSETS = Path(__file__).resolve().parents[2] / "src/maktaba_pipeline/stt/assets"

pytestmark = pytest.mark.skipif(not PACK, reason="MAKTABA_TEST_TINYASR_PACK names no pack")


@pytest.fixture(autouse=True)
def installed(tmp_path: Path, monkeypatch: pytest.MonkeyPatch) -> Iterator[None]:
    """The pack as an installed one: ``<components>/tool.tinyasr/<version>``."""
    import shutil

    home = tmp_path / tinyasr.PACK
    shutil.copytree(PACK, home / "1.0")
    (home / "current").write_text("1.0\n")
    monkeypatch.setenv("MAKTABA_COMPONENTS_DIR", str(tmp_path))
    with ThreadPoolExecutor(1) as pool:  # its thread ends with the test
        monkeypatch.setattr(tinyasr, "_POOL", pool)
        yield


def clip(name: str) -> np.ndarray:
    return np.fromfile(CLIPS / f"{name}.f32", "<f4")


def plain(text: str) -> list[str]:
    """The words, without vowel marks, punctuation and the spellings of alef."""
    text = "".join(c for c in unicodedata.normalize("NFD", text) if unicodedata.category(c) != "Mn")
    return re.sub(r"[^\w\s]", " ", text).split()


def wrong(ref: list[str], got: list[str]) -> int:
    row = list(range(len(got) + 1))
    for i, r in enumerate(ref, 1):
        prev, row[0] = row[0], i
        for j, g in enumerate(got, 1):
            prev, row[j] = row[j], min(row[j] + 1, row[j - 1] + 1, prev + (r != g))
    return row[-1]


def test_it_writes_the_arabic_clip_down() -> None:
    audio = clip("ar")
    t0 = time.monotonic()
    got = asyncio.run(tinyasr.transcribe(audio, n_threads=tinyasr.threads()))
    took = time.monotonic() - t0
    ref = plain((ASSETS / "ar.txt").read_text(encoding="utf-8"))
    rate = wrong(ref, plain(" ".join(s.text for s in got.sentences))) / len(ref)
    print(f"tinyasr: {got.audio_sec:.0f} s heard in {took:.1f} s, {rate:.0%} of the words wrong")  # noqa: T201
    assert rate <= 0.15
    assert got.language == "ar"
    # faster than the sound, with its start and the language question in it
    assert took < got.audio_sec
    words = [w for s in got.sentences for w in s.words or []]
    assert all(0 <= w.start < w.end <= got.audio_sec + 0.5 for w in words)
    assert all(a.start <= b.start for a, b in zip(words, words[1:], strict=False))


def test_it_leaves_the_english_clip_to_whisper() -> None:
    with pytest.raises(tinyasr.NotArabic):
        asyncio.run(tinyasr.transcribe(clip("en"), n_threads=tinyasr.threads()))


def test_a_stretch_is_heard_on_the_files_clock() -> None:
    audio = clip("ar")
    n = audio.size / 16000
    (got,) = tinyasr.hear(audio, [(n / 2, n)])
    assert got and all(n / 2 <= w.start < w.end <= n + 0.5 for w in got)


@pytest.mark.skipif(sys.platform == "win32", reason="the launcher applies the sandbox there")
def test_it_runs_inside_the_plugin_runners_sandbox(tmp_path: Path) -> None:
    """The transcription runner may run the pack's program and read its models, and still
    starts nothing else."""
    probe = textwrap.dedent(
        """
        import subprocess, sys
        import numpy as np
        from maktaba_pipeline.stt import tinyasr
        from maktaba_plugin_runner import sandbox
        audio = np.fromfile(sys.argv[1], "<f4")
        tool = sandbox.tool_path("tinyasr")
        policy = sandbox.Policy(read=[sys.argv[2]], exec=[tool], run_dir=sys.argv[3])
        try:
            print("sandbox", sandbox.apply(policy).level)
        except sandbox.SandboxUnavailable as exc:
            print("sandbox unavailable", exc.step)
            sys.exit()
        print("words", len(tinyasr.hear(audio, [(0, 10)])[0]))
        try:
            subprocess.run(["/bin/sh", "-c", "true"], check=True)
            print("shell ran")
        except OSError:
            print("shell refused")
        """
    )
    run = tmp_path / "run"
    run.mkdir()
    out = subprocess.run(
        [sys.executable, "-c", probe, str(CLIPS.resolve() / "ar.f32"),
         str((tmp_path / tinyasr.PACK).resolve()), str(run.resolve())],
        capture_output=True, text=True, timeout=120,
    )  # fmt: skip
    assert out.returncode == 0, out.stderr
    if "unavailable" in out.stdout:
        pytest.skip(out.stdout.strip())
    assert int(out.stdout.split("words ")[1].split()[0]) > 5
    if "sandbox full" in out.stdout:
        assert "shell refused" in out.stdout
