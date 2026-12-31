"""Speech-only decoding: Silero's stretches of speech, packed, and times mapped back."""

from __future__ import annotations

import importlib.util
import sys
from types import SimpleNamespace

import numpy as np
import pytest

from maktaba_pipeline.stt import vad
from maktaba_pipeline.stt.vad import (
    SAMPLE_RATE,
    WINDOW,
    TimeMap,
    VadSettings,
    chunks_from_probs,
    pack,
    vad_available,
)

STEP = WINDOW / SAMPLE_RATE  # 32 ms


def _probs(*spans: tuple[float, float, float]) -> list[float]:
    """(from s, to s, probability) spans, as 32 ms steps."""
    out: list[float] = []
    for a, b, p in spans:
        out += [p] * round((b - a) / STEP)
    return out


def test_a_long_pause_splits_and_a_short_one_does_not() -> None:
    probs = _probs((0, 3, 0.9), (3, 4, 0.05), (4, 6, 0.9), (6, 10, 0.05), (10, 12, 0.9))
    n = len(probs) * WINDOW
    chunks = chunks_from_probs(probs, n, VadSettings())
    got = [(a / SAMPLE_RATE, b / SAMPLE_RATE) for a, b in chunks]
    # 1 s pause: kept inside the speech; 4 s pause: cut, with 0.4 s kept each side
    assert len(got) == 2
    assert got[0][0] == 0 and got[0][1] == pytest.approx(6.4, abs=0.04)
    assert got[1][0] == pytest.approx(9.6, abs=0.04) and got[1][1] == pytest.approx(n / SAMPLE_RATE)


def test_no_speech_no_chunks() -> None:
    probs = _probs((0, 30, 0.02))
    assert chunks_from_probs(probs, len(probs) * WINDOW, VadSettings()) == []


def test_packed_times_map_back_to_the_file() -> None:
    sr = SAMPLE_RATE
    audio = np.arange(20 * sr, dtype=np.float32)
    packed, tmap = pack(audio, [(2 * sr, 5 * sr), (10 * sr, 12 * sr)])
    assert len(packed) == 5 * sr and packed[0] == 2 * sr
    assert tmap.packed_sec == 5
    assert tmap(0.0) == 2.0 and tmap(2.5) == 4.5  # inside the first stretch
    assert tmap(3.0) == 10.0 and tmap(4.25) == 11.25  # the second starts at 10 s
    assert TimeMap([])(7.0) == 7.0
    # an end exactly at the cut belongs to the stretch before the removed pause
    assert tmap(3.0, end=True) == 5.0 and tmap(3.0) == 10.0


@pytest.mark.skipif(not vad_available(), reason="silero-vad (the stt extra) is not installed")
def test_silero_hears_no_speech_in_a_tone() -> None:
    from maktaba_pipeline.stt.vad import speech_chunks

    t = np.arange(10 * SAMPLE_RATE) / SAMPLE_RATE
    tone = (0.3 * np.sin(2 * np.pi * 440 * t)).astype(np.float32)
    assert speech_chunks(tone) == []


# ------------------------------------------------------------ what the second listen asks


def _weights() -> dict[str, np.ndarray]:
    """Silero's shapes, with made-up numbers."""
    rng = np.random.default_rng(7)
    shapes = {
        "stft_conv.weight": (258, 1, 256),
        "conv1.weight": (128, 129, 3), "conv1.bias": (128,),
        "conv2.weight": (64, 128, 3), "conv2.bias": (64,),
        "conv3.weight": (64, 64, 3), "conv3.bias": (64,),
        "conv4.weight": (128, 64, 3), "conv4.bias": (128,),
        "lstm_cell.weight_ih": (512, 128), "lstm_cell.bias_ih": (512,),
        "lstm_cell.weight_hh": (512, 128), "lstm_cell.bias_hh": (512,),
        "final_conv.weight": (1, 128, 1), "final_conv.bias": (1,),
    }  # fmt: skip
    return {k: rng.normal(0, 0.05, s).astype(np.float32) for k, s in shapes.items()}


def test_the_numpy_model_carries_its_state_from_block_to_block(
    monkeypatch: pytest.MonkeyPatch,
) -> None:
    model = vad._Silero(_weights())
    audio = np.random.default_rng(3).normal(0, 0.1, WINDOW * 11 + 100).astype(np.float32)
    whole = model(audio)
    monkeypatch.setattr(vad, "_BLOCK", 4)
    assert len(whole) == 11 and model(audio) == pytest.approx(whole, abs=1e-6)
    assert len({round(p, 6) for p in whole}) > 1 and model(audio[:100]) == []


@pytest.mark.skipif(
    not vad_available() or vad._silero_weights() is None,
    reason="silero-vad, safetensors and onnxruntime are not all installed",
)
def test_the_numpy_model_gives_what_the_onnx_file_gives() -> None:
    t = np.arange(SAMPLE_RATE * 6) / SAMPLE_RATE
    audio = (0.3 * np.sin(2 * np.pi * 180 * t) * (np.sin(2 * np.pi * 3 * t) > 0)).astype(np.float32)
    weights = vad._silero_weights()
    assert weights is not None
    assert vad._Silero(weights)(audio) == pytest.approx(vad.speech_probs(audio), abs=1e-4)


def test_faster_whisper_s_copy_of_the_model_never_writes_in_the_audio(
    monkeypatch: pytest.MonkeyPatch,
) -> None:
    def model(audio: np.ndarray) -> np.ndarray:
        audio[-64:] = 0  # as faster-whisper 1.2.1 does
        return np.full((len(audio) // WINDOW, 1), 0.7, np.float32)

    monkeypatch.setitem(
        sys.modules, "faster_whisper.vad", SimpleNamespace(get_vad_model=lambda: model)
    )
    audio = np.ones(WINDOW * 3 + 10, np.float32)
    assert vad._faster_whisper_probs(audio) == pytest.approx([0.7] * 3)
    assert audio.all() and vad._faster_whisper_probs(audio[:10]) == []


def test_faster_whisper_s_copy_hears_a_long_file_in_blocks(monkeypatch: pytest.MonkeyPatch) -> None:
    sizes: list[int] = []

    def model(audio: np.ndarray) -> np.ndarray:
        sizes.append(len(audio) // WINDOW)
        return audio.reshape(-1, WINDOW)[:, 0].copy()

    monkeypatch.setitem(
        sys.modules, "faster_whisper.vad", SimpleNamespace(get_vad_model=lambda: model)
    )
    monkeypatch.setattr(vad, "_FW_BLOCK", 100)
    each = np.arange(250, dtype=np.float32)
    assert vad._faster_whisper_probs(np.repeat(each, WINDOW)) == each.tolist()
    assert sizes == [100, 132, 82]


def test_what_tells_speech_is_what_the_machine_has(monkeypatch: pytest.MonkeyPatch) -> None:
    have: set[str] = set()
    monkeypatch.setattr(
        importlib.util, "find_spec", lambda name: object() if name in have else None
    )
    monkeypatch.setattr(vad, "_silero_weights", lambda: None)
    assert vad.speech_listener() is None
    have.add("faster_whisper")
    assert vad.speech_listener() is None  # it runs on onnxruntime
    have.add("onnxruntime")
    assert vad.speech_listener() is vad._faster_whisper_probs
    monkeypatch.setattr(vad, "_silero_weights", _weights)
    assert isinstance(vad.speech_listener(), vad._Silero)

    def broken() -> None:
        raise OSError("half a file")

    monkeypatch.setattr(vad, "_silero_weights", broken)
    assert vad.speech_listener() is None
