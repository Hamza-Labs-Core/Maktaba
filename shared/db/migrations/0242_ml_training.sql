-- +goose NO TRANSACTION
-- +goose Up
-- +goose StatementBegin
--
-- Slot 0242 - Speech & Search Model Training Pipeline (Epic 61, story 61.01):
--
-- 1. correction_rules: scoped learned wrong -> right replacements (global, library,
--    channel, speaker) with exact or Arabic-folded matching and suggest / auto_apply mode.
-- 2. eval_sets: stratified held-out evaluation sets (ASR or retrieval) with locked
--    video_ids and speaker_ids arrays for mechanical leakage prevention.
-- 3. eval_items: individual segments in an eval set with human-verified reference text.
-- 4. custom_models: locally imported fine-tuned Whisper (MLX/CT2) and embedder models
--    with verified SHA-256 manifests, kept separate from the signed built-in catalog.toml.
-- 5. eval_runs: stored A/B evaluation metrics, per-stratum breakdowns, and sample diffs.
--
-- Additive: five tables, four indexes (CONCURRENTLY: NO TRANSACTION, every statement
-- harmless twice).
--
CREATE TABLE IF NOT EXISTS correction_rules (
    id         UUID        PRIMARY KEY,
    scope      TEXT        NOT NULL CHECK (scope IN ('global', 'library', 'channel', 'speaker')),
    scope_id   UUID,
    owner      TEXT        GENERATED ALWAYS AS (COALESCE(scope_id::text, '')) STORED,
    language   TEXT        NOT NULL DEFAULT 'ar',
    wrong      TEXT        NOT NULL,
    wrong_key  TEXT        NOT NULL,
    right_text TEXT        NOT NULL,
    match_mode TEXT        NOT NULL DEFAULT 'folded' CHECK (match_mode IN ('exact', 'folded')),
    action     TEXT        NOT NULL DEFAULT 'suggest' CHECK (action IN ('suggest', 'auto_apply')),
    enabled    BOOLEAN     NOT NULL DEFAULT true,
    hits       INTEGER     NOT NULL DEFAULT 0,
    created_by UUID,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK ((scope = 'global') = (scope_id IS NULL)),
    UNIQUE (scope, owner, language, wrong_key, match_mode)
);
-- +goose StatementEnd

-- +goose StatementBegin
COMMENT ON TABLE correction_rules IS
    'Slot 0242 (Epic 61): scoped learned transcript correction rules (wrong -> right)';
-- +goose StatementEnd

-- +goose StatementBegin
CREATE INDEX CONCURRENTLY IF NOT EXISTS correction_rules_lookup_idx
    ON correction_rules (language, wrong_key) WHERE enabled;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TABLE IF NOT EXISTS eval_sets (
    id          UUID        PRIMARY KEY,
    name        TEXT        NOT NULL UNIQUE,
    kind        TEXT        NOT NULL CHECK (kind IN ('asr', 'retrieval')),
    language    TEXT        NOT NULL DEFAULT 'ar',
    status      TEXT        NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'active', 'frozen')),
    config      JSONB       NOT NULL DEFAULT '{}',
    video_ids   UUID[]      NOT NULL DEFAULT '{}',
    speaker_ids UUID[]      NOT NULL DEFAULT '{}',
    created_by  UUID,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    frozen_at   TIMESTAMPTZ
);
-- +goose StatementEnd

-- +goose StatementBegin
COMMENT ON TABLE eval_sets IS
    'Slot 0242 (Epic 61): stratified held-out ASR and retrieval evaluation sets with locked video/speaker holdouts';
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TABLE IF NOT EXISTS eval_items (
    id            UUID        PRIMARY KEY,
    eval_set_id   UUID        NOT NULL REFERENCES eval_sets(id) ON DELETE CASCADE,
    video_id      UUID        NOT NULL,
    transcript_id UUID        NOT NULL,
    segment_seq   INTEGER     NOT NULL,
    start_sec     REAL        NOT NULL,
    end_sec       REAL        NOT NULL,
    speaker_id    UUID,
    library_id    UUID        NOT NULL,
    split         TEXT        NOT NULL DEFAULT 'eval' CHECK (split IN ('eval', 'train')),
    original_text TEXT        NOT NULL,
    ref_text      TEXT,
    status        TEXT        NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'verified', 'skipped')),
    verified_by   UUID,
    verified_at   TIMESTAMPTZ,
    edit_count    INTEGER     NOT NULL DEFAULT 0,
    metadata      JSONB       NOT NULL DEFAULT '{}',
    UNIQUE (eval_set_id, transcript_id, segment_seq)
);
-- +goose StatementEnd

-- +goose StatementBegin
COMMENT ON TABLE eval_items IS
    'Slot 0242 (Epic 61): individual transcript segments sampled for human verification and evaluation';
-- +goose StatementEnd

-- +goose StatementBegin
CREATE INDEX CONCURRENTLY IF NOT EXISTS eval_items_set_status_idx
    ON eval_items (eval_set_id, status, segment_seq);
-- +goose StatementEnd

-- +goose StatementBegin
CREATE INDEX CONCURRENTLY IF NOT EXISTS eval_items_video_idx
    ON eval_items (video_id);
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TABLE IF NOT EXISTS custom_models (
    id           UUID        PRIMARY KEY,
    slug         TEXT        NOT NULL UNIQUE,
    kind         TEXT        NOT NULL CHECK (kind IN ('stt', 'embedding')),
    runtime      TEXT        NOT NULL CHECK (runtime IN ('mlx', 'ct2', 'sentence_transformers')),
    name         TEXT        NOT NULL,
    base_model   TEXT        NOT NULL,
    local_path   TEXT        NOT NULL,
    manifest     JSONB       NOT NULL DEFAULT '{}',
    sha256_tree  TEXT        NOT NULL,
    status       TEXT        NOT NULL DEFAULT 'imported' CHECK (status IN ('imported', 'evaluated', 'active', 'archived')),
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    activated_at TIMESTAMPTZ
);
-- +goose StatementEnd

-- +goose StatementBegin
COMMENT ON TABLE custom_models IS
    'Slot 0242 (Epic 61): locally imported fine-tuned ASR and embedding models with verified SHA-256 manifests';
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TABLE IF NOT EXISTS eval_runs (
    id              UUID        PRIMARY KEY,
    eval_set_id     UUID        NOT NULL REFERENCES eval_sets(id) ON DELETE CASCADE,
    model_ref       TEXT        NOT NULL,
    custom_model_id UUID        REFERENCES custom_models(id) ON DELETE SET NULL,
    baseline_run_id UUID        REFERENCES eval_runs(id) ON DELETE SET NULL,
    metrics         JSONB       NOT NULL DEFAULT '{}',
    per_stratum     JSONB       NOT NULL DEFAULT '{}',
    sample_diffs    JSONB       NOT NULL DEFAULT '[]',
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);
-- +goose StatementEnd

-- +goose StatementBegin
COMMENT ON TABLE eval_runs IS
    'Slot 0242 (Epic 61): recorded A/B evaluation metrics and per-stratum comparisons against held-out eval sets';
-- +goose StatementEnd

-- +goose StatementBegin
CREATE INDEX CONCURRENTLY IF NOT EXISTS eval_runs_set_created_idx
    ON eval_runs (eval_set_id, created_at DESC);
-- +goose StatementEnd

-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'maktaba_worker') THEN
        REVOKE ALL ON correction_rules, eval_sets, eval_items, custom_models, eval_runs FROM maktaba_worker;
        GRANT SELECT, UPDATE ON correction_rules TO maktaba_worker;
        GRANT SELECT, INSERT, UPDATE ON eval_sets, eval_items, custom_models, eval_runs TO maktaba_worker;
    END IF;
END
$$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS eval_runs;
-- +goose StatementEnd
-- +goose StatementBegin
DROP TABLE IF EXISTS custom_models;
-- +goose StatementEnd
-- +goose StatementBegin
DROP TABLE IF EXISTS eval_items;
-- +goose StatementEnd
-- +goose StatementBegin
DROP TABLE IF EXISTS eval_sets;
-- +goose StatementEnd
-- +goose StatementBegin
DROP TABLE IF EXISTS correction_rules;
-- +goose StatementEnd
