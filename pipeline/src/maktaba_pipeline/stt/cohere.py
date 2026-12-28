"""The models :mod:`maktaba_pipeline.stt.refine` uses: Cohere Transcribe Arabic and the
CAMeL Tools MSA dictionary. Cohere runs on the GPU of this machine's Whisper engine
(:mod:`.engine`): on MLX (through ``mlx-audio``) on Apple Silicon, and through transformers
on torch's CUDA on Windows and Linux (:mod:`.cohere_cuda`, story 38.9).

Both load once per process, on first use, and both are optional: a worker without the
packages, the model (a gated Hugging Face repo: the home accepts its licence and logs in
once with ``hf auth login``, then publishes a copy to the share that the other machines
load from, :mod:`~.model_share`) or the dictionary's data (``camel_data -i morphology-db-msa-r13``,
fetched here on first use) stores Whisper's transcript as it is and says why in the
transcript's metadata. So does a Windows or Linux machine without an NVIDIA GPU that holds
the model (beside Whisper, or with Whisper off it while it runs, :mod:`.gpu_turns`:
:func:`unavailable`), and, until the model is loaded, one whose GPU has too little free
memory for it at that moment.
"""

from __future__ import annotations

import gc
import importlib.util
import os
import threading
import time
import weakref
from concurrent.futures import ThreadPoolExecutor
from dataclasses import dataclass
from functools import lru_cache
from pathlib import Path
from typing import Any

from .. import idle
from ..log import get_logger
from . import engine, model_share
from .settings import WhisperSettings

__all__ = [
    "DEFAULT_MODEL",
    "CamelDictionary",
    "CohereRecogniser",
    "Recogniser",
    "dictionary",
    "load_failure",
    "forget_failure",
    "loaded",
    "loaded_recogniser",
    "loaded_recogniser_all",
    "reap_idle",
    "recogniser",
    "unavailable",
]

_log = get_logger()

DEFAULT_MODEL = "CohereLabs/cohere-transcribe-arabic-07-2026"

#: an Arabic stretch of 28 s is about 80 words, ~200 tokens
_MAX_TOKENS = 448


class CohereRecogniser:
    """On MLX: one loaded model on its own thread; :meth:`__call__` hears stretches of 16 kHz
    mono float32 audio (NumPy). MLX ties a GPU stream to the thread that made it, so
    the model is loaded and run on one dedicated thread, like Whisper's
    (:class:`~maktaba_pipeline.stt.batched.BatchedTranscriber`); calls queue for it."""

    def __init__(
        self,
        model_id: str,
        path: Path | None = None,
        *,
        source: str = "hf",
        settings: WhisperSettings | None = None,
    ) -> None:
        self.model_id = model_id
        #: where the weights came from: ``hf`` (Hugging Face) or ``share`` (the home's copy)
        self.source = source
        self._path = path
        #: Whisper's settings: MLX's memory limits and the idle time (:mod:`.mlx_memory`)
        self.settings = settings
        #: when it last heard anything, and how many calls are hearing now: an idle one lets
        #: its model go (:func:`reap_idle`) and loads it again for its next call
        self.last_used = time.monotonic()
        self.unloads = 0
        self._users = 0
        self._use = threading.Lock()
        self._gpu = ThreadPoolExecutor(max_workers=1, thread_name_prefix="cohere")
        try:
            self._model: Any = self._gpu.submit(self._start).result()
        except BaseException:
            self._gpu.shutdown(wait=False)
            raise

    def _start(self) -> Any:
        """On the model's thread: MLX's limits for the process (the second listen may load
        before Whisper does, and MLX's cache is unbounded until they are set), then the
        model."""
        mx = _mlx()
        if mx is not None:
            from .mlx_memory import apply_limits

            apply_limits(mx, self.settings)
        return self._load()

    def _load(self) -> Any:
        from mlx_audio.stt.utils import (  # type: ignore[import-untyped,import-not-found,unused-ignore]
            load,
        )

        return load(str(self._path) if self._path is not None else self.model_id)

    def __call__(self, stretches: list[Any]) -> list[str]:
        """The text of each stretch (each at most 30 s), decoded together in batches."""
        with self._use:
            self._users += 1
        try:
            return self._gpu.submit(self._hear_loaded, stretches).result()
        finally:
            with self._use:
                self._users -= 1
                self.last_used = time.monotonic()

    def touch(self) -> None:
        """Handed out again (:func:`recogniser`): not idle."""
        with self._use:
            self.last_used = time.monotonic()

    def unload_if_idle(self, now: float, idle_s: float) -> bool:
        """Let the model go when nothing has used it for ``idle_s`` (on its own thread:
        MLX's stream is that thread's), and MLX's freed buffers with it. A call meanwhile
        waits for it, then loads the model again. True when it let it go."""
        with self._use:
            if self._model is None or self._users or now - self.last_used < idle_s:
                return False

            def drop() -> None:
                from .mlx_memory import release

                self._model = None
                release(_mlx(), self.model_id, now - self.last_used, source=self.source)

            self._gpu.submit(drop).result()
            self.unloads += 1
            return True

    def _hear_loaded(self, stretches: list[Any]) -> list[str]:
        """On the model's thread: the model loaded again if it was let go while idle."""
        if self._model is None:
            t0 = time.monotonic()
            self._model = self._start()
            _log.info(
                "cohere.reloaded", model=self.model_id, seconds=round(time.monotonic() - t0, 1)
            )
        return self._hear(stretches)

    def _hear(self, stretches: list[Any]) -> list[str]:
        """On the model's thread. Uses the model's own batch decoder
        (``_transcribe_waveforms_batched``, pinned with mlx-audio 0.5.9) so a file's
        stretches share GPU passes; without it, one ``generate`` per stretch."""
        import mlx.core as mx  # type: ignore[import-untyped,import-not-found,unused-ignore]

        batched = getattr(self._model, "_transcribe_waveforms_batched", None)
        if batched is None:
            return [
                str(self._model.generate(a, language="ar", max_tokens=_MAX_TOKENS).text).strip()
                for a in stretches
            ]
        texts, _counts, _prompt = batched(
            [mx.array(a, dtype=mx.float32) for a in stretches],
            language="ar",
            punctuation=True,
            batch_size=self._model._resolve_batch_size(None),
            max_tokens=_MAX_TOKENS,
        )
        out = [str(t).strip() for t in texts]
        from .mlx_memory import trim

        # what Whisper does after each pass: the decode's freed buffers back past the cap
        trim(mx, self.settings)
        return out


def _mlx() -> Any:
    """``mlx.core``, or None where MLX is not installed."""
    try:
        import mlx.core as mx  # type: ignore[import-untyped,import-not-found,unused-ignore]
    except ImportError:
        return None
    return mx


#: a loaded recogniser: :class:`CohereRecogniser` on MLX, :class:`.cohere_cuda.CudaRecogniser`
#: on CUDA. Both hear a list of stretches and say where the weights came from (``source``)
Recogniser = Any

_REC: dict[str, Recogniser] = {}
_REC_LOCK = threading.Lock()

#: a failed load (no licence and no copy on the share, files that would not load) is not
#: tried again for this long, doubling each time up to RETRY_MAX_S: a load takes 20-26 s
#: (measured on CUDA), and every file would pay it. A token added, a copy published or a
#: GPU freed is seen at the next try (a restart tries at once).
RETRY_AFTER_S = 600.0
RETRY_MAX_S = 6 * 3600.0


class NoRoom(RuntimeError):
    """The GPU has no room for the second listen now (other programs hold its memory):
    waited out like a failed load, but a relisten job that meets it gives itself back
    instead of spending one of its video's tries."""


@dataclass
class _Failure:
    message: str
    at: float
    tries: int
    #: no room on the GPU, not a load that failed
    no_room: bool = False

    def wait_s(self) -> float:
        return min(RETRY_MAX_S, RETRY_AFTER_S * 2.0 ** (self.tries - 1))


_FAILED: dict[str, _Failure] = {}
#: the clock of the backoff (tests replace it)
_clock = time.monotonic


_PUBLISHED: set[str] = set()


def unavailable(device: str | None = None) -> str | None:
    """Why this machine has no second listen at all, or None: its transcripts then keep
    Whisper's words, and ``models download`` fetches neither the model nor the dictionary.
    Apple Silicon always has one; Windows and Linux need torch's CUDA and an NVIDIA GPU that
    holds the model, beside Whisper or taking turns with it (:func:`.cohere_cuda.problem`).
    ``device`` is Whisper's (``MAKTABA_STT_DEVICE`` when not given)."""
    if engine.current() == engine.MLX:
        return None
    from . import cohere_cuda

    if device is None:
        device = os.environ.get("MAKTABA_STT_DEVICE") or "auto"
    return cohere_cuda.problem(device)


def recogniser(
    model_id: str,
    share: Path | None = None,
    settings: WhisperSettings | None = None,
    *,
    beside_whisper: bool = True,
) -> Recogniser:
    """The process's recogniser for ``model_id``, loaded on first use: from Hugging Face,
    else from the copy on ``share`` (the share's models folder, :mod:`~.model_share`).
    Raises when the package is missing or neither has the model, and on CUDA when the GPU
    has no room for it now. A failed load and a GPU without room alike are not tried again
    until their backoff is over (:func:`load_failure`). A Hugging Face load publishes the
    snapshot to ``share`` (once per process, on a thread of its own). ``settings`` are
    Whisper's: on CUDA the second listen uses its GPU and leaves room for its batch, unless
    the two take turns on it (``beside_whisper`` False, :mod:`.gpu_turns`)."""
    cuda = engine.current() != engine.MLX
    why = unavailable(settings.device if settings is not None and cuda else None)
    if why is not None:
        raise RuntimeError(why)
    if not cuda and importlib.util.find_spec("mlx_audio") is None:
        raise RuntimeError("mlx-audio is not installed (the stt extra)")
    with _REC_LOCK:
        rec = _REC.get(model_id)
        touch = getattr(rec, "touch", None)
        if callable(touch):
            touch()
        if rec is None:
            failed = load_failure(model_id)
            if failed is not None:
                raise (NoRoom if _FAILED[model_id].no_room else RuntimeError)(failed)
            if cuda:
                from . import cohere_cuda

                # a GPU without room (one that also drives a desktop) stays so for a while:
                # it waits out its backoff like a failed load, so that a worker does not
                # make every transcript without its second listen meanwhile
                try:
                    full = cohere_cuda.room(
                        model_id, settings or WhisperSettings(), beside_whisper=beside_whisper
                    )
                except Exception as exc:  # noqa: BLE001 - the driver's answer: no room known
                    full = f"the GPU's free memory could not be read: {type(exc).__name__}: {exc}"
                if full is not None:
                    _failed(model_id, full, "cohere.no_room", no_room=True)
                    raise NoRoom(full)
            try:
                rec = _REC[model_id] = _open(model_id, share, settings, beside_whisper)
            except Exception as exc:
                _failed(model_id, f"{type(exc).__name__}: {exc}", "cohere.load_failed")
                raise
            _FAILED.pop(model_id, None)
            if model_id not in _KEPT:
                _KEPT.add(model_id)
                idle.keep(model_id, idle.BACKGROUND, loaded=lambda: _holds(model_id))
            _start_reaper(settings)
        return rec


#: the models :mod:`maktaba_pipeline.idle` was told of (once each)
_KEPT: set[str] = set()


def _holds(model_id: str) -> bool:
    """The model's weights are in this process now."""
    return getattr(_REC.get(model_id), "_model", None) is not None


def _drop_idle_cuda(now: float, idle_s: float) -> list[str]:
    """Forget each CUDA recogniser nobody has used for ``idle_s``: its memory goes with it.
    One a job still holds (between its calls) stays the process's: forgotten, it would keep
    its weights while the next job loaded them a second time."""
    from .mlx_memory import release

    gone: list[str] = []
    with _REC_LOCK:
        for model_id in list(_REC):
            idle_for = getattr(_REC[model_id], "idle_for", None)
            if not callable(idle_for) or (unused := idle_for(now)) < idle_s:
                continue
            del idle_for  # bound to the recogniser: a reference to it
            held = weakref.ref(_REC.pop(model_id))
            gc.collect()
            still = held()
            if still is not None:
                _REC[model_id] = still
                continue
            release(None, model_id, unused, engine="torch")
            gone.append(model_id)
    if gone:
        from . import cohere_cuda

        cohere_cuda.empty_cache()
    return gone


def reap_idle(now: float | None = None, settings: WhisperSettings | None = None) -> list[str]:
    """Let each recogniser nobody has used for ``unload_idle_s`` (:mod:`.mlx_memory`) drop
    its model. An MLX one stays the process's recogniser and loads the model again for its
    next call; a CUDA one is forgotten, so that the next job asks for the GPU's room again.
    The models let go."""
    from .mlx_memory import unload_idle_s

    idle_s = unload_idle_s(settings)
    if idle_s <= 0:
        return []
    now = time.monotonic() if now is None else now
    with _REC_LOCK:
        recs = [r for r in _REC.values() if isinstance(r, CohereRecogniser)]
    mlx = [r.model_id for r in recs if r.unload_if_idle(now, idle_s)]
    return mlx + _drop_idle_cuda(now, idle_s)


#: the running reaper, if any (changed only under ``_REC_LOCK``)
_REAPER: list[threading.Thread] = []


def _start_reaper(settings: WhisperSettings | None) -> None:
    """One thread per process that lets idle recognisers' models go, for the life of the
    process. Called under ``_REC_LOCK``."""
    from .mlx_memory import unload_idle_s

    idle_s = unload_idle_s(settings)
    if idle_s <= 0 or _REAPER:
        return

    def run() -> None:
        while True:
            time.sleep(min(60.0, max(1.0, idle_s / 4)))
            try:
                reap_idle(settings=settings)
            except Exception:  # noqa: BLE001 - the next round tries again
                _log.warning("cohere.reap_failed", exc_info=True)

    t = threading.Thread(target=run, name="cohere-reaper", daemon=True)
    _REAPER[:] = [t]
    t.start()


def _failed(model_id: str, message: str, event: str, no_room: bool = False) -> None:
    """Remember that ``model_id`` did not load here (``message``; ``no_room``: the GPU had
    no room for it), one more try than the last time: :func:`load_failure` says so until
    its backoff is over."""
    before = _FAILED.get(model_id)
    f = _Failure(message[:300], _clock(), 1 if before is None else before.tries + 1, no_room)
    _FAILED[model_id] = f
    _log.warning(event, model=model_id, error=f.message, retry_s=f.wait_s())


def load_failure(model_id: str) -> str | None:
    """Why ``model_id`` is not loaded here for now: its last load failed, and it is not
    tried again until its backoff is over (:data:`RETRY_AFTER_S`); None otherwise."""
    f = _FAILED.get(model_id)
    if f is None:
        return None
    left = f.at + f.wait_s() - _clock()
    if left <= 0:
        return None
    return f"{f.message} (tried {f.tries}x; next try in {round(left / 60)} min)"


def forget_failure(model_id: str) -> None:
    """Forget ``model_id``'s last failed load or missing room: the next use tries at once
    (the GPU was made room on: Whisper is off it in the second listen's turn)."""
    _FAILED.pop(model_id, None)


def loaded(model_id: str) -> bool:
    """The process has ``model_id`` loaded already (no need to look for the share)."""
    return model_id in _REC


def loaded_recogniser(model_id: str) -> Recogniser | None:
    """The process's recogniser for ``model_id`` when it is loaded, else None."""
    return _REC.get(model_id)


def loaded_recogniser_all() -> list[Recogniser]:
    """Every recogniser the process has loaded."""
    return list(_REC.values())


def _new(
    model_id: str,
    path: Path | None,
    source: str,
    settings: WhisperSettings | None,
    beside_whisper: bool = True,
) -> Recogniser:
    """A recogniser on this machine's engine."""
    if engine.current() == engine.MLX:
        return CohereRecogniser(model_id, path, source=source, settings=settings)
    from .cohere_cuda import CudaRecogniser

    return CudaRecogniser(
        model_id, path, source=source, settings=settings, beside_whisper=beside_whisper
    )


def _open(
    model_id: str,
    share: Path | None,
    settings: WhisperSettings | None = None,
    beside_whisper: bool = True,
) -> Recogniser:
    try:
        rec = _new(model_id, None, "hf", settings, beside_whisper)
    except Exception as hf_exc:  # noqa: BLE001 - gated, not logged in, offline: the share
        if engine.current() != engine.MLX:
            from .cohere_cuda import LoadError

            if isinstance(hf_exc, LoadError):  # here, but it would not load: no copy either
                raise
        try:
            path = model_share.from_share(model_id, share)
        except (OSError, ValueError, model_share.ShareModelError) as exc:
            raise RuntimeError(
                f"Hugging Face: {type(hf_exc).__name__}: {hf_exc} | share: {exc}"
            ) from hf_exc
        _log.info("stt.model_from_share", model=model_id, folder=str(path), hf_error=str(hf_exc))
        return _new(model_id, path, "share", settings, beside_whisper)
    if share is not None and model_id not in _PUBLISHED:
        _PUBLISHED.add(model_id)
        threading.Thread(
            target=model_share.publish_from_cache,
            args=(model_id, share),
            name="cohere-publish",
            daemon=True,
        ).start()
    return rec


class CamelDictionary:
    """Spelling from CAMeL Tools' MSA analyser: the most likely analysis's word,
    undiacritised; on a tie, the candidate closest to the word as heard."""

    def __init__(self, data_dir: str = "") -> None:
        from camel_tools.morphology.analyzer import (  # type: ignore[import-untyped,import-not-found,unused-ignore]
            Analyzer,
        )
        from camel_tools.morphology.database import (  # type: ignore[import-untyped,import-not-found,unused-ignore]
            MorphologyDB,
        )
        from camel_tools.utils.dediac import (  # type: ignore[import-untyped,import-not-found,unused-ignore]
            dediac_ar,
        )

        from ..language_packs.ar import morphology

        # one analyser per process: the Arabic language pack's (Epic 52, story 52.4), when
        # it loaded; else this dictionary's own, from the data folder it is given
        shared = morphology.analyser()
        if shared is not None:
            self._an = shared
        else:
            db_file = _camel_db_file(data_dir)
            db = (
                MorphologyDB(str(db_file)) if db_file else MorphologyDB.builtin_db("calima-msa-r13")
            )
            self._an = Analyzer(db, backoff="NONE")
        self._dediac = dediac_ar
        self._lock = morphology.LOCK if shared is not None else threading.Lock()

    @lru_cache(maxsize=65_536)  # noqa: B019 - one instance per process, never freed
    def spell(self, word: str) -> str | None:
        with self._lock:
            analyses = self._an.analyze(word)
        best: dict[str, float] = {}
        for a in analyses:
            s = self._dediac(str(a.get("diac", "")))
            if s:
                best[s] = max(best.get(s, -99.0), float(a.get("pos_lex_logprob", -99.0)))
        if not best:
            return None
        top = max(best.values())
        tied = [s for s, p in best.items() if p == top]
        return max(tied, key=lambda s: _closeness(s, word))


def _closeness(a: str, b: str) -> int:
    """Letters in place: «إلى» is closer to «الى» than «إلي» is."""
    return sum(x == y for x, y in zip(a, b, strict=False))


def _camel_db_file(data_dir: str) -> Path | None:
    """The MSA database inside a CAMeL Tools data folder (``CAMELTOOLS_DATA``), or None
    (no folder named, or not in it: CAMeL Tools then finds its own)."""
    if not data_dir:
        return None
    d = Path(data_dir)
    for f in (d / "data" / "morphology_db" / "calima-msa-r13" / "morphology.db",):
        if f.is_file():
            return f
    return next(iter(sorted(d.glob("**/calima-msa-r13/morphology.db"))), None)


def camel_data() -> str:
    """``CAMELTOOLS_DATA`` as it stands now: a folder inside the model.refine pack follows
    the pack's ``current`` pointer, so an updated dictionary is used without a restart
    (#637)."""
    from ..pack_paths import follow

    raw = (os.environ.get("CAMELTOOLS_DATA") or "").strip()
    return follow(raw) if raw else ""


#: the process's dictionary and the data folder it was read from
_DICT: list[tuple[str, CamelDictionary | None]] = []
#: a data folder the dictionary failed to load from, and when (monotonic): while a
#: working dictionary is kept, it is tried again after :data:`DICT_RETRY_S`
_DICT_FAILED: list[tuple[str, float]] = []
DICT_RETRY_S = 300.0


def dictionary() -> CamelDictionary | None:
    """The process's dictionary, or None when CAMeL Tools or its data is missing (the
    data is fetched once, on first use, outside the packs and never while offline). Read
    again when its data folder moved (a newer model.refine pack became current); a new
    folder that fails to load keeps the dictionary in use and is tried again later."""
    want = camel_data()
    if _DICT and _DICT[0][0] == want:
        return _DICT[0][1]
    if (
        _DICT
        and _DICT[0][1] is not None
        and _DICT_FAILED
        and _DICT_FAILED[0][0] == want
        and time.monotonic() - _DICT_FAILED[0][1] < DICT_RETRY_S
    ):
        return _DICT[0][1]  # the new folder failed a moment ago: keep the one in use
    with _REC_LOCK:
        if _DICT and _DICT[0][0] == want:
            return _DICT[0][1]
        before = _DICT[0] if _DICT else None
        d: CamelDictionary | None = None
        if importlib.util.find_spec("camel_tools") is not None:
            d = _load_dictionary(want)
        if d is None and before is not None and before[1] is not None:
            # the new pack's folder did not load (it may be half placed, or the folder
            # named is gone): keep the one that works, try again later (#637)
            _DICT_FAILED[:] = [(want, time.monotonic())]
            if before[0]:
                os.environ["CAMELTOOLS_DATA"] = before[0]
            _log.warning("stt.dictionary_reload_failed", data=want, kept=before[0])
            return before[1]
        if before is not None:
            _log.info("stt.dictionary_reloaded", data=want, was=before[0], loaded=d is not None)
        _DICT[:] = [(want, d)]
        _DICT_FAILED.clear()
        return d


def _load_dictionary(want: str) -> CamelDictionary | None:
    """The dictionary of ``want``, or None. A folder outside the packs that lacks the data
    gets it downloaded once (CAMeL Tools' catalogue), unless offline (#640). A folder
    inside a pack is never created or written: the pack's install places it, and an old
    version's folder may already be deleted."""
    from .. import offline, pack_paths

    if want:
        os.environ["CAMELTOOLS_DATA"] = want
    in_pack = pack_paths.inside(want)
    if not in_pack:
        from ..model_dirs import ensure_camel_data

        ensure_camel_data()
    try:
        return _new_dictionary(want)
    except Exception:  # noqa: BLE001 - the data may be missing: fetch it once
        if in_pack or offline.offline():
            _log.warning("stt.dictionary_unavailable", data=want, offline=offline.offline(),
                         in_pack=in_pack, exc_info=True)  # fmt: skip
            return None
    try:
        from camel_tools.data import (  # type: ignore[import-untyped,import-not-found,unused-ignore]
            CATALOGUE,
        )

        CATALOGUE.download_package("morphology-db-msa-r13")
        return _new_dictionary(want)
    except Exception:  # noqa: BLE001 - spell as heard
        _log.warning("stt.dictionary_unavailable", exc_info=True)
        return None


def _new_dictionary(data_dir: str) -> CamelDictionary:
    return CamelDictionary(data_dir)
