### Added

- **Custom model import, pipeline activation wiring, A/B eval gate, and `/api/ml/*` admin API.**
  Added `maktaba-pipeline ml import-model` (safetensors-only verification, `embedding_dim == 384`
  enforcement, atomic swap, active-slug overwrite protection) and `maktaba-pipeline ml compare`,
  wired `rules.transcription.custom_model` and `rules.search.custom_embed_model` end to end with
  portable model fingerprints (`custom:<slug>` for STT across MLX/CT2 and
  `custom:<slug>@<sha256_tree>` for embedders with model-filtered vector queries), and added
  on-disk verified registration plus non-regression A/B activation gating on `/api/ml/models`.
