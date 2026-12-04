### Added

- **Leakage-proof ASR and search-embedder dataset exporters and retrieval evaluator.** Added
  `maktaba-pipeline ml export-asr`, `export-embedder`, and `eval-embedder` with fail-closed
  holdout guards (videos, speakers, cross-video holdout units, and series), per-shard audio
  streaming with explicit Parquet schemas and dataset cards, an inverted-index hard-negative
  miner, and provider/model-keyed resumable checkpoints.
