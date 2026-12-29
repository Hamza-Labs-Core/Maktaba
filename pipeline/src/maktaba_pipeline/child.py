"""A tool a job started ends with the job.

``proc.communicate()`` leaves the tool running when its caller is cancelled: ffmpeg then
reads the share, or writes its output, for a job that is over and may already run again.
"""

from __future__ import annotations

import asyncio
import contextlib
from collections.abc import AsyncIterator

__all__ = ["stopped_after"]


@contextlib.asynccontextmanager
async def stopped_after(
    proc: asyncio.subprocess.Process,
) -> AsyncIterator[asyncio.subprocess.Process]:
    """``proc``, killed and waited for when the block ends before it does (a timeout, a
    cancelled job, any other error)."""
    try:
        yield proc
    finally:
        if proc.returncode is None:
            with contextlib.suppress(ProcessLookupError):
                proc.kill()
            await proc.wait()
