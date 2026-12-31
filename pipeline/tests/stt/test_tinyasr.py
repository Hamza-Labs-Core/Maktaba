"""The light Arabic listener (Epic 54 story 54.55) against a stand-in for its program, which
answers from a script: what is asked, what comes back, and how each end of it is told. The
real program and models are heard by test_tinyasr_pack.py."""

from __future__ import annotations

import asyncio
import json
import math
import os
import re
import sys
import textwrap
import time
from collections.abc import Iterator
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path
from typing import Any

import numpy as np
import pytest

from maktaba_pipeline.stt import tinyasr
from maktaba_pipeline.stt.settings import SAMPLE_RATE, Word

ROOT = Path(__file__).resolve().parents[3]
needs_script = pytest.mark.skipif(
    sys.platform == "win32", reason="the stand-in is a script, which Windows does not start"
)

PROGRAM = textwrap.dedent(
    """\
    #!{python}
    # stands in for maktaba-tinyasr: --model names a JSON file with its answers
    import json, os, struct, sys, time
    args = dict(zip(sys.argv[1::2], sys.argv[2::2]))
    path = args["--model"]
    script = json.load(open(path))
    log = open(path + ".log", "a")
    def note(*what):
        log.write(json.dumps(what) + "\\n")
        log.flush()
    def say(doc):
        print(json.dumps(doc), flush=True)
    note("start", os.getpid(), args)
    if script.get("start") == "hangs":
        print("reading the model", file=sys.stderr, flush=True)
        time.sleep(600)
    if script.get("start") == "fails":
        sys.exit("the model did not load")
    say({{"ready": 10}})
    languages = script.get("languages", [["ar", 0.9]])
    while head := sys.stdin.buffer.read(4):
        n = struct.unpack("<I", head)[0]
        ask, n = n >> 31, n & 0x7FFFFFFF
        got = len(sys.stdin.buffer.read(4 * n)) // 4
        note("ask" if ask else "hear", got)
        if ask:
            lang = languages.pop(0) if len(languages) > 1 else languages[0]
            say({{"language": lang and lang[0], "p": lang and lang[1]}})
            continue
        if script.get("hear") == "dies":
            sys.exit("a fault of its own")
        if script.get("hear") == "hangs":
            time.sleep(600)
        for at, words in script.get("lines", []):
            say({{"words": words, "at": at}})
        say({{"end": got / 16000}})
    """
)


class Fake:
    def __init__(self, base: Path) -> None:
        self.dir = base / tinyasr.PACK / "1.0" / "tinyasr"
        self.dir.mkdir(parents=True)
        (base / tinyasr.PACK / "current").write_text("1.0\n")
        program = self.dir / "maktaba-tinyasr"
        program.write_text(PROGRAM.format(python=sys.executable))
        program.chmod(0o755)
        for name in ("silero_vad.onnx", "tinylid.bin"):
            (self.dir / name).write_bytes(b"")
        self.answers()

    def answers(self, **script: Any) -> None:
        (self.dir / "ar.tzf").write_text(json.dumps(script))

    def log(self) -> list[list[Any]]:
        f = self.dir / "ar.tzf.log"
        return [json.loads(x) for x in f.read_text().splitlines()] if f.exists() else []

    def running(self) -> list[int]:
        """The programs it started that still run."""
        import psutil

        pids = [int(x[1]) for x in self.log() if x[0] == "start"]
        return [p for p in pids if psutil.pid_exists(p)]


@pytest.fixture
def fake(tmp_path: Path, monkeypatch: pytest.MonkeyPatch) -> Iterator[Fake]:
    monkeypatch.setenv("MAKTABA_COMPONENTS_DIR", str(tmp_path / "packs"))
    with ThreadPoolExecutor(tinyasr.FILES) as pool:  # its threads end with the test
        monkeypatch.setattr(tinyasr, "_POOL", pool)
        yield Fake(tmp_path / "packs")


def sound(seconds: float) -> np.ndarray:
    return np.zeros(int(seconds * SAMPLE_RATE), np.float32)


LINES = [
    [3.0, [[0.1, 0.5, "قال", False], [0.5, 0.9, "الفيلسوف", False], [0.9, 0.95, ":", True]]],
    [6.0, [[2.0, 2.4, "نعم.", False]]],
]


def test_it_is_here_only_with_its_whole_pack(fake: Fake, monkeypatch: pytest.MonkeyPatch) -> None:
    if sys.platform != "win32":
        found = tinyasr.files()
        assert found is not None and found.program == fake.dir / "maktaba-tinyasr"
        assert tinyasr.unavailable() is None
        found.program.chmod(0o644)
        assert tinyasr.files() is None
        found.program.chmod(0o755)
    (fake.dir / "tinylid.bin").unlink()
    assert tinyasr.files() is None
    assert "tool.tinyasr" in str(tinyasr.unavailable())
    monkeypatch.delenv("MAKTABA_COMPONENTS_DIR")
    assert tinyasr.files() is None
    with pytest.raises(tinyasr.EngineFailed, match="not installed"):
        tinyasr.hear(sound(1), [(0, 1)])


def test_arabic_is_told_by_its_tags() -> None:
    for tag in ("ar", "AR", "ara", "ar-EG", "ar_SA", "arz", "arb"):
        assert tinyasr.is_arabic(tag), tag
    for other in (None, "", "und", "en", "fa", "arg", "arc", "tr-TR"):
        assert not tinyasr.is_arabic(other), other


def test_its_threads_stay_few(monkeypatch: pytest.MonkeyPatch) -> None:
    monkeypatch.setattr(os, "cpu_count", lambda: 32)
    assert [tinyasr.threads(n) for n in (0, 1, 3, 64)] == [4, 1, 3, 4]
    monkeypatch.setattr(os, "cpu_count", lambda: 1)
    assert tinyasr.threads() == 1


@needs_script
@pytest.mark.asyncio
async def test_a_file_becomes_a_transcript(fake: Fake) -> None:
    fake.answers(lines=LINES)
    got = await tinyasr.transcribe(sound(6), n_threads=3)
    assert [(s.start, s.end, s.text) for s in got.sentences] == [
        (0.1, 0.95, "قال الفيلسوف:"),
        (2.0, 2.4, "نعم."),
    ]
    # it gives no probability: none is made up
    assert all(math.isnan(s.avg_logprob) for s in got.sentences)
    assert got.sentences[0].words is not None
    assert [w.prob for w in got.sentences[0].words] == [None, None]
    assert (got.backend, got.model) == ("tinyasr", tinyasr.MODEL)
    assert (got.language, got.detected_language, got.audio_sec) == ("ar", "ar", 6.0)
    assert got.backend_version == "tinyasr-10"
    log = fake.log()
    assert log[0][2]["--threads"] == "3" and log[0][2]["--lang"] == "ar"
    assert [x[1] for x in log[1:]] == [96000, 96000]  # the question, then the whole file
    assert fake.running() == []


@needs_script
@pytest.mark.parametrize(
    ("languages", "arabic", "told"),
    [
        ([["ar", 0.98]] * 3, True, "ar"),
        # a foreign opening, or a quotation, does not make a lecture foreign
        ([["en", 0.95], ["ar", 0.9], ["ar", 0.9]], True, "ar"),
        ([None, None, ["ar", 0.6]], True, "ar"),
        # as much of one as of the other: not surely Arabic
        ([["en", 0.95], None, ["ar", 0.6]], False, None),
        # an Arabic recitation does not make a foreign lecture Arabic
        ([["ar", 0.95], ["en", 0.9], ["en", 0.9]], False, "en"),
        ([["tr", 0.9]] * 3, False, "tr"),
        # nothing sure: not for an engine that hears Arabic only
        ([["ar", 0.3]] * 3, False, None),
        ([None, None, None], False, None),
    ],
)
@pytest.mark.asyncio
async def test_only_speech_surely_arabic_is_heard(
    fake: Fake, languages: list[Any], arabic: bool, told: str | None
) -> None:
    fake.answers(languages=languages, lines=LINES)
    if arabic:
        assert (await tinyasr.transcribe(sound(600))).language == "ar"
    else:
        with pytest.raises(tinyasr.NotArabic) as e:
            await tinyasr.transcribe(sound(600))
        assert e.value.language == told
    log = fake.log()
    assert [x for x in log if x[0] == "ask"] == [["ask", 60 * SAMPLE_RATE]] * 3
    assert len([x for x in log if x[0] == "hear"]) == (1 if arabic else 0)
    assert fake.running() == []


@needs_script
@pytest.mark.asyncio
async def test_its_own_fault_is_told_with_what_it_said(fake: Fake) -> None:
    fake.answers(hear="dies")
    with pytest.raises(tinyasr.EngineFailed, match="a fault of its own"):
        await tinyasr.transcribe(sound(6))
    fake.answers(start="fails")
    with pytest.raises(tinyasr.EngineFailed, match="did not load"):
        await tinyasr.transcribe(sound(6))
    assert fake.running() == []


class Cancelled(Exception):
    pass


@needs_script
@pytest.mark.asyncio
async def test_a_stopped_job_ends_the_program_at_once(fake: Fake) -> None:
    fake.answers(hear="hangs")

    async def tick(at: float) -> None:
        if any(x[0] == "hear" for x in fake.log()):
            assert len(fake.running()) == 1
            raise Cancelled

    t0 = time.monotonic()
    with pytest.raises(Cancelled):
        await tinyasr.transcribe(sound(6), tick=tick, every=0.05)
    assert time.monotonic() - t0 < 30
    assert fake.running() == []


@needs_script
@pytest.mark.asyncio
async def test_a_program_that_says_nothing_is_ended(
    fake: Fake, monkeypatch: pytest.MonkeyPatch
) -> None:
    monkeypatch.setattr(tinyasr, "STALL_S", 0.3)
    fake.answers(hear="hangs")
    with pytest.raises(tinyasr.EngineFailed, match="said nothing"):
        await tinyasr.transcribe(sound(6), every=0.05)
    assert fake.running() == []


@needs_script
def test_stretches_keep_the_files_clock_and_share_one_program(fake: Fake) -> None:
    fake.answers(lines=[[1.0, [[0.25, 0.25, "نعم", False]]]])
    got = tinyasr.hear(sound(30), [(4.0, 6.0), (29.0, 40.0), (50.0, 60.0)], n_threads=2)
    # a word takes some time, on the file's own clock; a stretch past the end holds nothing
    assert got == [[Word(4.25, 4.27, "نعم")], [Word(29.25, 29.27, "نعم")], []]
    log = fake.log()
    assert [x[0] for x in log] == ["start", "hear", "hear"]
    assert [x[1] for x in log[1:]] == [2 * SAMPLE_RATE, SAMPLE_RATE]
    assert fake.running() == []


@needs_script
@pytest.mark.parametrize("stuck", [{"hear": "hangs"}, {"start": "hangs"}])
def test_a_program_stuck_on_a_stretch_is_ended(fake: Fake, stuck: dict[str, str]) -> None:
    """The second listen holds its turn on the GPU while it asks."""
    fake.answers(**stuck)
    with pytest.raises(tinyasr.EngineFailed, match="said nothing"):
        tinyasr.hear(sound(6), [(0.0, 6.0)], stall_s=0.3)
    assert fake.running() == []
    if "start" in stuck:  # what it said last is told
        fake.answers(**stuck)
        with pytest.raises(tinyasr.EngineFailed, match="said nothing.*reading the model"):
            tinyasr.hear(sound(6), [(0.0, 6.0)], stall_s=2.0)
    fake.answers(hear="dies")
    with pytest.raises(tinyasr.EngineFailed, match="a fault of its own"):
        tinyasr.hear(sound(6), [(0.0, 6.0)])


def test_words_are_cut_into_sentences() -> None:
    def w(a: float, b: float, text: str) -> Word:
        return Word(a, b, text)

    cut = tinyasr.sentences(
        [w(0, 1, "واحد"), w(1, 2, "اثنان؟"), w(2, 3, "ثلاثة"), w(4.5, 5, "أربعة")]
    )
    assert [s.text for s in cut] == ["واحد اثنان؟", "ثلاثة", "أربعة"]
    # with no punctuation and no pause, one is still never long
    run = tinyasr.sentences([w(i, i + 1, f"ك{i}") for i in range(100)])
    assert max(s.end - s.start for s in run) <= 20
    assert " ".join(s.text for s in run) == " ".join(f"ك{i}" for i in range(100))
    soft = tinyasr.sentences([w(i, i + 1, f"ك{i}" + ("،" if i == 11 else "")) for i in range(15)])
    assert [len(s.text.split()) for s in soft] == [12, 3]
    assert tinyasr.sentences([]) == []


def test_a_transcript_names_the_model_the_pack_pins() -> None:
    pins = (ROOT / "tools/release/packs/pins.env").read_text()
    url = re.search(r"^TINYASR_MODELS_URL=\S+/resolve/([0-9a-f]{40})/models$", pins, re.M)
    assert url is not None
    assert tinyasr.MODEL.endswith("@" + url[1][:12])


@needs_script
def test_the_runner_may_run_the_packs_program_and_no_other(
    fake: Fake, tmp_path: Path, monkeypatch: pytest.MonkeyPatch
) -> None:
    """The transcription runner's sandbox (story 54.23): the pack's program is the tool, never
    one of that name on PATH, nor one that a link in the pack leads to."""
    from maktaba_plugin_runner import sandbox

    stray = tmp_path / "bin" / "tinyasr"
    stray.parent.mkdir()
    stray.write_text("#!/bin/sh\n")
    stray.chmod(0o755)
    monkeypatch.setenv("PATH", str(stray.parent))
    assert sandbox.tool_path("tinyasr") == os.path.realpath(fake.dir / "maktaba-tinyasr")
    program = fake.dir / "maktaba-tinyasr"
    program.unlink()
    assert sandbox.tool_path("tinyasr") is None
    program.symlink_to(stray)
    assert sandbox.tool_path("tinyasr") is None


@needs_script
@pytest.mark.asyncio
async def test_a_program_stuck_while_it_loads_is_ended(
    fake: Fake, monkeypatch: pytest.MonkeyPatch
) -> None:
    fake.answers(start="hangs")

    async def tick(at: float) -> None:
        if fake.running():
            raise Cancelled

    with pytest.raises(Cancelled):
        await tinyasr.transcribe(sound(6), tick=tick, every=0.05)
    assert fake.running() == []
    monkeypatch.setattr(tinyasr, "STALL_S", 0.3)
    with pytest.raises(tinyasr.EngineFailed, match="said nothing"):
        await tinyasr.transcribe(sound(6), every=0.05)
    assert fake.running() == []


@needs_script
@pytest.mark.asyncio
async def test_a_file_past_the_limit_waits_and_can_be_stopped_while_it_does(
    fake: Fake, monkeypatch: pytest.MonkeyPatch
) -> None:
    pool = ThreadPoolExecutor(1)
    monkeypatch.setattr(tinyasr, "_POOL", pool)
    fake.answers(hear="hangs")
    stop_first = False

    async def first(at: float) -> None:
        if stop_first:
            raise Cancelled

    async def second(at: float) -> None:
        raise Cancelled

    one = asyncio.create_task(tinyasr.transcribe(sound(6), tick=first, every=0.05))
    while not any(x[0] == "hear" for x in fake.log()):
        await asyncio.sleep(0.05)
    # the second waits for its turn: no program of its own, and a cancel reaches it
    with pytest.raises(Cancelled):
        await tinyasr.transcribe(sound(6), tick=second, every=0.2)
    assert len(fake.running()) == 1 and not one.done()
    stop_first = True
    with pytest.raises(Cancelled):
        await one
    assert [x[0] for x in fake.log()].count("start") == 1 and fake.running() == []
    fake.answers(lines=LINES)  # the turn was given back
    assert (await tinyasr.transcribe(sound(6))).sentences
    pool.shutdown()


def test_few_files_are_heard_at_once() -> None:
    assert 1 <= tinyasr.FILES <= 2


@pytest.mark.asyncio
async def test_the_packs_are_read_only_and_a_new_one_restarts_the_runner(
    fake: Fake, tmp_path: Path, monkeypatch: pytest.MonkeyPatch
) -> None:
    """The runner may start the pack's program, so it must not be able to change it; and a
    sandbox built from another version's folders refuses the new program."""
    from maktaba_pipeline.plugins import native
    from maktaba_plugin_runner import sandbox

    for k, d in {
        "HOME": "home", "MAKTABA_MODELS_DIR": "models", "MAKTABA_RUNNER_DIR": "runners",
    }.items():  # fmt: skip
        monkeypatch.setenv(k, str(tmp_path / d))
    home = tmp_path / "packs" / tinyasr.PACK
    program = Path(os.path.realpath(fake.dir / "maktaba-tinyasr"))
    other = tmp_path / "packs" / "tool.ffmpeg" / "ffmpeg"
    tools = {"tinyasr": str(program), "ffmpeg": str(other)}
    monkeypatch.setattr(sandbox, "tool_path", tools.get)

    async def seen() -> tuple[dict[str, str], str]:
        """What a runner reads, as the worker writes it (a database with no library)."""
        digest = await native.write_areas(object())
        written = json.loads((tmp_path / "runners" / native.AREAS_FILE).read_text())
        assert written["digest"] == digest
        return written["areas"], digest

    def policy(areas: dict[str, str]) -> sandbox.Policy:
        trusted: list[dict[str, object]] = [
            {"files": {"read": ["models"], "write": ["models"]}, "exec": ["ffmpeg", "tinyasr"]}
        ]
        return sandbox.policy_for(trusted, areas=areas, api_socket="", own_socket="", run_dir="")

    areas, first = await seen()
    p = policy(areas)
    assert p.exec == sorted(tools.values())
    assert os.path.realpath(home) in p.read and os.path.realpath(tmp_path / "models") in p.write
    assert not [w for w in p.write if str(program).startswith(w)]
    # were it ever in a folder the group writes (a setting), it is not started at all; a tool
    # its stages cannot do without still is
    assert policy({"models": os.path.realpath(tmp_path)}).exec == [str(other)]

    # the same version again, in a folder made anew
    fake.dir.parent.rename(home / "old")
    (home / "1.0").mkdir()
    again = (await seen())[1]
    assert again != first
    (home / "2.0").mkdir()
    (home / "current").write_text("2.0\n")
    areas, updated = await seen()
    assert updated != again and os.path.realpath(home / "2.0") in areas["models"].split(";")
