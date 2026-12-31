"""TinyASR: a light Arabic listener that runs on the CPU (Epic 54, story 54.55).

The engine is a program (``native/tinyasr``), shipped with its models as the pack
``tool.tinyasr`` and run as a child of the process that transcribes: it aborts on a fault of
its own, which must end one file's hearing and not the worker, and its memory (about 150 MB)
goes when it ends. The pack is checked against the release's signed index when it is
installed, and the pack's recipe checks each model against its pinned SHA-256.

Two uses:

- :func:`transcribe`: a whole file, as a :class:`~.settings.Transcript` in Whisper's place.
  It hears Arabic only, so it first asks which language is spoken (:func:`spoken`) and raises
  :class:`NotArabic` unless it is surely Arabic: the caller gives that file to Whisper;
- :func:`hear`: some stretches of a file, as their words with times on the file's clock, for
  the second listen, which asks where Whisper and Cohere disagree (:mod:`.refine`).

The engine gives no probabilities: a word's is None and a sentence's confidence unknown.
"""

from __future__ import annotations

import asyncio
import contextlib
import json
import math
import os
import re
import struct
import subprocess
import sys
import threading
import time
from collections.abc import Callable, Sequence
from concurrent.futures import ThreadPoolExecutor
from dataclasses import dataclass
from pathlib import Path
from types import TracebackType
from typing import TYPE_CHECKING, Any

from ..components.packs import pack_dir
from .settings import SAMPLE_RATE, Sentence, Transcript, Word

if TYPE_CHECKING:
    import numpy as np

__all__ = [
    "BACKEND",
    "COMPONENT",
    "MODEL",
    "PACK",
    "EngineFailed",
    "Files",
    "Listener",
    "NotArabic",
    "files",
    "hear",
    "is_arabic",
    "sentences",
    "spoken",
    "threads",
    "transcribe",
    "unavailable",
]

#: the component (and so the plugin's switch) and the pack with the program and its models
COMPONENT = "transcription.tinyasr"
PACK = "tool.tinyasr"
#: what a transcript records (``transcripts.backend``, ``transcripts.model``): the model's
#: repo at the commit the pack's recipe pins (tools/release/packs/pins.env)
BACKEND = "tinyasr"
MODEL = "TelegramMessenger/TinyASR/ar@0b8ad96c026b"

#: the language it is asked to hear
LANGUAGE = "ar"
#: how sure the language guess must be before it counts (as Whisper's, ``batched``)
LANGUAGE_MIN_PROB = 0.5
#: how much of the file each language question hears (s)
ASK_S = 60.0
#: no answer for this long: the program is stuck, and is ended (s)
STALL_S = 600.0
#: ...and where the second listen waits for it, holding its turn on the GPU: a stretch is at
#: most half a minute of sound, about a third of a second's work (s)
HEAR_STALL_S = 60.0
#: how many files it hears at once in a process: a worker with no GPU still has many
#: transcribe jobs open, and each program takes its threads and about 150 MB
FILES = max(1, min(2, (os.cpu_count() or 2) // 4))
#: the threads that wait on a program: its own, so a long file holds none of the pool the
#: file reads share, and the files past FILES wait for their turn here
_POOL = ThreadPoolExecutor(FILES, thread_name_prefix="tinyasr")

_ASK = 1 << 31
_CHUNK = 10 * SAMPLE_RATE


class EngineFailed(RuntimeError):
    """The program is not here, did not start, ended early or said nothing for too long."""


class NotArabic(Exception):
    """The file's speech is not known to be Arabic: it is in another ``language``, or (None)
    nobody speaks or the guess is not sure. Not for this engine."""

    def __init__(self, language: str | None) -> None:
        super().__init__(f"the speech is {language or 'in no language it is sure of'}")
        self.language = language


@dataclass(frozen=True, slots=True)
class Files:
    program: Path
    model: Path
    vad: Path
    lid: Path


def files() -> Files | None:
    """The installed pack's files, or None while one is missing."""
    d = pack_dir(PACK)
    if d is None:
        return None
    d = d / "tinyasr"
    f = Files(
        d / ("maktaba-tinyasr.exe" if sys.platform == "win32" else "maktaba-tinyasr"),
        d / "ar.tzf",
        d / "silero_vad.onnx",
        d / "tinylid.bin",
    )
    whole = all(p.is_file() for p in (f.program, f.model, f.vad, f.lid))
    return f if whole and os.access(f.program, os.X_OK) else None


def unavailable() -> str | None:
    """Why this machine cannot run it, or None."""
    return None if files() is not None else f"{PACK} is not installed"


def is_arabic(language: str | None) -> bool:
    """Whether a language tag (``ar``, ``ara``, ``ar-EG``, ``arz``) names Arabic."""
    tag = re.split(r"[-_]", (language or "").strip().casefold())[0]
    # ISO 639-3's codes of spoken Arabic, as some files tag their audio
    return tag in {
        "ar", "ara", "arabic", "arb", "arz", "apc", "ajp", "acm", "afb", "ars", "acw", "ary",
        "arq", "aeb", "ayl", "apd", "ayn",
    }  # fmt: skip


def threads(configured: int = 0) -> int:
    """How many threads it runs on: the machine's transcription threads, else half its CPUs,
    and never more than 4 (its steps are too small to share among more)."""
    return max(1, min(4, configured or (os.cpu_count() or 2) // 2))


class Listener:
    """The running program. One stretch at a time, from one thread; :meth:`stop` from any."""

    def __init__(
        self,
        n_threads: int = 1,
        found: Files | None = None,
        started: Callable[[Listener], None] | None = None,
    ) -> None:
        """Start it and wait until its models are loaded. ``started`` is given it before that
        wait, so another thread can end a program that never becomes ready."""
        f = found or files()
        if f is None:
            raise EngineFailed(f"{PACK} is not installed")
        cmd = [
            str(f.program), "--model", str(f.model), "--vad", str(f.vad), "--lid", str(f.lid),
            "--lang", LANGUAGE, "--threads", str(n_threads),
        ]  # fmt: skip
        flags = getattr(subprocess, "CREATE_NO_WINDOW", 0)
        try:
            self._proc = subprocess.Popen(
                cmd, stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                creationflags=flags,
            )  # fmt: skip
        except OSError as exc:
            raise EngineFailed(f"{f.program.name}: {exc}") from exc
        self._stopped = False
        self._tail = b""
        # a full pipe nobody reads would hold the program up
        self._err = threading.Thread(target=self._drain, daemon=True)
        self._err.start()
        #: when it last answered (``time.monotonic``)
        self.answered = time.monotonic()
        try:
            if started is not None:
                started(self)
            self.version = int(self._line()["ready"])
        except BaseException:
            self.close()
            raise

    def _drain(self) -> None:
        assert self._proc.stderr is not None
        with contextlib.suppress(OSError, ValueError):
            while block := self._proc.stderr.read1(4096):  # type: ignore[attr-defined]
                self._tail = (self._tail + block)[-2000:]

    def said(self) -> str:
        """The end of what it wrote on its standard error."""
        return self._tail.decode("utf-8", "replace").strip()[-300:]

    def _line(self) -> dict[str, Any]:
        assert self._proc.stdout is not None
        raw = self._proc.stdout.readline()
        if not raw.endswith(b"\n"):
            code = self._proc.wait()
            self._err.join(1)
            raise EngineFailed("stopped" if self._stopped else f"it ended ({code}): {self.said()}")
        self.answered = time.monotonic()
        doc: dict[str, Any] = json.loads(raw)
        return doc

    def _send(self, head: int, audio: np.ndarray) -> threading.Thread:
        """Write a stretch from a thread of its own: the program answers while it reads."""

        def write() -> None:
            pipe = self._proc.stdin
            assert pipe is not None
            with contextlib.suppress(OSError, ValueError):  # it ended: the reader says why
                pipe.write(struct.pack("<I", head))
                for i in range(0, audio.size, _CHUNK):
                    pipe.write(audio[i : i + _CHUNK].astype("<f4").tobytes())
                pipe.flush()

        t = threading.Thread(target=write, daemon=True)
        t.start()
        return t

    def language(self, audio: np.ndarray) -> tuple[str, float] | None:
        """The language spoken in ``audio`` (at most two minutes) and how sure the guess is;
        None when nobody speaks."""
        sent = self._send(_ASK | int(audio.size), audio)
        doc = self._line()
        sent.join()
        return None if doc["language"] is None else (str(doc["language"]), float(doc["p"]))

    def hear(
        self,
        audio: np.ndarray,
        offset: float = 0.0,
        progress: Callable[[float], None] | None = None,
    ) -> list[Word]:
        """The words of ``audio``, their times from ``offset`` (s) on."""
        if audio.size >= _ASK:
            raise EngineFailed("the audio is too long")
        sent = self._send(int(audio.size), audio)
        out: list[Word] = []
        while "end" not in (doc := self._line()):
            for start, end, text, join in doc["words"]:
                # a word takes some time: a sentence of one word would otherwise have none
                a, b = round(offset + start, 3), round(offset + max(start + 0.02, end), 3)
                if join and out:
                    out[-1] = out[-1]._replace(text=out[-1].text + text, end=b)
                elif text.strip():
                    out.append(Word(a, b, text.strip()))
            if progress is not None:
                progress(float(doc["at"]))
        sent.join()
        return out

    def stop(self) -> None:
        """End it now; a call in progress raises :class:`EngineFailed`."""
        self._stopped = True
        with contextlib.suppress(OSError):
            self._proc.kill()

    def close(self) -> None:
        with contextlib.suppress(OSError):
            self._proc.kill()
        self._proc.wait()
        self._err.join(1)
        for pipe in (self._proc.stdin, self._proc.stdout, self._proc.stderr):
            if pipe is not None:
                with contextlib.suppress(OSError):
                    pipe.close()

    def __enter__(self) -> Listener:
        return self

    def __exit__(
        self,
        kind: type[BaseException] | None,
        exc: BaseException | None,
        tb: TracebackType | None,
    ) -> None:
        self.close()


def spoken(listener: Listener, audio: np.ndarray) -> str | None:
    """The language of a file's speech, or None when it is not sure (or nobody speaks).
    Three places are heard (the start, a third and two thirds in), and Arabic must be sure in
    more of them than other languages are: a foreign opening does not make an Arabic lecture
    foreign, and one Arabic quotation does not make a foreign one Arabic."""
    n = int(ASK_S * SAMPLE_RATE)
    places = [0] if audio.size <= 2 * n else [0, audio.size // 3, 2 * audio.size // 3]
    sure: list[str] = []
    for at in places:
        got = listener.language(audio[at : at + n])
        if got is not None and got[1] >= LANGUAGE_MIN_PROB:
            sure.append(got[0])
    foreign = [g for g in sure if not is_arabic(g)]
    arabic = len(sure) - len(foreign)
    if arabic > len(foreign):
        return LANGUAGE
    return foreign[0] if len(foreign) > arabic else None


_END = re.compile(r"[.!?؟…][\"'»”)\]]*$")
_SOFT = re.compile(r"[،,؛;:][\"'»”)\]]*$")
#: a silence that ends a sentence, and the lengths past which one is cut: at a comma or a
#: short silence, then anywhere (s). Below the word data's limit, and short enough to read
_GAP_S, _SOFT_S, _HARD_S = 1.0, 10.0, 20.0


def sentences(words: Sequence[Word]) -> list[Sentence]:
    """The words as sentences: cut after its punctuation, at a silence, or when too long."""
    out: list[Sentence] = []
    cur: list[Word] = []

    def close() -> None:
        if cur:
            text = " ".join(w.text for w in cur)
            # no probability: the confidence is unknown, not certain
            out.append(Sentence(cur[0].start, cur[-1].end, text, math.nan, 0.0, list(cur)))
            cur.clear()

    for i, w in enumerate(words):
        cur.append(w)
        gap = words[i + 1].start - w.end if i + 1 < len(words) else math.inf
        long = w.end - cur[0].start
        if (
            _END.search(w.text)
            or gap >= _GAP_S
            or (long >= _SOFT_S and (gap >= 0.3 or _SOFT.search(w.text)))
            or long >= _HARD_S
        ):
            close()
    close()
    return out


def hear(
    audio: np.ndarray,
    stretches: Sequence[tuple[float, float]],
    *,
    n_threads: int = 1,
    stall_s: float = HEAR_STALL_S,
) -> list[list[Word]]:
    """Each stretch's words (``(start, end)`` in seconds of ``audio``), with times on
    ``audio``'s own clock: one list for each stretch, empty where nothing was heard. The
    model is loaded once. Raises :class:`EngineFailed`, also when the program says nothing for
    ``stall_s``."""
    out: list[list[Word]] = []
    running: list[Listener] = []
    done, stuck = threading.Event(), threading.Event()

    def watch(it: Listener) -> None:
        while not done.wait(min(1.0, stall_s / 4)):
            if time.monotonic() - it.answered > stall_s:
                stuck.set()
                it.stop()
                return

    def started(it: Listener) -> None:
        running.append(it)
        threading.Thread(target=watch, args=(it,), daemon=True).start()

    try:
        with Listener(n_threads, started=started) as it:
            for start, end in stretches:
                a = max(0, int(start * SAMPLE_RATE))
                b = min(audio.size, max(a, int(end * SAMPLE_RATE)))
                out.append(it.hear(audio[a:b], a / SAMPLE_RATE) if b > a else [])
    except EngineFailed as exc:
        if stuck.is_set():
            said = running[0].said() if running else ""
            raise EngineFailed(f"it said nothing for {stall_s:.0f} s: {said}") from exc
        raise
    finally:
        done.set()
    return out


async def transcribe(
    audio: np.ndarray,
    *,
    n_threads: int = 1,
    tick: Callable[[float], Any] | None = None,
    every: float = 5.0,
) -> Transcript:
    """The whole file. ``tick`` (a coroutine function) is awaited every ``every`` seconds with
    how far it has heard (s); what it raises (a job cancelled or paused) stops the program and
    is raised here, also while the file waits for its turn (``FILES``). Raises
    :class:`NotArabic` or :class:`EngineFailed`."""
    at = 0.0
    running: list[Listener] = []
    given_up = threading.Event()

    def heard(s: float) -> None:
        nonlocal at
        at = s

    def started(it: Listener) -> None:
        running.append(it)
        if given_up.is_set():
            it.stop()

    def work() -> Transcript:
        t0 = time.monotonic()
        with Listener(n_threads, started=started) as it:
            language = spoken(it, audio)
            if not is_arabic(language):
                raise NotArabic(language)
            words = it.hear(audio, progress=heard)
            return Transcript(
                sentences=sentences(words),
                audio_sec=audio.size / SAMPLE_RATE,
                language=LANGUAGE,
                model=MODEL,
                gpu_sec=time.monotonic() - t0,
                detected_language=language,
                backend=BACKEND,
                backend_version=f"tinyasr-{it.version}",
            )

    turn = _POOL.submit(work)
    task = asyncio.wrap_future(turn)
    try:
        while True:
            done, _ = await asyncio.wait({task}, timeout=every)
            if done:
                return task.result()
            if tick is not None:
                await tick(at)
            if running and time.monotonic() - running[0].answered > STALL_S:
                raise EngineFailed(f"it said nothing for {STALL_S:.0f} s")
    finally:
        if not task.done() and not turn.cancel():  # not one still waiting for its turn
            given_up.set()
            for it in running:
                it.stop()
            # the thread ends with the program: nothing is left running behind the job
            await asyncio.wait({task})
            with contextlib.suppress(Exception):
                task.result()
