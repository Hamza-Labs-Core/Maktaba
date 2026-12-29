"""Subprocess access for the media stages (ffmpeg / ffprobe), injectable for tests.

The analysis stages call :func:`run_media`; a test installs a fake with
:func:`set_runner`, so the stage logic is exercised without ffmpeg or a NAS.
"""

from __future__ import annotations

import asyncio
import shutil
from collections.abc import Awaitable, Callable
from dataclasses import dataclass

from ..child import stopped_after

__all__ = [
    "ProcResult",
    "ffmpeg",
    "ffprobe",
    "reset_runner",
    "run_media",
    "set_runner",
]


def ffmpeg() -> str:
    """The ffmpeg to run now (:func:`~maktaba_pipeline.binaries.ffmpeg_binary`, then the
    PATH's): read at each call, so a ``tool.ffmpeg`` pack installed or updated while the
    pipeline runs is used without a restart (#637)."""
    from ..binaries import ffmpeg_binary

    b = ffmpeg_binary()
    return b if b != "ffmpeg" else (shutil.which("ffmpeg") or "ffmpeg")


def ffprobe() -> str:
    """The ffprobe to run now (as :func:`ffmpeg`)."""
    from ..binaries import ffprobe_binary

    b = ffprobe_binary()
    return b if b != "ffprobe" else (shutil.which("ffprobe") or "ffprobe")


def __getattr__(name: str) -> str:
    # media.FFMPEG / media.FFPROBE: the binaries now, not as they were at import
    if name == "FFMPEG":
        return ffmpeg()
    if name == "FFPROBE":
        return ffprobe()
    raise AttributeError(name)


@dataclass(frozen=True, slots=True)
class ProcResult:
    stdout: bytes
    stderr: bytes
    returncode: int

    @property
    def text_err(self) -> str:
        return self.stderr.decode("utf-8", errors="replace")


Runner = Callable[[list[str], float], Awaitable[ProcResult]]


async def _real_runner(args: list[str], timeout: float) -> ProcResult:
    try:
        proc = await asyncio.create_subprocess_exec(
            *args,
            stdin=asyncio.subprocess.DEVNULL,
            stdout=asyncio.subprocess.PIPE,
            stderr=asyncio.subprocess.PIPE,
        )
    except PermissionError:
        # a refusal (a runner's sandbox, its share routing): raised, so the job runs in the
        # worker (sandbox_refused) rather than failing as the tool's own exit
        raise
    except OSError as exc:  # no such tool, a broken one
        return ProcResult(b"", str(exc).encode(), 127)
    try:
        async with stopped_after(proc):
            out, err = await asyncio.wait_for(proc.communicate(), timeout=timeout)
    except (TimeoutError, asyncio.TimeoutError):  # noqa: UP041
        return ProcResult(b"", b"timed out", 124)
    return ProcResult(out, err, proc.returncode or 0)


_runner: Runner = _real_runner


def set_runner(runner: Runner) -> None:
    global _runner
    _runner = runner


def reset_runner() -> None:
    global _runner
    _runner = _real_runner


async def run_media(args: list[str], *, timeout: float = 120.0) -> ProcResult:
    """Run ``args`` (argv[0] is ffmpeg / ffprobe) and capture output. Raises only a
    refusal to start it (PermissionError: a runner's sandbox), so that job runs in the
    worker; a missing tool, a timeout and its exit are answered."""
    return await _runner(args, timeout)
