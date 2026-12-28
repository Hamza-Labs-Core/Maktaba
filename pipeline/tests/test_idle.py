"""The load/unload rule every plugin's models follow (story 54.53, maktaba_pipeline/idle.py)."""

from __future__ import annotations

import json
import os
from collections.abc import Iterator
from pathlib import Path
from typing import Any

import pytest

from maktaba_pipeline import idle
from maktaba_pipeline.search.semantic import E5Embedder, get_query_embedder

pytestmark = pytest.mark.unit


@pytest.fixture(autouse=True)
def alone(monkeypatch: pytest.MonkeyPatch) -> Iterator[None]:
    """Only this test's models, no thread, no knobs set."""
    monkeypatch.setattr(idle, "_KEPT", [])
    monkeypatch.setattr(idle, "_SWEEPER", [object()])
    monkeypatch.setattr(idle, "_WRITTEN", [""])
    for name in ("MAKTABA_IDLE_BACKGROUND_S", "MAKTABA_IDLE_INTERACTIVE_S", "MAKTABA_RUNNER_DIR"):
        monkeypatch.delenv(name, raising=False)
    yield


class Clock:
    now = 1000.0

    def __call__(self) -> float:
        return self.now


class Model:
    """A model loaded by its first use."""

    def __init__(self, response: Any, clock: Clock) -> None:
        self.held = False
        self.loads = 0
        self.kept = idle.keep(
            f"m-{response}", response, loaded=lambda: self.held, unload=self.drop, clock=clock
        )

    def drop(self) -> None:
        self.held = False

    def run(self) -> None:
        with self.kept.use():
            if not self.held:
                self.held, self.loads = True, self.loads + 1


def test_background_is_let_go_and_what_a_person_waits_on_stays() -> None:
    clock = Clock()
    back, front = Model("background", clock), Model("interactive", clock)
    back.run()
    front.run()
    clock.now += 119
    assert idle.sweep() == []
    clock.now += 1
    assert idle.sweep() == ["m-background"]
    assert not back.held and front.held
    clock.now += 1_000_000
    assert idle.sweep() == [] and front.held
    back.run()  # the next job loads it again
    assert back.held and back.loads == 2


def test_never_let_go_in_use_and_the_idle_time_starts_after_it() -> None:
    clock = Clock()
    m = Model("background", clock)
    m.run()
    with m.kept.use():
        clock.now += 10_000
        assert idle.sweep() == [] and m.held
    clock.now += 119
    assert idle.sweep() == []
    clock.now += 1
    assert idle.sweep() == ["m-background"]


def test_the_knobs(monkeypatch: pytest.MonkeyPatch) -> None:
    monkeypatch.setenv("MAKTABA_IDLE_BACKGROUND_S", "0")
    monkeypatch.setenv("MAKTABA_IDLE_INTERACTIVE_S", "30")
    assert (idle.idle_seconds("background"), idle.idle_seconds("interactive")) == (0, 30)
    monkeypatch.setenv("MAKTABA_IDLE_BACKGROUND_S", "soon")
    monkeypatch.setenv("MAKTABA_IDLE_INTERACTIVE_S", "-4")
    assert (idle.idle_seconds("background"), idle.idle_seconds("interactive")) == (120, 0)


def test_one_that_fails_to_unload_does_not_keep_the_others() -> None:
    clock = Clock()

    def broken() -> None:
        raise RuntimeError("no")

    idle.keep("broken", "background", loaded=lambda: True, unload=broken, clock=clock)
    m = Model("background", clock)
    m.run()
    clock.now += 200
    assert idle.sweep() == ["m-background"]


def test_what_is_loaded_is_written_when_it_changes(
    tmp_path: Path, monkeypatch: pytest.MonkeyPatch
) -> None:
    monkeypatch.setenv("MAKTABA_RUNNER_DIR", str(tmp_path))
    clock = Clock()
    m = Model("background", clock)
    m.run()
    idle.sweep()
    path = tmp_path / f"models-{os.getpid()}.json"
    row = {"name": "m-background", "response": "background", "loaded": True}
    assert json.loads(path.read_text()) == {"pid": os.getpid(), "models": [row]}
    os.utime(path, (1, 1))
    idle.sweep()
    assert path.stat().st_mtime == 1  # the same: not written again
    path.unlink()
    idle.sweep()
    assert path.exists()  # the supervisor removed it: written again
    clock.now += 200
    idle.sweep()
    assert json.loads(path.read_text())["models"] == [{**row, "loaded": False}]


def test_the_index_s_model_goes_and_a_search_s_stays() -> None:
    class Fake:
        def encode(self, texts: list[str], **_: Any) -> list[list[float]]:
            return [[1.0] for _ in texts]

    loads: list[str] = []

    def loader(name: str, device: str) -> Fake:
        loads.append(device)
        return Fake()

    index = E5Embedder("m", device="cpu", loader=loader)
    index.embed_passages(["a"])
    index.kept.last_used -= 121
    assert idle.sweep() == ["m (index)"]
    assert index._model is None
    assert index.embed_passages(["a"]) == [[1.0]] and loads == ["cpu", "cpu"]
    assert get_query_embedder("another").kept.response == idle.INTERACTIVE
