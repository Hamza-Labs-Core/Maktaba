# Story 61.01 — Data model & migration slot 0242 for ML training and correction rules

> Epic 61 · Phase 1 · Depends on: Epic 52 (slots 0186–0188) · Gates: 61.02, 61.03, 61.04, 61.08

## Why

Stories 61.02 through 61.08 need durable storage for scoped correction rules, stratified evaluation sets and verified segment references, registered custom local models, and side-by-side A/B evaluation runs. Shipping the schema in one additive migration first keeps every later story focused and ensures node-replica copy checks (`copy_tables_pg_test.go`), `SchemaRev`, and `maktaba_worker` privileges stay consistent across Postgres and SQLite.

## Description

Add additive migration slot `0242_ml_training.sql` and its SQLite twin `0242_ml_training.sqlite.sql`:

1. **`correction_rules`**: learned `wrong → right` replacements scoped to `global`, `library`, `channel`, or `speaker`, keyed by `wrong_key` (Arabic-folded via `review.Key` / `text.arabic.fold`), with `match_mode` (`exact` | `folded`), `action` (`suggest` | `auto_apply`), `enabled`, `hits`, and audit timestamps.
2. **`eval_sets`**: named held-out evaluation sets (`kind` = `asr` | `retrieval`), `status` (`draft` | `active` | `frozen`), sampling `config` JSONB, and locked `video_ids` / `speaker_ids` arrays for leakage prevention.
3. **`eval_items`**: individual segments belonging to an eval set (`transcript_id`, `segment_seq`, `start_sec`, `end_sec`, `speaker_id`, `library_id`, `split` = `eval` | `train`, `original_text`, `ref_text`, `status` = `pending` | `verified` | `skipped`, `verified_by`, `verified_at`, `edit_count`).
4. **`custom_models`**: locally imported fine-tuned models (`slug`, `kind` = `stt` | `embedding`, `runtime` = `mlx` | `ct2` | `sentence_transformers`, `base_model`, `local_path`, `manifest` JSONB, `sha256_tree`, `status` = `imported` | `evaluated` | `active` | `archived`).
5. **`eval_runs`**: recorded evaluation results (`eval_set_id`, `model_ref`, `custom_model_id`, `baseline_run_id`, `metrics`, `per_stratum`, `sample_diffs`).

Wire all repository schema invariants in the same PR:
- Bump `SchemaRev` from `241` to `242` in `api/internal/cluster/schemaguard/guard.go`, `streaming/internal/cluster/schema.go`, and `pipeline/src/maktaba_pipeline/cluster/schema.py`.
- Register all five tables in `api/internal/cluster/copy_tables_pg_test.go` (`copyReviewed` — none hold secrets).
- Grant appropriate `maktaba_worker` privileges (`SELECT` on `correction_rules`, `eval_sets`, `eval_items`, `custom_models`; `INSERT, UPDATE` on `eval_sets`, `eval_items`, `custom_models`, `eval_runs`; `UPDATE` on `correction_rules` hits).
- Document slot `0242` in `shared/db/migrations/MANIFEST.md`.
- Write a complete `-- +goose Down` section that drops the five tables cleanly.

## Acceptance Criteria

- `migration-lint` passes on `0242_ml_training.sql` and `0242_ml_training.sqlite.sql`.
- Applying Up, Down, and Up again succeeds cleanly on both Postgres and SQLite.
- All three `SchemaRev` constants equal `242`.
- `copy_tables_pg_test.go` includes all five tables and passes against Postgres.
- `make compat-prev` passes.
