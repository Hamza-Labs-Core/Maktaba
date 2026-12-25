### Added

- **Custom model import, STT activation wiring, offline A/B eval, and `/api/ml/*` admin API.**
  Added `maktaba-pipeline ml import-model` for both speech-to-text and embedding models
  (safetensors-only verification, `embedding_dim == 384` enforcement, atomic swap, active-slug
  overwrite protection) and `maktaba-pipeline ml compare` (ASR and offline embedder retrieval A/B
  evaluation persisted to `eval_runs`), wired `rules.transcription.custom_model` end to end with
  portable `custom:<slug>` STT fingerprints across MLX and CTranslate2 workers (declining
  placement and deferring claimed jobs via `JobDeferred` when a worker lacks the model), bounded
  eval-sampler voiceprint lookups to pass-2 batches, and added `/api/ml/*` admin endpoints with
  on-disk verified registration, A/B-gated STT activation (explicit lazy `reprocess_mode`) and
  deactivation via `rules.PatchInTx` (embedder live activation returns `409
  embedder_activation_unsupported`, deferred to story 61.09's side-table rollout).
