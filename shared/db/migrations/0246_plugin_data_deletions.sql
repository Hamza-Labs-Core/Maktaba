-- +goose NO TRANSACTION
-- +goose Up
-- +goose StatementBegin
--
-- Slot 0246 (Epic 62 story 62.05): the declared data inventory's deletions.
--
-- plugin_data_deletions: one row per deletion a person asked for, from its preview
-- (counting, previewed) through its run (queued, running) to its end (done, failed,
-- cancelled, expired). The core stage plugin_data_delete drains the waiting rows in
-- requested_at order; after every batch it stores the running totals (deleted) and the
-- keyset cursor ({item, table, last_id[, last_at]}), so a restart resumes there.
-- token_hash is the sha256 of the confirm token, shown once to the requester; the token
-- is good for 10 minutes after previewed_at.
--
-- audit_log_delete_grants: the one door through audit_log's append-only guard (slot 0059).
-- A grant (txid_current(), plugin id) opens DELETE of that plugin's plugin.action rows only
-- inside the transaction that wrote it: the stage inserts it, deletes one batch and deletes
-- it again in one transaction. maktaba_worker may read, insert and delete grants; no plugin
-- role may. The home's own processes log in as the database owner and bypass grants: the
-- txid binding is the protection, not the grant.
--
-- audit_log_no_mutate() is replaced: every UPDATE still raises; a DELETE raises unless the
-- row is a plugin's plugin.action row with a grant for this transaction.
--
-- The grouped deletes of the review plugin's eval sets page by (eval_set_id, id): a
-- composite index each for eval_items and eval_runs (tools/plugins/statements_build.py
-- check refuses a grouped delete without one).
--
-- The job_stages row plugin_data_delete (the engine's own stage, catalog subject, the home
-- only), so SQL that reads job_stages before a worker's graph sync knows it.
--
-- Additive: two tables, one function body, two indexes, one stage row.
--
CREATE TABLE IF NOT EXISTS plugin_data_deletions (
    id            UUID        PRIMARY KEY,
    plugin_id     TEXT        NOT NULL,
    items         JSONB       NOT NULL,
    counted       JSONB,
    deleted       JSONB       NOT NULL DEFAULT '{}'::jsonb,
    cursor        JSONB,
    token_hash    TEXT,
    state         TEXT        NOT NULL CHECK (state IN ('counting', 'previewed', 'queued', 'running',
                                                        'done', 'failed', 'cancelled', 'expired')),
    requested_by  UUID        NOT NULL,
    requested_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    previewed_at  TIMESTAMPTZ,
    confirmed_at  TIMESTAMPTZ,
    finished_at   TIMESTAMPTZ,
    error         TEXT
);
-- +goose StatementEnd

-- +goose StatementBegin
-- CONCURRENTLY even on a new, empty table (the lint asks it of every index)
CREATE INDEX CONCURRENTLY IF NOT EXISTS plugin_data_deletions_plugin
    ON plugin_data_deletions (plugin_id, requested_at DESC);
-- +goose StatementEnd

-- +goose StatementBegin
CREATE INDEX CONCURRENTLY IF NOT EXISTS plugin_data_deletions_waiting
    ON plugin_data_deletions (requested_at)
    WHERE state IN ('counting', 'queued', 'running');
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TABLE IF NOT EXISTS audit_log_delete_grants (
    txid      BIGINT NOT NULL,
    plugin_id TEXT   NOT NULL,
    PRIMARY KEY (txid, plugin_id)
);
-- +goose StatementEnd

-- +goose StatementBegin
DO $$
BEGIN
    -- machines' copy grants (cluster_copy_publication, under a share lock on
    -- cluster_nodes) wait: two grants on one table at once fail
    IF to_regclass('public.cluster_nodes') IS NOT NULL THEN
        LOCK TABLE cluster_nodes IN EXCLUSIVE MODE;
    END IF;
    -- default privileges gave maktaba_worker every right on the new table; it keeps
    -- reading, inserting and deleting grants (the guard reads them as the deleting role)
    IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'maktaba_worker') THEN
        REVOKE ALL ON audit_log_delete_grants FROM maktaba_worker;
        GRANT SELECT, INSERT, DELETE ON audit_log_delete_grants TO maktaba_worker;
    END IF;
    REVOKE ALL ON audit_log_delete_grants FROM PUBLIC;
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION audit_log_no_mutate() RETURNS TRIGGER
LANGUAGE plpgsql AS $$
BEGIN
    -- a plugin's action records, in the one transaction that granted their deletion
    IF TG_OP = 'DELETE'
       AND OLD.target_kind = 'plugin'
       AND OLD.action = 'plugin.action'
       AND EXISTS (SELECT 1 FROM audit_log_delete_grants g
                    WHERE g.txid = txid_current() AND g.plugin_id = OLD.target_id) THEN
        RETURN OLD;
    END IF;
    RAISE EXCEPTION
        'audit_log is append-only: % is not permitted (row id=%)',
        TG_OP, COALESCE(OLD.id, NEW.id)
        USING ERRCODE = 'restrict_violation',
              HINT = 'Insert a compensating row instead of mutating history.';
END;
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE INDEX CONCURRENTLY IF NOT EXISTS eval_items_set_id_idx
    ON eval_items (eval_set_id, id);
-- +goose StatementEnd

-- +goose StatementBegin
CREATE INDEX CONCURRENTLY IF NOT EXISTS eval_runs_set_id_idx
    ON eval_runs (eval_set_id, id);
-- +goose StatementEnd

-- +goose StatementBegin
-- the engine's data delete (story 62.05; its StageDef owns the row after the graph sync)
INSERT INTO job_stages
    (stage, label, subject_kinds, pool, lane, lane_order, version, debounce_sec,
     debounce_max_sec, max_attempts, edges, may_request, entry_for, legacy, hidden,
     external_write, write_mode, placement, enabled)
VALUES
    ('plugin_data_delete', 'Delete plugin data', ARRAY['catalog']::text[], 'cpu', 'media', 99, 1,
     0, 0, 3, '[]'::jsonb, '{}'::text[], '{}'::text[], false, true, false, 'auto', 'home', true)
ON CONFLICT (stage) DO NOTHING;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DELETE FROM job_stages s WHERE s.stage = 'plugin_data_delete'
   AND NOT EXISTS (SELECT 1 FROM processing_jobs j WHERE j.stage = s.stage);
-- +goose StatementEnd

-- +goose StatementBegin
DROP INDEX IF EXISTS eval_runs_set_id_idx;
-- +goose StatementEnd

-- +goose StatementBegin
DROP INDEX IF EXISTS eval_items_set_id_idx;
-- +goose StatementEnd

-- +goose StatementBegin
-- slot 0059's guard again: every UPDATE and DELETE raises
CREATE OR REPLACE FUNCTION audit_log_no_mutate() RETURNS TRIGGER
LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION
        'audit_log is append-only: % is not permitted (row id=%)',
        TG_OP, COALESCE(OLD.id, NEW.id)
        USING ERRCODE = 'restrict_violation',
              HINT = 'Insert a compensating row instead of mutating history.';
END;
$$;
-- +goose StatementEnd

-- +goose StatementBegin
DROP TABLE IF EXISTS audit_log_delete_grants;
-- +goose StatementEnd

-- +goose StatementBegin
DROP TABLE IF EXISTS plugin_data_deletions;
-- +goose StatementEnd
