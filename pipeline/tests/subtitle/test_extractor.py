"""Epic 4 — :mod:`maktaba_pipeline.subtitle.extractor` tests."""

from __future__ import annotations

import asyncio
import sys
from pathlib import Path

import pytest

from maktaba_pipeline.subtitle.extractor import (
    EmbeddedSubtitle,
    ExtractSubtitleError,
    build_extract_args,
    discover_sidecars,
    extract_embedded,
    filter_text_based,
    parse_subtitle_streams,
)
from maktaba_pipeline.subtitle.formats import SubtitleFormat


def test_parse_no_subtitle_streams_returns_empty() -> None:
    payload = {"streams": [{"codec_type": "video"}, {"codec_type": "audio"}]}
    assert parse_subtitle_streams(payload) == []


def test_parse_reads_language_default_forced() -> None:
    payload = {
        "streams": [
            {
                "codec_type": "subtitle",
                "codec_name": "subrip",
                "index": 2,
                "tags": {"language": "ara", "title": "Arabic"},
                "disposition": {"default": 1, "forced": 0},
            },
            {
                "codec_type": "subtitle",
                "codec_name": "mov_text",
                "index": 3,
                "tags": {"language": "eng"},
                "disposition": {"default": 0, "forced": 1},
            },
        ]
    }
    out = parse_subtitle_streams(payload)
    assert [t.language for t in out] == ["ara", "eng"]
    assert [t.is_default for t in out] == [True, False]
    assert [t.is_forced for t in out] == [False, True]
    # Subtitle rank is contiguous starting at 0.
    assert [t.subtitle_index for t in out] == [0, 1]
    # Global stream index comes from the source payload.
    assert [t.stream_index for t in out] == [2, 3]


def test_parse_flags_image_based_codecs() -> None:
    payload = {
        "streams": [
            {
                "codec_type": "subtitle",
                "codec_name": "hdmv_pgs_subtitle",
                "tags": {"language": "eng"},
                "disposition": {},
            },
            {
                "codec_type": "subtitle",
                "codec_name": "subrip",
                "tags": {"language": "eng"},
                "disposition": {},
            },
        ]
    }
    out = parse_subtitle_streams(payload)
    assert out[0].image_based is True
    assert out[1].image_based is False


def test_parse_missing_language_falls_back_to_und() -> None:
    payload = {
        "streams": [
            {
                "codec_type": "subtitle",
                "codec_name": "subrip",
                "tags": {},
                "disposition": {},
            },
        ]
    }
    assert parse_subtitle_streams(payload)[0].language == "und"


def test_filter_text_based_drops_image_streams() -> None:
    tracks = [
        EmbeddedSubtitle(0, 0, "subrip", "ara", None, True, False, False),
        EmbeddedSubtitle(1, 1, "hdmv_pgs_subtitle", "eng", None, False, False, True),
        EmbeddedSubtitle(2, 2, "mov_text", "fra", None, False, False, False),
    ]
    text_only = filter_text_based(tracks)
    assert [t.codec for t in text_only] == ["subrip", "mov_text"]


def test_build_extract_args_uses_subtitle_index_for_map() -> None:
    args = build_extract_args(
        "/tmp/in.mkv",
        subtitle_index=1,
        out_path="/tmp/out.vtt",
        fmt=SubtitleFormat.VTT,
    )
    assert "-map" in args
    map_idx = args.index("-map")
    assert args[map_idx + 1] == "0:s:1"
    # WebVTT target → webvtt codec.
    assert "webvtt" in args


def test_build_extract_args_srt_uses_srt_codec() -> None:
    args = build_extract_args(
        "/tmp/in.mkv",
        subtitle_index=0,
        out_path="/tmp/out.srt",
        fmt=SubtitleFormat.SRT,
    )
    assert "srt" in args
    assert "webvtt" not in args


# --- sidecar discovery (Story 4.3) ------------------------------------


def test_discover_sidecars_missing_directory(tmp_path: Path) -> None:
    # Pointing at a directory that doesn't exist returns no rows rather
    # than raising — the index stage tolerates a missing video.
    fake = tmp_path / "nope" / "video.mkv"
    assert discover_sidecars(fake) == []


def test_discover_sidecars_no_siblings(tmp_path: Path) -> None:
    video = tmp_path / "Foo.mkv"
    video.write_bytes(b"")
    assert discover_sidecars(video) == []


def test_discover_sidecars_bare_srt(tmp_path: Path) -> None:
    video = tmp_path / "Lecture.mkv"
    video.write_bytes(b"")
    sidecar = tmp_path / "Lecture.srt"
    sidecar.write_text("hi", encoding="utf-8")

    out = discover_sidecars(video)

    assert len(out) == 1
    assert out[0].path == sidecar
    assert out[0].language == "und"
    assert out[0].extension == ".srt"
    assert out[0].is_forced is False
    assert out[0].is_sdh is False


def test_discover_sidecars_language_code(tmp_path: Path) -> None:
    video = tmp_path / "Lecture.mkv"
    video.write_bytes(b"")
    en = tmp_path / "Lecture.en.srt"
    ara = tmp_path / "Lecture.ara.vtt"
    en.write_text("", encoding="utf-8")
    ara.write_text("", encoding="utf-8")

    out = {row.language: row for row in discover_sidecars(video)}

    assert set(out.keys()) == {"en", "ara"}
    assert out["en"].extension == ".srt"
    assert out["ara"].extension == ".vtt"


def test_discover_sidecars_forced_and_sdh_flags(tmp_path: Path) -> None:
    video = tmp_path / "Lecture.mkv"
    video.write_bytes(b"")
    forced = tmp_path / "Lecture.en.forced.srt"
    sdh = tmp_path / "Lecture.en.sdh.vtt"
    cc = tmp_path / "Lecture.en.cc.srt"
    forced.write_text("", encoding="utf-8")
    sdh.write_text("", encoding="utf-8")
    cc.write_text("", encoding="utf-8")

    by_path = {row.path: row for row in discover_sidecars(video)}

    assert by_path[forced].is_forced is True
    assert by_path[forced].is_sdh is False
    assert by_path[sdh].is_sdh is True
    assert by_path[cc].is_sdh is True


def test_discover_sidecars_skips_unrelated_files(tmp_path: Path) -> None:
    video = tmp_path / "Lecture.mkv"
    other = tmp_path / "OtherShow.en.srt"
    poster = tmp_path / "Lecture.jpg"
    video.write_bytes(b"")
    other.write_text("", encoding="utf-8")
    poster.write_bytes(b"")

    assert discover_sidecars(video) == []


def test_discover_sidecars_returns_ass_and_ssa(tmp_path: Path) -> None:
    video = tmp_path / "Lecture.mkv"
    ass = tmp_path / "Lecture.en.ass"
    ssa = tmp_path / "Lecture.en.ssa"
    video.write_bytes(b"")
    ass.write_text("", encoding="utf-8")
    ssa.write_text("", encoding="utf-8")

    out = discover_sidecars(video)

    extensions = {row.extension for row in out}
    assert extensions == {".ass", ".ssa"}


@pytest.mark.skipif(sys.platform == "win32", reason="a shell script as the tool")
def test_a_cancelled_extraction_leaves_no_half_file(tmp_path: Path) -> None:
    tool, out = tmp_path / "tool", tmp_path / "subs" / "x.srt"
    tool.write_text(f"#!/bin/sh\necho half > '{out}'\nexec sleep 30\n")
    tool.chmod(0o755)
    track = EmbeddedSubtitle(
        stream_index=2, subtitle_index=0, codec="subrip", language="ar", title=None,
        is_default=False, is_forced=False, image_based=False,
    )  # fmt: skip

    async def go() -> None:
        job = asyncio.ensure_future(
            extract_embedded("/m/x.mkv", track, out_path=out, binary=str(tool))
        )
        for _ in range(1000):
            if out.exists():
                break
            assert not job.done(), job
            await asyncio.sleep(0.02)
        job.cancel()
        with pytest.raises(asyncio.CancelledError):
            await job

    asyncio.run(go())
    assert not out.exists()


@pytest.mark.skipif(sys.platform == "win32", reason="a shell script as the tool")
def test_an_extraction_that_wrote_nothing_keeps_the_earlier_file(tmp_path: Path) -> None:
    tool, out, began = tmp_path / "tool", tmp_path / "x.srt", tmp_path / "began"
    out.write_text("whole")
    track = EmbeddedSubtitle(2, 0, "subrip", "ar", None, False, False, False)

    async def go(script: str, *, cancel: bool) -> None:
        tool.write_text(f"#!/bin/sh\n{script}\n")
        tool.chmod(0o755)
        job = asyncio.ensure_future(
            extract_embedded("/m/x.mkv", track, out_path=out, binary=str(tool))
        )
        if not cancel:
            with pytest.raises(ExtractSubtitleError):
                await job
            return
        for _ in range(1000):
            if began.exists():
                break
            await asyncio.sleep(0.02)
        job.cancel()
        with pytest.raises(asyncio.CancelledError):
            await job

    asyncio.run(go("exit 1", cancel=False))
    assert out.read_text() == "whole"
    asyncio.run(go(f"touch '{began}'; exec sleep 30", cancel=True))
    assert out.read_text() == "whole"
