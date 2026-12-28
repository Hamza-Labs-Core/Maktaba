"""What a process keeps loaded, and when it lets it go (Epic 54, story 54.53).

Every model a plugin (or the worker) loads is **kept** here, under one rule:

- it is loaded by the first job that needs it (the search's embedder is warmed at start, so
  that the first search does not wait);
- it says whether a person waits on it: :data:`INTERACTIVE` (a search, an answer) or
  :data:`BACKGROUND` (work in the queue nobody watches), as its component's ``response`` in
  the catalog does;
- with nothing to do for its response's idle time it is let go, and the next job loads it
  again. ``MAKTABA_IDLE_BACKGROUND_S`` (default 120) and ``MAKTABA_IDLE_INTERACTIVE_S``
  (default 0: it stays, so an answer never waits for a load); 0 keeps it.

What is loaded now is written to ``$MAKTABA_RUNNER_DIR/models-<pid>.json`` whenever it
changes. The supervisor reads it with the process's memory, so the Plugins page can say it.
"""

from __future__ import annotations

import contextlib
import json
import os
import threading
import time
from collections.abc import Callable, Iterator
from contextlib import contextmanager
from pathlib import Path
from typing import Any, Final, Literal

from .log import get_logger

__all__ = ["BACKGROUND", "INTERACTIVE", "Kept", "idle_seconds", "keep", "states", "sweep"]

_log = get_logger()

Response = Literal["interactive", "background"]
INTERACTIVE: Final = "interactive"
BACKGROUND: Final = "background"

_ENV = {
    BACKGROUND: ("MAKTABA_IDLE_BACKGROUND_S", 120.0),
    INTERACTIVE: ("MAKTABA_IDLE_INTERACTIVE_S", 0.0),
}


def idle_seconds(response: str) -> float:
    """Seconds without work after which what ``response`` loaded is let go (0: never)."""
    name, default = _ENV[response]
    try:
        return max(0.0, float(os.environ.get(name, "") or default))
    except ValueError:
        return default


class Kept:
    """One model this process may hold. ``loaded`` says whether it is held now; ``unload``
    lets it go (None: its owner does that itself, and this only reports it)."""

    def __init__(
        self,
        name: str,
        response: Response,
        loaded: Callable[[], bool],
        unload: Callable[[], object] | None,
        clock: Callable[[], float],
    ) -> None:
        self.name = name
        self.response = response
        self._loaded = loaded
        self._unload = unload
        self._clock = clock
        self._lock = threading.Lock()
        self._users = 0
        self.last_used = clock()
        self.unloads = 0

    @contextmanager
    def use(self) -> Iterator[None]:
        """Around every use, the load included: it is never let go under one, and a use that
        starts meanwhile waits and loads it again."""
        with self._lock:
            self._users += 1
        try:
            yield
        finally:
            with self._lock:
                self._users -= 1
                self.last_used = self._clock()

    def loaded(self) -> bool:
        return bool(self._loaded())

    def unload_if_idle(self) -> bool:
        """Let it go when it has had nothing to do for its idle time. True when it did."""
        limit = idle_seconds(self.response)
        if limit <= 0 or self._unload is None:
            return False
        with self._lock:
            idle = self._clock() - self.last_used
            if self._users or idle < limit or not self._loaded():
                return False
            self._unload()
            self.unloads += 1
        _log.info("model.unloaded", model=self.name, response=self.response, idle_s=round(idle))
        return True


_KEPT: list[Kept] = []
_LOCK = threading.Lock()
_SWEEPER: list[threading.Thread] = []
_WRITTEN: list[str] = [""]

#: how often idle models are looked for, and a change in what is loaded written
SWEEP_S = 15.0


def keep(
    name: str,
    response: Response,
    *,
    loaded: Callable[[], bool],
    unload: Callable[[], object] | None = None,
    clock: Callable[[], float] = time.monotonic,
) -> Kept:
    """Put a model under the rule. Called once for each, before it is first loaded. A model
    that is a folder of this machine is named by the folder alone."""
    if os.path.isabs(name):
        name = os.path.basename(name.rstrip("/\\")) or name
    k = Kept(name, response, loaded, unload, clock)
    with _LOCK:
        _KEPT.append(k)
        if not _SWEEPER:
            t = threading.Thread(target=_run, name="idle-models", daemon=True)
            _SWEEPER.append(t)
            t.start()
    return k


def states() -> list[dict[str, Any]]:
    """What this process may hold, and whether it holds it now; one line a name."""
    with _LOCK:
        kept = list(_KEPT)
    out: dict[str, dict[str, Any]] = {}
    for k in kept:
        row = out.setdefault(k.name, {"name": k.name, "response": k.response, "loaded": False})
        row["loaded"] = row["loaded"] or k.loaded()
    return [out[n] for n in sorted(out)]


def sweep() -> list[str]:
    """Let every idle model go and write what is loaded, if it changed. The names let go."""
    with _LOCK:
        kept = list(_KEPT)
    gone = []
    for k in kept:
        try:
            if k.unload_if_idle():
                gone.append(k.name)
        except Exception:  # noqa: BLE001 - the next sweep tries again
            _log.warning("model.unload_failed", model=k.name, exc_info=True)
    _write()
    return gone


def _write() -> None:
    folder = os.environ.get("MAKTABA_RUNNER_DIR", "")
    if not folder:
        return
    doc = json.dumps({"pid": os.getpid(), "models": states()}, sort_keys=True)
    path = Path(folder) / f"models-{os.getpid()}.json"
    if doc == _WRITTEN[0] and path.exists():
        return
    with contextlib.suppress(OSError):  # only a report: never a job's failure
        tmp = path.with_suffix(".tmp")
        tmp.write_text(doc)
        tmp.replace(path)
        _WRITTEN[0] = doc


def _run() -> None:
    while True:
        time.sleep(SWEEP_S)
        sweep()
