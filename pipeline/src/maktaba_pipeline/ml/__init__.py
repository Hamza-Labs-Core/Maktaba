"""ML evaluation, dataset export, and custom model tooling (Epic 61).

Submodules are intentionally not imported eagerly here so CLI parsing and
``maktaba-pipeline --version`` work without optional ML extras such as ``numpy``.
"""

from __future__ import annotations

__all__ = [
    "asr_dataset",
    "compare",
    "db",
    "embedder_dataset",
    "eval_sample",
    "metrics",
    "model_import",
    "retrieval_eval",
]
