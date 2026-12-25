"""A job the plugin API refuses fails saying which statement and which row, never an empty
``plugin_scope: ``: on the home, 64 ``youtube_sync`` jobs failed that way (2026-11-08 to
2026-11-28) and nothing told which check refused. The API answers the refusal's detail
(``writeRefusal``, api/internal/plugins/server.go); the SDK raises it, the runner sends it,
the worker fails the job with it. A refusal with no detail still names its code."""

from __future__ import annotations

import asyncio
import tempfile
from pathlib import Path

import pytest
from maktaba_plugin_sdk.native import PluginRefused
from maktaba_plugin_sdk.native.transport import UnixTransport

from maktaba_pipeline.engine.context import StageFailure
from maktaba_pipeline.plugins.native import raise_failure
from maktaba_plugin_runner.server import refusal_message

asyncio_test = pytest.mark.asyncio

WHY = "youtube_sync.store_listing: youtube_video Hof02UT_JXg is not of this job's scope"


async def _refuse(body: bytes) -> PluginRefused:
    async def serve(r: asyncio.StreamReader, w: asyncio.StreamWriter) -> None:
        head = await r.readuntil(b"\r\n\r\n")
        length = next(
            int(h.split(b":")[1])
            for h in head.split(b"\r\n")
            if h.lower().startswith(b"content-length")
        )
        await r.readexactly(length)
        w.write(
            b"HTTP/1.1 403 Forbidden\r\nContent-Type: application/json\r\nContent-Length: %d\r\n"
            b"Connection: close\r\n\r\n%s" % (len(body), body)
        )
        await w.drain()
        w.close()

    with tempfile.TemporaryDirectory() as d:
        sock = str(Path(d) / "api.sock")
        server = await asyncio.start_unix_server(serve, path=sock)
        async with server:
            t = UnixTransport(sock, "tok")
            try:
                with pytest.raises(PluginRefused) as e:
                    await t.call("trusted/stmt", {})
            finally:
                await t.close()
    return e.value


def _fail(exc: PluginRefused) -> StageFailure:
    with pytest.raises(StageFailure) as e:
        raise_failure({"status": "refused", "code": exc.code, "message": refusal_message(exc)})
    return e.value


@asyncio_test
async def test_a_refusal_fails_the_job_with_the_apis_reason() -> None:
    exc = await _refuse(b'{"code": "plugin_scope", "detail": "%s"}' % WHY.encode())
    assert (exc.status, exc.code, exc.detail) == (403, "plugin_scope", WHY)
    f = _fail(exc)
    assert (f.kind, f.message, f.retryable) == ("plugin_scope", WHY, False)
    assert str(f) == f"plugin_scope: {WHY}"


@asyncio_test
async def test_a_refusal_without_a_reason_still_names_its_code() -> None:
    exc = await _refuse(b'{"code": "plugin_scope"}')
    f = _fail(exc)
    assert f.kind == "plugin_scope" and not f.retryable
    assert f.message == "the plugin API refused a call (403 plugin_scope) and gave no reason"


def test_an_older_runners_empty_refusal_is_not_an_empty_failure() -> None:
    with pytest.raises(StageFailure) as e:
        raise_failure({"status": "refused", "code": "plugin_scope", "message": ""})
    assert e.value.message.strip()
    assert "plugin_scope" in e.value.message
    with pytest.raises(StageFailure) as e:
        raise_failure({"status": "refused", "code": "plugin_tx", "message": ""})
    assert e.value.retryable
