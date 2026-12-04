-- +goose Up
-- +goose StatementBegin
--
-- SQLite parity sibling for slot 0243 (Epic 61, story 61.03): transcript_edits.batch_seq
-- and its batch order index. (The Postgres normalized GIN index helper has no SQLite twin.)
--
ALTER TABLE transcript_edits ADD COLUMN IF NOT EXISTS batch_seq INTEGER NOT NULL DEFAULT 0;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE INDEX IF NOT EXISTS transcript_edits_batch_seq_idx
    ON transcript_edits (batch_id, batch_seq DESC)
    WHERE batch_id IS NOT NULL;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP INDEX IF EXISTS transcript_edits_batch_seq_idx;
-- +goose StatementEnd
-- +goose StatementBegin
ALTER TABLE transcript_edits DROP COLUMN batch_seq;
-- +goose StatementEnd
