"""Speech only: Silero VAD finds the pauses, and Whisper decodes the speech packed together
(plan 03-10).

A lecture is about a quarter pauses, but mostly short ones; with faster-whisper's
``vad_filter`` settings (threshold 0.5, pauses of 2 s or more, 0.4 s kept around each
stretch of speech) 4.7 % of the library's audio goes (measured on 13 h of lectures). The
speech is concatenated, transcribed, and every sentence and word time is mapped back to
the file's own timeline (:class:`TimeMap`). Off by default (``MAKTABA_STT_VAD=1``): on
the GPU it saved 3 % and changed the text (see transcribe.use_vad).

The model is Silero VAD's ONNX file (from the ``silero-vad`` package, MIT), run with
onnxruntime on the CPU: about 400x realtime, alongside the GPU. Its package is not
imported (it imports torch), only its data file is read.

The second listen asks it something else: whether anybody speaks where Whisper wrote
nothing (:func:`speech_listener`, :mod:`.refine`). That must work wherever the second
listen runs, and no such machine has both the ``silero-vad`` package and onnxruntime: a Mac
has the package (its weights run here in NumPy, :class:`_Silero`), a Windows or Linux one has
faster-whisper, which brings its own copy of the model and onnxruntime.
"""

from __future__ import annotations

import bisect
import importlib.util
import threading
from collections.abc import Callable
from dataclasses import dataclass
from functools import lru_cache
from pathlib import Path
from typing import Any

from ..log import get_logger

__all__ = [
    "VadSettings",
    "TimeMap",
    "pack",
    "speech_chunks",
    "speech_listener",
    "vad_available",
]

_log = get_logger()

SAMPLE_RATE = 16_000
WINDOW = 512  # samples per VAD step (32 ms)
CONTEXT = 64  # samples of the previous step the v5 model reads


@dataclass(frozen=True, slots=True)
class VadSettings:
    """faster-whisper's ``VadOptions`` defaults."""

    threshold: float = 0.5
    min_speech_ms: int = 250
    min_silence_ms: int = 2000
    speech_pad_ms: int = 400


def _model_path(name: str = "silero_vad.onnx") -> Path | None:
    spec = importlib.util.find_spec("silero_vad")
    if spec is None or not spec.submodule_search_locations:
        return None
    path = Path(next(iter(spec.submodule_search_locations))) / "data" / name
    return path if path.exists() else None


def vad_available() -> bool:
    return _model_path() is not None and importlib.util.find_spec("onnxruntime") is not None


_SESSION: Any = None
_LOCK = threading.Lock()


def _session() -> Any:
    global _SESSION
    with _LOCK:
        if _SESSION is None:
            import onnxruntime as ort  # type: ignore[import-untyped,import-not-found,unused-ignore]

            path = _model_path()
            if path is None:
                raise RuntimeError("silero-vad is not installed (the stt extra)")
            opts = ort.SessionOptions()
            opts.inter_op_num_threads = 1
            opts.intra_op_num_threads = 1
            _SESSION = ort.InferenceSession(
                str(path), sess_options=opts, providers=["CPUExecutionProvider"]
            )
        return _SESSION


def speech_probs(audio: Any) -> list[float]:
    """Silero's speech probability for every 32 ms of ``audio`` (float32, 16 kHz)."""
    import numpy as np

    sess = _session()
    state = np.zeros((2, 1, 128), np.float32)
    ctx = np.zeros((1, CONTEXT), np.float32)
    sr = np.array(SAMPLE_RATE, np.int64)
    out: list[float] = []
    for i in range(len(audio) // WINDOW):
        x = np.asarray(audio[i * WINDOW : (i + 1) * WINDOW], np.float32)[None]
        p, state = sess.run(None, {"input": np.concatenate([ctx, x], 1), "state": state, "sr": sr})
        ctx = x[:, -CONTEXT:]
        out.append(float(p[0][0]))
    return out


#: windows whose spectra and convolutions are computed at once (16 s of audio)
_BLOCK = 512


class _Silero:
    """Silero VAD's 16 kHz model in NumPy (its layers: ``silero_vad/tinygrad_model.py``): a
    spectrum, four convolutions, one LSTM cell carried from window to window. It gives the
    probabilities the ONNX file gives, with neither onnxruntime nor torch."""

    def __init__(self, weights: dict[str, Any]) -> None:
        self.w = weights

    def _features(self, x: Any) -> Any:
        """The 128 features the LSTM reads, for each window (with its context) in ``x``."""
        import numpy as np

        w = self.w
        x = np.pad(x, ((0, 0), (0, 64)), mode="reflect")
        frames = np.lib.stride_tricks.sliding_window_view(x, 256, axis=1)[:, ::128]
        spec = (frames @ w["stft_conv.weight"][:, 0].T).transpose(0, 2, 1)
        x = np.sqrt(spec[:, :129] ** 2 + spec[:, 129:] ** 2)
        for name, stride in (("conv1", 1), ("conv2", 2), ("conv3", 2), ("conv4", 1)):
            weight, bias = w[f"{name}.weight"], w[f"{name}.bias"]
            x = np.pad(x, ((0, 0), (0, 0), (1, 1)))
            x = np.lib.stride_tricks.sliding_window_view(x, 3, axis=2)[:, :, ::stride]
            x = np.maximum(np.tensordot(x, weight, axes=([1, 3], [1, 2])) + bias, 0)
            x = x.transpose(0, 2, 1)
        return x[:, :, 0]

    def __call__(self, audio: Any) -> list[float]:
        """The speech probability of every 32 ms of ``audio`` (float32, 16 kHz)."""
        import numpy as np

        w = self.w
        n = len(audio) // WINDOW
        h, c = np.zeros(128, np.float32), np.zeros(128, np.float32)
        before = np.zeros((1, CONTEXT), np.float32)
        bias = w["lstm_cell.bias_ih"] + w["lstm_cell.bias_hh"]
        last, last_bias = w["final_conv.weight"][0, :, 0], w["final_conv.bias"][0]
        out: list[float] = []
        for k in range(0, n, _BLOCK):
            x = np.asarray(audio[k * WINDOW : min(n, k + _BLOCK) * WINDOW], np.float32)
            x = x.reshape(-1, WINDOW)
            x = np.concatenate([np.concatenate([before, x[:-1, -CONTEXT:]]), x], axis=1)
            before = x[-1:, -CONTEXT:]
            for given in self._features(x) @ w["lstm_cell.weight_ih"].T + bias:
                gates = given + w["lstm_cell.weight_hh"] @ h
                take, keep, show = 1 / (1 + np.exp(-gates.reshape(4, 128)[[0, 1, 3]]))
                c = keep * c + take * np.tanh(gates[256:384])
                h = show * np.tanh(c)
                out.append(float(1 / (1 + np.exp(-(np.maximum(h, 0) @ last + last_bias)))))
        return out


@lru_cache(maxsize=1)
def _silero_weights() -> dict[str, Any] | None:
    """The package's weights for :class:`_Silero`, or None without them (or what reads them)."""
    path = _model_path("silero_vad_16k.safetensors")
    if path is None or importlib.util.find_spec("safetensors") is None:
        return None
    from safetensors.numpy import (  # type: ignore[import-not-found,unused-ignore]
        load_file,
    )

    return dict(load_file(str(path)))


#: windows given to faster-whisper's model at once (10 minutes), after a second of what is
#: before them for it to settle
_FW_BLOCK, _FW_LEAD = 18750, 32


def _faster_whisper_probs(audio: Any) -> list[float]:
    """faster-whisper's copy of the model (Windows and Linux), on onnxruntime."""
    import numpy as np
    from faster_whisper.vad import (  # type: ignore[import-untyped,import-not-found,unused-ignore]
        get_vad_model,
    )

    model = get_vad_model()
    out: list[float] = []
    n = len(audio) // WINDOW
    for k in range(0, n, _FW_BLOCK):  # it holds all it is given several times over
        lead = min(k, _FW_LEAD)
        # a copy: it writes zeros into the audio it is given
        part = np.array(audio[(k - lead) * WINDOW : min(n, k + _FW_BLOCK) * WINDOW], np.float32)
        out.extend(float(p) for p in np.asarray(model(part)).reshape(-1)[lead:])
    return out


def speech_listener() -> Callable[[Any], list[float]] | None:
    """What gives the speech probability of every 32 ms of 16 kHz audio on this machine
    (the module's docstring), or None: then nothing says where speech was missed."""
    try:
        weights = _silero_weights()
        if weights is not None:
            return _Silero(weights)
        if importlib.util.find_spec("faster_whisper") and importlib.util.find_spec("onnxruntime"):
            return _faster_whisper_probs
    except Exception as exc:  # noqa: BLE001 - without it the second listen hears what it did
        _log.warning("vad.unavailable", error=f"{type(exc).__name__}: {exc}")
    return None


def chunks_from_probs(probs: list[float], n_samples: int, s: VadSettings) -> list[tuple[int, int]]:
    """Silero's ``get_speech_timestamps`` (as faster-whisper calls it): stretches of
    speech in samples, each padded, merged across pauses shorter than twice the pad."""
    min_speech = SAMPLE_RATE * s.min_speech_ms // 1000
    min_silence = SAMPLE_RATE * s.min_silence_ms // 1000
    pad = SAMPLE_RATE * s.speech_pad_ms // 1000
    neg = s.threshold - 0.15
    speeches: list[list[int]] = []
    start, temp_end, triggered = 0, 0, False
    for i, p in enumerate(probs):
        cur = i * WINDOW
        if p >= s.threshold and temp_end:
            temp_end = 0
        if p >= s.threshold and not triggered:
            triggered, start = True, cur
            continue
        if p < neg and triggered:
            if not temp_end:
                temp_end = cur
            if cur - temp_end < min_silence:
                continue
            if temp_end - start > min_speech:
                speeches.append([start, temp_end])
            triggered, temp_end = False, 0
    if triggered and n_samples - start > min_speech:
        speeches.append([start, n_samples])
    for i, sp in enumerate(speeches):
        if i == 0:
            sp[0] = max(0, sp[0] - pad)
        if i < len(speeches) - 1:
            gap = speeches[i + 1][0] - sp[1]
            if gap < 2 * pad:
                sp[1] += gap // 2
                speeches[i + 1][0] = max(0, speeches[i + 1][0] - gap // 2)
            else:
                sp[1] = min(n_samples, sp[1] + pad)
                speeches[i + 1][0] = max(0, speeches[i + 1][0] - pad)
        else:
            sp[1] = min(n_samples, sp[1] + pad)
    return [(a, b) for a, b in speeches]


def speech_chunks(audio: Any, s: VadSettings | None = None) -> list[tuple[int, int]]:
    return chunks_from_probs(speech_probs(audio), len(audio), s or VadSettings())


class TimeMap:
    """Packed time (seconds into the speech-only audio) -> the file's own time."""

    def __init__(self, chunks: list[tuple[int, int]]) -> None:
        self.packed_starts: list[float] = []
        self.orig_starts: list[float] = []
        at = 0
        for a, b in chunks:
            self.packed_starts.append(at / SAMPLE_RATE)
            self.orig_starts.append(a / SAMPLE_RATE)
            at += b - a
        self.packed_sec = at / SAMPLE_RATE

    def __call__(self, t: float, *, end: bool = False) -> float:
        """``end``: the time ends something (a sentence, a word), so one exactly at a cut
        belongs to the stretch before it, not after the removed pause."""
        if not self.packed_starts:
            return t
        find = bisect.bisect_left if end else bisect.bisect_right
        i = max(0, find(self.packed_starts, t) - 1)
        return round(self.orig_starts[i] + (t - self.packed_starts[i]), 3)


def pack(audio: Any, chunks: list[tuple[int, int]]) -> tuple[Any, TimeMap]:
    """The speech of ``audio`` end to end, and the map back to its own timeline."""
    import numpy as np

    if not chunks:
        return np.zeros(0, np.float32), TimeMap([])
    return np.concatenate([audio[a:b] for a, b in chunks]), TimeMap(chunks)
