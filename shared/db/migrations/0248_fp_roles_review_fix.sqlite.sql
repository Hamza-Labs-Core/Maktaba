-- +goose Up
-- +goose StatementBegin
--
-- SQLite parity sibling for slot 0248 (Epic 62, story 62.09): the fix runs' tables and the
-- review_fix stage row. Fix everywhere is Postgres-only (README §8.5): on a SQLite home the
-- tables stay empty and the actions answer 409 plugin_action_needs_postgres. SQLite has no
-- roles; the partial index of catch-up runs (62.10) is Postgres-only too, as is the run.
--
CREATE TABLE IF NOT EXISTS review_fix_runs (
    id                 TEXT    PRIMARY KEY,
    group_id           TEXT    NOT NULL,
    library_id         TEXT    NOT NULL REFERENCES libraries(id) ON DELETE CASCADE,
    language           TEXT    NOT NULL,
    before_text        TEXT    NOT NULL,
    after_text         TEXT    NOT NULL,
    match_mode         TEXT    NOT NULL CHECK (match_mode IN ('exact', 'folded')),
    source_edit        TEXT,
    rule_id            TEXT,
    only_rules_skipped INTEGER NOT NULL DEFAULT 0,
    rule_scope         TEXT,
    rule_scope_id      TEXT,
    batch_id           TEXT    NOT NULL,
    listed             INTEGER NOT NULL DEFAULT 0,
    cursor             TEXT,
    state              TEXT    NOT NULL CHECK (state IN ('queued', 'running', 'done', 'failed',
                                                         'cancelled', 'undo_queued', 'undoing',
                                                         'undone')),
    videos_done        INTEGER NOT NULL DEFAULT 0,
    videos_total       INTEGER,
    applied            INTEGER NOT NULL DEFAULT 0,
    skipped_stale      INTEGER NOT NULL DEFAULT 0,
    undone             INTEGER NOT NULL DEFAULT 0,
    undo_skipped       INTEGER NOT NULL DEFAULT 0,
    created_by         TEXT    NOT NULL,
    created_at         TEXT    NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    finished_at        TEXT,
    error              TEXT
);
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TABLE IF NOT EXISTS review_fix_run_videos (
    run_id   TEXT NOT NULL REFERENCES review_fix_runs(id) ON DELETE CASCADE,
    video_id TEXT NOT NULL,
    PRIMARY KEY (run_id, video_id)
);
-- +goose StatementEnd

-- +goose StatementBegin
CREATE INDEX IF NOT EXISTS review_fix_runs_library ON review_fix_runs (library_id, created_at DESC);
-- +goose StatementEnd

-- +goose StatementBegin
CREATE INDEX IF NOT EXISTS review_fix_runs_group ON review_fix_runs (group_id);
-- +goose StatementEnd

-- +goose StatementBegin
CREATE INDEX IF NOT EXISTS review_fix_runs_waiting ON review_fix_runs (library_id, created_at)
    WHERE state IN ('queued', 'running', 'undo_queued', 'undoing');
-- +goose StatementEnd

-- +goose StatementBegin
INSERT INTO job_stages
    (stage, label, subject_kinds, pool, lane, lane_order, version, debounce_sec,
     debounce_max_sec, max_attempts, edges, may_request, entry_for, legacy, hidden,
     external_write, write_mode, placement, enabled)
VALUES
    ('review_fix', 'Fix everywhere', '["library"]', 'cpu', 'speech', 11, 1, 0, 0, 3,
     '[]', '[]', '[]', 0, 0, 0, 'auto', 'home', 1)
ON CONFLICT (stage) DO NOTHING;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DELETE FROM job_stages WHERE stage = 'review_fix'
   AND NOT EXISTS (SELECT 1 FROM processing_jobs j WHERE j.stage = 'review_fix');
-- +goose StatementEnd

-- +goose StatementBegin
DROP TABLE IF EXISTS review_fix_run_videos;
-- +goose StatementEnd

-- +goose StatementBegin
DROP TABLE IF EXISTS review_fix_runs;
-- +goose StatementEnd
