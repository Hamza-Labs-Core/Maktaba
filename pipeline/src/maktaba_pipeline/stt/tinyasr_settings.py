"""``rules.tinyasr``: which files the light Arabic listener transcribes (Epic 54, story 54.55).

Read only while the plugin ``tv.maktaba.tinyasr`` is on. Neither the plugin nor this setting
is part of ``transcribe``'s input fingerprint: turning it on, or changing it, queues nothing,
and a transcript made before stays as it is. The next job that transcribes a file reads it.
"""

from __future__ import annotations

from dataclasses import dataclass

from .. import settings

__all__ = ["TinyAsrConfig"]


@dataclass(frozen=True)
class TinyAsrConfig:
    """What the light Arabic listener transcribes."""

    #: ``small``: where the machine's Whisper is small or lighter (a home server without a
    #: GPU); ``all``: every machine that has it
    use: str = "small"


settings.register(TinyAsrConfig, {
    "use": settings.Help(
        "Light Arabic transcription", "Machines that use it",
        "small: the machines whose Whisper is small, base or tiny, such as a home server "
        "without a graphics card. all: every machine that has it installed. It hears Arabic "
        "only: a file in another language is transcribed by Whisper as before. This is about "
        "whole files: the second listen asks it for help on every machine that has both. "
        "Transcripts already made are left as they are.",
        choices=("small", "all")),
})  # fmt: skip
