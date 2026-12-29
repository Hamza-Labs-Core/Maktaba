"""A tool a cancelled job started is stopped, in every place that starts one and waits."""

from __future__ import annotations

import asyncio
import os
import sys
from collections.abc import Awaitable, Callable
from pathlib import Path
from typing import Any

import pytest

pytestmark = pytest.mark.skipif(sys.platform == "win32", reason="a shell script as the tool")


def _media(tool: str, tmp: Path) -> Awaitable[Any]:
    from maktaba_pipeline.engine import media

    return media._real_runner([tool, str(tmp / "out")], 60)


def _probe(tool: str, _tmp: Path) -> Awaitable[Any]:
    from maktaba_pipeline.audio.probe import run_ffprobe

    return run_ffprobe("/m/x.mp4", binary=tool)


def _list_embedded(tool: str, _tmp: Path) -> Awaitable[Any]:
    from maktaba_pipeline.subtitle.extractor import list_embedded

    return list_embedded("/m/x.mp4", binary=tool)


def _thumbnail(tool: str, tmp: Path) -> Awaitable[Any]:
    from maktaba_pipeline.thumbnail.generator import _run_ffmpeg

    return _run_ffmpeg([tool, str(tmp / "out")])


@pytest.mark.parametrize("start", [_media, _probe, _list_embedded, _thumbnail])
def test_a_cancelled_job_stops_its_tool(
    tmp_path: Path, start: Callable[[str, Path], Awaitable[Any]]
) -> None:
    pid_file, tool = tmp_path / "pid", tmp_path / "tool"
    tool.write_text(f"#!/bin/sh\necho $$ > '{pid_file}'\nexec sleep 30\n")
    tool.chmod(0o755)

    async def go() -> None:
        job = asyncio.ensure_future(start(str(tool), tmp_path))
        for _ in range(1000):
            if pid_file.exists() and pid_file.read_text().strip():
                break
            assert not job.done(), job
            await asyncio.sleep(0.02)
        job.cancel()
        with pytest.raises(asyncio.CancelledError):
            await job
        # waited for, not only signalled: nothing is left when the job is over
        with pytest.raises(ProcessLookupError):
            os.kill(int(pid_file.read_text()), 0)

    asyncio.run(go())
