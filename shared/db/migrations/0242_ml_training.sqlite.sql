-- +goose Up
-- +goose StatementBegin
--
-- SQLite parity sibling for slot 0242 (Epic 61, story 61.01): correction_rules,
-- eval_sets, eval_items, custom_models, eval_runs.
--
CREATE TABLE IF NOT EXISTS correction_rules (
    id         TEXT    PRIMARY KEY,
    scope      TEXT    NOT NULL CHECK (scope IN ('global', 'library', 'channel', 'speaker')),
    scope_id   TEXT,
    owner      TEXT    GENERATED ALWAYS AS (COALESCE(scope_id, '')) STORED,
    language   TEXT    NOT NULL DEFAULT 'ar',
    wrong      TEXT    NOT NULL,
    wrong_key  TEXT    NOT NULL,
    right_text TEXT    NOT NULL,
    match_mode TEXT    NOT NULL DEFAULT 'folded' CHECK (match_mode IN ('exact', 'folded')),
    action     TEXT    NOT NULL DEFAULT 'suggest' CHECK (action IN ('suggest', 'auto_apply')),
    enabled    INTEGER NOT NULL DEFAULT 1,
    hits       INTEGER NOT NULL DEFAULT 0,
    created_by TEXT,
    created_at TEXT    NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    updated_at TEXT    NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    CHECK ((scope = 'global') = (scope_id IS NULL)),
    UNIQUE (scope, owner, language, wrong_key, match_mode)
);
-- +goose StatementEnd

-- +goose StatementBegin
CREATE INDEX IF NOT EXISTS correction_rules_lookup_idx
    ON correction_rules (language, wrong_key) WHERE enabled = 1;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TABLE IF NOT EXISTS eval_sets (
    id          TEXT PRIMARY KEY,
    name        TEXT NOT NULL UNIQUE,
    kind        TEXT NOT NULL CHECK (kind IN ('asr', 'retrieval')),
    language    TEXT NOT NULL DEFAULT 'ar',
    status      TEXT NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'active', 'frozen')),
    config      TEXT NOT NULL DEFAULT '{}',
    video_ids   TEXT NOT NULL DEFAULT '[]',
    speaker_ids TEXT NOT NULL DEFAULT '[]',
    created_by  TEXT,
    created_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    frozen_at   TEXT
);
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TABLE IF NOT EXISTS eval_items (
    id            TEXT    PRIMARY KEY,
    eval_set_id   TEXT    NOT NULL REFERENCES eval_sets(id) ON DELETE CASCADE,
    video_id      TEXT    NOT NULL,
    transcript_id TEXT    NOT NULL,
    segment_seq   INTEGER NOT NULL,
    start_sec     REAL    NOT NULL,
    end_sec       REAL    NOT NULL,
    speaker_id    TEXT,
    library_id    TEXT    NOT NULL,
    split         TEXT    NOT NULL DEFAULT 'eval' CHECK (split IN ('eval', 'train')),
    original_text TEXT    NOT NULL,
    ref_text      TEXT,
    status        TEXT    NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'verified', 'skipped')),
    verified_by   TEXT,
    verified_at   TEXT,
    edit_count    INTEGER NOT NULL DEFAULT 0,
    metadata      TEXT    NOT NULL DEFAULT '{}',
    UNIQUE (eval_set_id, transcript_id, segment_seq)
);
-- +goose StatementEnd

-- +goose StatementBegin
CREATE INDEX IF NOT EXISTS eval_items_set_status_idx
    ON eval_items (eval_set_id, status, segment_seq);
-- +goose StatementEnd

-- +goose StatementBegin
CREATE INDEX IF NOT EXISTS eval_items_video_idx
    ON eval_items (video_id);
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TABLE IF NOT EXISTS custom_models (
    id           TEXT PRIMARY KEY,
    slug         TEXT NOT NULL UNIQUE,
    kind         TEXT NOT NULL CHECK (kind IN ('stt', 'embedding')),
    runtime      TEXT NOT NULL CHECK (runtime IN ('mlx', 'ct2', 'sentence_transformers')),
    name         TEXT NOT NULL,
    base_model   TEXT NOT NULL,
    local_path   TEXT NOT NULL,
    manifest     TEXT NOT NULL DEFAULT '{}',
    sha256_tree  TEXT NOT NULL,
    status       TEXT NOT NULL DEFAULT 'imported' CHECK (status IN ('imported', 'evaluated', 'active', 'archived')),
    created_at   TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    activated_at TEXT
);
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TABLE IF NOT EXISTS eval_runs (
    id              TEXT PRIMARY KEY,
    eval_set_id     TEXT NOT NULL REFERENCES eval_sets(id) ON DELETE CASCADE,
    model_ref       TEXT NOT NULL,
    custom_model_id TEXT REFERENCES custom_models(id) ON DELETE SET NULL,
    baseline_run_id TEXT REFERENCES eval_runs(id) ON DELETE SET NULL,
    metrics         TEXT NOT NULL DEFAULT '{}',
    per_stratum     TEXT NOT NULL DEFAULT '{}',
    sample_diffs    TEXT NOT NULL DEFAULT '[]',
    created_at      TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
);
-- +goose StatementEnd

-- +goose StatementBegin
CREATE INDEX IF NOT EXISTS eval_runs_set_created_idx
    ON eval_runs (eval_set_id, created_at DESC);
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
