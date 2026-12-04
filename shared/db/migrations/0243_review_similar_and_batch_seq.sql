-- +goose NO TRANSACTION
-- +goose Up
-- +goose StatementBegin
--
-- Slot 0243 (Epic 61, story 61.03):
--
-- transcript_edits.batch_seq: monotonic per-batch sequence number so UndoBatch reverses
-- edits in deterministic reverse order even when multiple edits touch one segment in the
-- same transaction (where created_at is identical). Constant default: metadata-only, no
-- table rewrite.
--
-- Additive: one column with constant default and one small CONCURRENTLY index on
-- transcript_edits. Every statement is harmless twice.
--
ALTER TABLE transcript_edits
    ADD COLUMN IF NOT EXISTS batch_seq INTEGER NOT NULL DEFAULT 0;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE INDEX CONCURRENTLY IF NOT EXISTS transcript_edits_batch_seq_idx
    ON transcript_edits (batch_id, batch_seq DESC)
    WHERE batch_id IS NOT NULL;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP INDEX CONCURRENTLY IF EXISTS transcript_edits_batch_seq_idx;
-- +goose StatementEnd
-- +goose StatementBegin
ALTER TABLE transcript_edits DROP COLUMN IF EXISTS batch_seq;
-- +goose StatementEnd
