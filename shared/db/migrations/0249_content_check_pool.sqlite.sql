-- +goose Up
-- +goose StatementBegin
--
-- Slot 0249 - The content check has a pool of its own (Epic 54, story 54.54).
--
--   worker_pools  screen (global, 2): whole transcripts through the language model, which
--                 answers one question at a time.
--   job_stages    content_screen moves there from cpu.
--
-- The pipeline's graph sync writes the same rows; this is so a fresh or updated database
-- has them before the first worker syncs.
--
INSERT INTO worker_pools (pool, label, scope, size, default_size)
VALUES ('screen', 'Content check', 'global', 2, 2)
ON CONFLICT (pool) DO NOTHING;
-- +goose StatementEnd

-- +goose StatementBegin
-- +maktaba down-restores: Down puts the stage back in cpu, the pool it had
UPDATE job_stages SET pool = 'screen' WHERE stage = 'content_screen';
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
UPDATE job_stages SET pool = 'cpu' WHERE pool = 'screen';
-- +goose StatementEnd

-- +goose StatementBegin
DELETE FROM worker_pools WHERE pool = 'screen';
-- +goose StatementEnd
