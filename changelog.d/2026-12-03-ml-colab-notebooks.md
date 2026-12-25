### Added

- **ML Colab training notebooks (`tools/ml/`).** Added resumable Google Colab fine-tuning
  notebooks for `whisper-large-v3-turbo` (LoRA/Full in FP32 with mixed precision, <= 30 s
  and <= 448-token filtering, PEFT `label_names=["labels"]`, CTranslate2 and
  OpenAI/mlx-whisper remapped MLX export) and `intfloat/multilingual-e5-small`
  (fixed-width non-null negatives, `BatchSamplers.NO_DUPLICATES`, 384-d safetensors
  export), plus an AST-based notebook validator tested in the CI unit tier.
