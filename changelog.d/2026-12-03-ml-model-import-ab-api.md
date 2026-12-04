### Added

- **Custom model import, pipeline activation wiring, A/B eval gate, and `/api/ml/*` admin API.**
  Added `maktaba-pipeline ml import-model` (safetensors-only verification, `embedding_dim == 384`
  enforcement, atomic swap, active-slug overwrite protection) and `maktaba-pipeline ml compare`,
  wired `rules.transcription.custom_model` and `rules.search.custom_embed_model` end to end with
  portable model fingerprints (`custom:<slug>` for STT across MLX/CT2 and
  `custom:<slug>@<sha256_tree>` for embedders), keyed `segment_embeddings` by `(segment_id, model)`
  with cached rollout cutover resolution and post-cutover old-model pruning so videos stay
  searchable throughout an embedder rollout, added graceful fallback/deferral when a custom model
  is absent on a worker or search settings cannot be read, bounded eval-sampler voiceprint lookups
  to pass-2 batches, and added on-disk verified registration, A/B-gated activation with explicit
  lazy `reprocess_mode`, and `/api/ml/models/{id}/deactivate` using the normal rules write path.
