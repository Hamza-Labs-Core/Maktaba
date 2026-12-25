"""CI unit tests for Google Colab training notebooks and validate_notebooks.py (Story 61.07)."""

from __future__ import annotations

import ast
import importlib.util
import json
from pathlib import Path
from typing import Any

import numpy as np
import pytest

pytestmark = pytest.mark.unit

REPO_ROOT = Path(__file__).resolve().parents[3]
VALIDATOR_PATH = REPO_ROOT / "tools" / "ml" / "validate_notebooks.py"
NOTEBOOKS_DIR = REPO_ROOT / "tools" / "ml" / "notebooks"


def _load_validator() -> Any:
    spec = importlib.util.spec_from_file_location("maktaba_validate_notebooks", VALIDATOR_PATH)
    assert spec is not None and spec.loader is not None
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    return mod


_VALIDATOR = _load_validator()


def test_colab_notebooks_pass_schema_syntax_secret_and_training_invariants() -> None:
    assert (NOTEBOOKS_DIR / "whisper_turbo_finetune.ipynb").is_file()
    assert (NOTEBOOKS_DIR / "embedder_finetune.ipynb").is_file()
    errors = _VALIDATOR.validate_directory(NOTEBOOKS_DIR)
    assert errors == [], "\n".join(errors)
    assert _VALIDATOR.main([str(NOTEBOOKS_DIR)]) == 0


def test_validator_rejects_secrets_outputs_syntax_and_missing_markers(tmp_path: Path) -> None:
    mod = _load_validator()
    bad_nb = {
        "nbformat": 4,
        "nbformat_minor": 5,
        "metadata": {},
        "cells": [
            {
                "cell_type": "code",
                "execution_count": 1,
                "metadata": {},
                "outputs": [{"output_type": "stream", "text": ["leaked"]}],
                "source": [
                    'API_KEY = "AIzaSyA123456789012345678901234567890"\n',
                    "def broken(:\n",
                ],
            }
        ],
    }
    p = tmp_path / "bad.ipynb"
    p.write_text(json.dumps(bad_nb), encoding="utf-8")
    errors = mod.validate_notebook(p)
    joined = "\n".join(errors)
    assert "Google API key" in joined
    assert "empty outputs" in joined
    assert "execution_count=null" in joined
    assert "syntax error" in joined
    assert "leakage_check_passed" in joined
    assert "resume_from_checkpoint" in joined
    assert "maktaba-model.json" in joined


def test_validator_catches_whisper_fp16_load_missing_labels_and_raw_mlx(tmp_path: Path) -> None:
    mod = _load_validator()
    bad_whisper = {
        "nbformat": 4,
        "nbformat_minor": 5,
        "metadata": {},
        "cells": [
            {
                "cell_type": "code",
                "execution_count": None,
                "metadata": {},
                "outputs": [],
                "source": [
                    "# leakage_check_passed resume_from_checkpoint\n",
                    "# maktaba-model.json safetensors\n",
                    "base_model = WhisperForConditionalGeneration.from_pretrained(\n",
                    "    'm', torch_dtype=torch.float16\n",
                    ")\n",
                    "args = Seq2SeqTrainingArguments(output_dir='/tmp', fp16=True)\n",
                ],
            }
        ],
    }
    p = tmp_path / "whisper_bad.ipynb"
    p.write_text(json.dumps(bad_whisper), encoding="utf-8")
    joined = "\n".join(mod.validate_notebook(p))
    assert "torch_dtype=torch.float32" in joined
    assert "label_names=['labels']" in joined
    assert "30-second audio limit" in joined
    assert "448-token label limit" in joined
    assert "swapaxes(1, 2)" in joined
    assert "n_audio_ctx" in joined


def test_validator_catches_embedder_ragged_negatives_and_missing_no_duplicates(
    tmp_path: Path,
) -> None:
    mod = _load_validator()
    bad_embedder = {
        "nbformat": 4,
        "nbformat_minor": 5,
        "metadata": {},
        "cells": [
            {
                "cell_type": "code",
                "execution_count": None,
                "metadata": {},
                "outputs": [],
                "source": [
                    "# leakage_check_passed resume_from_checkpoint\n",
                    "# maktaba-model.json safetensors\n",
                    "if idx < len(negs):\n",
                    "    rec[f'negative_{idx}'] = negs[idx]\n",
                    "args = SentenceTransformerTrainingArguments(output_dir='/tmp')\n",
                    "model.save_pretrained('/tmp')\n",
                ],
            }
        ],
    }
    p = tmp_path / "embedder_bad.ipynb"
    p.write_text(json.dumps(bad_embedder), encoding="utf-8")
    joined = "\n".join(mod.validate_notebook(p))
    assert "NO_DUPLICATES" in joined
    assert "ragged negative" in joined
    assert "safe_serialization=True" in joined


def test_whisper_notebook_hf_to_mlx_converter_remaps_keys_conv1d_and_dims() -> None:
    """Execute the actual hf_to_mlx_whisper helper from the notebook against synthetic weights."""
    nb = json.loads((NOTEBOOKS_DIR / "whisper_turbo_finetune.ipynb").read_text(encoding="utf-8"))
    export_src = "".join(nb["cells"][-1]["source"])
    tree = ast.parse(export_src)
    fn_nodes: list[ast.stmt] = [
        n for n in tree.body if isinstance(n, ast.FunctionDef) and n.name == "hf_to_mlx_whisper"
    ]
    assert len(fn_nodes) == 1

    class _FakeTensor:
        def __init__(self, arr: np.ndarray[Any, Any]) -> None:
            self._arr = arr

        @property
        def ndim(self) -> int:
            return int(self._arr.ndim)

        @property
        def shape(self) -> tuple[int, ...]:
            return tuple(int(x) for x in self._arr.shape)

        def detach(self) -> _FakeTensor:
            return self

        def to(self, _device: str, dtype: Any = None) -> _FakeTensor:
            return _FakeTensor(self._arr.astype(np.float16))

        def swapaxes(self, a: int, b: int) -> _FakeTensor:
            return _FakeTensor(self._arr.swapaxes(a, b))

        def contiguous(self) -> _FakeTensor:
            return _FakeTensor(np.ascontiguousarray(self._arr))

    class _FakeTorch:
        float16 = np.float16
        Tensor = _FakeTensor

    ns: dict[str, Any] = {"torch": _FakeTorch, "Any": Any}
    mod_ast = ast.Module(body=fn_nodes, type_ignores=[])
    exec(compile(mod_ast, "<whisper_notebook>", "exec"), ns)
    hf_to_mlx_whisper = ns["hf_to_mlx_whisper"]

    hf_state = {
        "model.encoder.conv1.weight": _FakeTensor(np.zeros((16, 8, 3), dtype=np.float32)),
        "model.encoder.conv1.bias": _FakeTensor(np.zeros((16,), dtype=np.float32)),
        "model.encoder.conv2.weight": _FakeTensor(np.zeros((16, 16, 3), dtype=np.float32)),
        "model.encoder.embed_positions.weight": _FakeTensor(np.zeros((10, 16), dtype=np.float32)),
        "model.encoder.layers.0.self_attn.q_proj.weight": _FakeTensor(
            np.zeros((16, 16), dtype=np.float32)
        ),
        "model.encoder.layers.0.self_attn_layer_norm.weight": _FakeTensor(
            np.zeros((16,), dtype=np.float32)
        ),
        "model.encoder.layers.0.fc1.weight": _FakeTensor(np.zeros((64, 16), dtype=np.float32)),
        "model.encoder.layers.0.fc2.weight": _FakeTensor(np.zeros((16, 64), dtype=np.float32)),
        "model.encoder.layers.0.final_layer_norm.weight": _FakeTensor(
            np.zeros((16,), dtype=np.float32)
        ),
        "model.encoder.layer_norm.weight": _FakeTensor(np.zeros((16,), dtype=np.float32)),
        "model.decoder.embed_tokens.weight": _FakeTensor(np.zeros((32, 16), dtype=np.float32)),
        "model.decoder.embed_positions.weight": _FakeTensor(np.zeros((12, 16), dtype=np.float32)),
        "model.decoder.layers.0.encoder_attn.k_proj.weight": _FakeTensor(
            np.zeros((16, 16), dtype=np.float32)
        ),
        "model.decoder.layers.0.encoder_attn_layer_norm.weight": _FakeTensor(
            np.zeros((16,), dtype=np.float32)
        ),
        "model.decoder.layer_norm.weight": _FakeTensor(np.zeros((16,), dtype=np.float32)),
        "proj_out.weight": _FakeTensor(np.zeros((32, 16), dtype=np.float32)),
    }
    hf_cfg = {
        "num_mel_bins": 8,
        "max_source_positions": 10,
        "d_model": 16,
        "encoder_attention_heads": 4,
        "encoder_layers": 2,
        "vocab_size": 32,
        "max_target_positions": 12,
        "decoder_attention_heads": 4,
        "decoder_layers": 1,
    }

    mlx_state, mlx_cfg = hf_to_mlx_whisper(hf_state, hf_cfg)

    assert mlx_cfg == {
        "model_type": "whisper",
        "n_mels": 8,
        "n_audio_ctx": 10,
        "n_audio_state": 16,
        "n_audio_head": 4,
        "n_audio_layer": 2,
        "n_vocab": 32,
        "n_text_ctx": 12,
        "n_text_state": 16,
        "n_text_head": 4,
        "n_text_layer": 1,
    }
    assert mlx_state["encoder.conv1.weight"].shape == (16, 3, 8)
    assert mlx_state["encoder.conv2.weight"].shape == (16, 3, 16)
    assert "encoder.blocks.0.attn.query.weight" in mlx_state
    assert "encoder.blocks.0.attn_ln.weight" in mlx_state
    assert "encoder.blocks.0.mlp1.weight" in mlx_state
    assert "encoder.blocks.0.mlp2.weight" in mlx_state
    assert "encoder.blocks.0.mlp_ln.weight" in mlx_state
    assert "encoder.ln_post.weight" in mlx_state
    assert "decoder.token_embedding.weight" in mlx_state
    assert "decoder.positional_embedding" in mlx_state
    assert "decoder.blocks.0.cross_attn.key.weight" in mlx_state
    assert "decoder.blocks.0.cross_attn_ln.weight" in mlx_state
    assert "decoder.ln.weight" in mlx_state
    assert "proj_out.weight" not in mlx_state
    assert "encoder.positional_embedding" not in mlx_state
    assert not any(k.startswith("model.") for k in mlx_state)
