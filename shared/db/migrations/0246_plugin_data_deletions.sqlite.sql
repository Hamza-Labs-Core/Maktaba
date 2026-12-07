-- +goose Up
-- +goose StatementBegin
--
-- SQLite parity sibling for slot 0246 (Epic 62 story 62.05): plugin_data_deletions,
-- audit_log_delete_grants, the recreated audit_log delete guard, the eval sets' composite
-- indexes and the plugin_data_delete stage row.
--
-- Slot 0059 made audit_log_no_delete_trg with IF NOT EXISTS, so it is dropped and made
-- again: a DELETE still aborts unless the row is a plugin's plugin.action row and a grant
-- for that plugin exists. SQLite has one writer at a time, and the stage inserts and
-- deletes the grant inside the transaction that deletes the batch, so no other connection
-- ever sees a grant. The update trigger stays as it is. No roles: nothing to grant.
--
CREATE TABLE IF NOT EXISTS plugin_data_deletions (
    id            TEXT PRIMARY KEY,
    plugin_id     TEXT NOT NULL,
    items         TEXT NOT NULL,
    counted       TEXT,
    deleted       TEXT NOT NULL DEFAULT '{}',
    cursor        TEXT,
    token_hash    TEXT,
    state         TEXT NOT NULL CHECK (state IN ('counting', 'previewed', 'queued', 'running',
                                                 'done', 'failed', 'cancelled', 'expired')),
    requested_by  TEXT NOT NULL,
    requested_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    previewed_at  TEXT,
    confirmed_at  TEXT,
    finished_at   TEXT,
    error         TEXT
);
-- +goose StatementEnd

-- +goose StatementBegin
CREATE INDEX IF NOT EXISTS plugin_data_deletions_plugin
    ON plugin_data_deletions (plugin_id, requested_at DESC);
-- +goose StatementEnd

-- +goose StatementBegin
CREATE INDEX IF NOT EXISTS plugin_data_deletions_waiting
    ON plugin_data_deletions (requested_at)
    WHERE state IN ('counting', 'queued', 'running');
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TABLE IF NOT EXISTS audit_log_delete_grants (
    txid      INTEGER NOT NULL,
    plugin_id TEXT    NOT NULL,
    PRIMARY KEY (txid, plugin_id)
);
-- +goose StatementEnd

-- +goose StatementBegin
DROP TRIGGER IF EXISTS audit_log_no_delete_trg;
-- +goose StatementEnd

-- +goose StatementBegin
-- COALESCE: a row with no target_kind makes the condition NULL, and NOT NULL would let
-- the delete through
CREATE TRIGGER IF NOT EXISTS audit_log_no_delete_trg
    BEFORE DELETE ON audit_log
    FOR EACH ROW
    WHEN NOT COALESCE(OLD.target_kind = 'plugin' AND OLD.action = 'plugin.action'
                      AND EXISTS (SELECT 1 FROM audit_log_delete_grants g
                                   WHERE g.plugin_id = OLD.target_id), 0)
    BEGIN
        SELECT RAISE(ABORT, 'audit_log is append-only: DELETE is not permitted');
    END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE INDEX IF NOT EXISTS eval_items_set_id_idx
    ON eval_items (eval_set_id, id);
-- +goose StatementEnd

-- +goose StatementBegin
CREATE INDEX IF NOT EXISTS eval_runs_set_id_idx
    ON eval_runs (eval_set_id, id);
-- +goose StatementEnd

-- +goose StatementBegin
INSERT INTO job_stages
    (stage, label, subject_kinds, pool, lane, lane_order, version, debounce_sec,
     debounce_max_sec, max_attempts, edges, may_request, entry_for, legacy, hidden,
     external_write, write_mode, placement, enabled)
VALUES
    ('plugin_data_delete', 'Delete plugin data', '["catalog"]', 'cpu', 'media', 99, 1, 0, 0, 3,
     '[]', '[]', '[]', 0, 1, 0, 'auto', 'home', 1)
ON CONFLICT (stage) DO NOTHING;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DELETE FROM job_stages WHERE stage = 'plugin_data_delete'
   AND NOT EXISTS (SELECT 1 FROM processing_jobs j WHERE j.stage = 'plugin_data_delete');
-- +goose StatementEnd

-- +goose StatementBegin
DROP INDEX IF EXISTS eval_runs_set_id_idx;
-- +goose StatementEnd

-- +goose StatementBegin
DROP INDEX IF EXISTS eval_items_set_id_idx;
-- +goose StatementEnd

-- +goose StatementBegin
DROP TRIGGER IF EXISTS audit_log_no_delete_trg;
-- +goose StatementEnd

-- +goose StatementBegin
-- slot 0059's guard again: every DELETE aborts
CREATE TRIGGER IF NOT EXISTS audit_log_no_delete_trg
    BEFORE DELETE ON audit_log
    FOR EACH ROW
    BEGIN
        SELECT RAISE(ABORT, 'audit_log is append-only: DELETE is not permitted');
    END;
-- +goose StatementEnd

-- +goose StatementBegin
DROP TABLE IF EXISTS audit_log_delete_grants;
-- +goose StatementEnd

-- +goose StatementBegin
DROP TABLE IF EXISTS plugin_data_deletions;
-- +goose StatementEnd
