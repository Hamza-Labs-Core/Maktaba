-- +goose NO TRANSACTION
-- +goose Up
-- +goose StatementBegin
--
-- Slot 0243 (Epic 61, story 61.03):
--
-- 1. transcript_edits.batch_seq: monotonic per-batch sequence number so UndoBatch reverses
--    edits in deterministic reverse order even when multiple edits touch one segment in the
--    same transaction (where created_at is identical). Constant default: metadata-only, no
--    table rewrite.
-- 2. maktaba_similar_index_statements(): emits CONCURRENTLY index DDL for the normalized
--    GIN index on transcript_segments (public.maktaba_tsv(text)) so Find Similar narrows
--    candidates over 53M+ segments via an index instead of scanning. Built after start by
--    api:search_index (searchindex.BuildOnce / EnsureSimilar), never blocking migrate up.
--
-- Additive: one column with constant default, one small CONCURRENTLY index on
-- transcript_edits, and one helper function. Every statement is harmless twice.
--
ALTER TABLE transcript_edits
    ADD COLUMN IF NOT EXISTS batch_seq INTEGER NOT NULL DEFAULT 0;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE INDEX CONCURRENTLY IF NOT EXISTS transcript_edits_batch_seq_idx
    ON transcript_edits (batch_id, batch_seq DESC)
    WHERE batch_id IS NOT NULL;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION maktaba_similar_index_statements() RETURNS SETOF text
LANGUAGE plpgsql STABLE SET search_path = public, pg_temp AS $f$
DECLARE
    valid boolean;
BEGIN
    IF to_regprocedure('public.maktaba_tsv(text)') IS NULL THEN
        RETURN;
    END IF;
    SELECT x.indisvalid INTO valid FROM pg_index x
     WHERE x.indexrelid = to_regclass('public.transcript_segments_norm_tsv_idx');
    IF valid THEN
        RETURN;
    END IF;
    IF valid IS NOT NULL THEN
        RETURN NEXT 'DROP INDEX CONCURRENTLY IF EXISTS public.transcript_segments_norm_tsv_idx';
    END IF;
    RETURN NEXT 'CREATE INDEX CONCURRENTLY IF NOT EXISTS transcript_segments_norm_tsv_idx '
        'ON public.transcript_segments USING gin (public.maktaba_tsv(text))';
END
$f$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP FUNCTION IF EXISTS maktaba_similar_index_statements();
-- +goose StatementEnd
-- +goose StatementBegin
DROP INDEX CONCURRENTLY IF EXISTS transcript_segments_norm_tsv_idx;
-- +goose StatementEnd
-- +goose StatementBegin
DROP INDEX CONCURRENTLY IF EXISTS transcript_edits_batch_seq_idx;
-- +goose StatementEnd
-- +goose StatementBegin
ALTER TABLE transcript_edits DROP COLUMN IF EXISTS batch_seq;
-- +goose StatementEnd
