-- +goose NO TRANSACTION
-- +goose Up
-- +goose StatementBegin
--
-- Slot 0243 (Epic 61 story 61.08): key segment_embeddings by (segment_id, model) so an
-- embedder rollout can store vectors for the new model alongside the old model without
-- overwriting or dropping re-indexed videos from semantic search before cutover.
--
-- Safety on a live 34M-row table:
--   1. The new unique index (segment_id, model) is built CONCURRENTLY outside a transaction
--      (NO TRANSACTION), so reads and writes continue without an ACCESS EXCLUSIVE lock.
--   2. Swapping the primary key to USING INDEX is metadata-only (no table rewrite, no full
--      table scan) because both segment_id and model are already NOT NULL.
--   3. Retaining the constraint name segment_embeddings_segment_model_uidx keeps the index
--      name unchanged so re-running the NO TRANSACTION Up after a partial failure is a no-op.
--
CREATE OR REPLACE FUNCTION ensure_segment_embeddings() RETURNS boolean
LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $f$
BEGIN
    IF semantic_store_ready() THEN
        RETURN true;
    END IF;
    -- the home's workers start together: one creates, the others find it made
    PERFORM pg_advisory_xact_lock(hashtext('maktaba.segment_embeddings'));
    IF semantic_store_ready() THEN
        RETURN true;
    END IF;
    IF NOT EXISTS (SELECT 1 FROM pg_extension WHERE extname = 'vector') THEN
        -- the bundle's superuser creates it (pgbundle); the app role usually may not
        -- (pgvector is not a trusted extension): try, never fail the migration
        IF NOT EXISTS (SELECT 1 FROM pg_available_extensions WHERE name = 'vector') THEN
            RAISE NOTICE 'pgvector is not installed: semantic search stays off';
            RETURN false;
        END IF;
        BEGIN
            CREATE EXTENSION IF NOT EXISTS vector;
        EXCEPTION WHEN OTHERS THEN
            RAISE NOTICE 'pgvector could not be created: %', SQLERRM;
            RETURN false;
        END;
    END IF;
    IF to_regclass('public.segment_embeddings') IS NULL THEN
        CREATE TABLE IF NOT EXISTS segment_embeddings (
            segment_id  BIGINT NOT NULL REFERENCES transcript_segments(id) ON DELETE CASCADE,
            video_id    UUID NOT NULL REFERENCES videos(id) ON DELETE CASCADE,
            library_id  UUID NOT NULL,
            language    TEXT,
            model       TEXT NOT NULL,
            embedding   halfvec(384) NOT NULL,
            CONSTRAINT segment_embeddings_segment_model_uidx PRIMARY KEY (segment_id, model)
        );
        -- a new, empty table, in a function (where CONCURRENTLY cannot run): cheap
        CREATE /* empty table */ INDEX IF NOT EXISTS segment_embeddings_hnsw
            ON segment_embeddings USING hnsw (embedding halfvec_cosine_ops)
            WITH (m = 16, ef_construction = 64);
        CREATE /* empty table */ INDEX IF NOT EXISTS segment_embeddings_video
            ON segment_embeddings (video_id);
        CREATE /* empty table */ INDEX IF NOT EXISTS segment_embeddings_library
            ON segment_embeddings (library_id);
    END IF;
    RETURN true;
END
$f$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE UNIQUE INDEX CONCURRENTLY IF NOT EXISTS segment_embeddings_segment_model_uidx
    ON segment_embeddings (segment_id, model);
-- +goose StatementEnd

-- +goose StatementBegin
DO $$
DECLARE
    pk_cols text[];
BEGIN
    IF to_regclass('public.segment_embeddings') IS NULL THEN
        RETURN;
    END IF;
    SELECT array_agg(a.attname ORDER BY k.ord) INTO pk_cols
    FROM pg_constraint c
    CROSS JOIN LATERAL unnest(c.conkey) WITH ORDINALITY AS k(attnum, ord)
    JOIN pg_attribute a ON a.attrelid = c.conrelid AND a.attnum = k.attnum
    WHERE c.conrelid = 'public.segment_embeddings'::regclass AND c.contype = 'p';

    IF pk_cols = ARRAY['segment_id', 'model'] THEN
        RETURN;
    END IF;

    IF to_regclass('public.segment_embeddings_segment_model_uidx') IS NOT NULL THEN
        ALTER TABLE segment_embeddings
            DROP CONSTRAINT IF EXISTS segment_embeddings_pkey,
            ADD CONSTRAINT segment_embeddings_segment_model_uidx
                PRIMARY KEY USING INDEX segment_embeddings_segment_model_uidx;
    END IF;
END
$$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
-- Restore slot 0152's ensure_segment_embeddings() (single-model PK on segment_id).
CREATE OR REPLACE FUNCTION ensure_segment_embeddings() RETURNS boolean
LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $f$
BEGIN
    IF semantic_store_ready() THEN
        RETURN true;
    END IF;
    PERFORM pg_advisory_xact_lock(hashtext('maktaba.segment_embeddings'));
    IF semantic_store_ready() THEN
        RETURN true;
    END IF;
    IF NOT EXISTS (SELECT 1 FROM pg_extension WHERE extname = 'vector') THEN
        IF NOT EXISTS (SELECT 1 FROM pg_available_extensions WHERE name = 'vector') THEN
            RAISE NOTICE 'pgvector is not installed: semantic search stays off';
            RETURN false;
        END IF;
        BEGIN
            CREATE EXTENSION IF NOT EXISTS vector;
        EXCEPTION WHEN OTHERS THEN
            RAISE NOTICE 'pgvector could not be created: %', SQLERRM;
            RETURN false;
        END;
    END IF;
    IF to_regclass('public.segment_embeddings') IS NULL THEN
        CREATE TABLE IF NOT EXISTS segment_embeddings (
            segment_id  BIGINT PRIMARY KEY REFERENCES transcript_segments(id) ON DELETE CASCADE,
            video_id    UUID NOT NULL REFERENCES videos(id) ON DELETE CASCADE,
            library_id  UUID NOT NULL,
            language    TEXT,
            model       TEXT NOT NULL,
            embedding   halfvec(384) NOT NULL
        );
        CREATE /* empty table */ INDEX IF NOT EXISTS segment_embeddings_hnsw
            ON segment_embeddings USING hnsw (embedding halfvec_cosine_ops)
            WITH (m = 16, ef_construction = 64);
        CREATE /* empty table */ INDEX IF NOT EXISTS segment_embeddings_video
            ON segment_embeddings (video_id);
        CREATE /* empty table */ INDEX IF NOT EXISTS segment_embeddings_library
            ON segment_embeddings (library_id);
    END IF;
    RETURN true;
END
$f$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE UNIQUE INDEX CONCURRENTLY IF NOT EXISTS segment_embeddings_pkey
    ON segment_embeddings (segment_id);
-- +goose StatementEnd

-- +goose StatementBegin
DO $$
DECLARE
    pk_cols text[];
BEGIN
    IF to_regclass('public.segment_embeddings') IS NULL THEN
        RETURN;
    END IF;
    SELECT array_agg(a.attname ORDER BY k.ord) INTO pk_cols
    FROM pg_constraint c
    CROSS JOIN LATERAL unnest(c.conkey) WITH ORDINALITY AS k(attnum, ord)
    JOIN pg_attribute a ON a.attrelid = c.conrelid AND a.attnum = k.attnum
    WHERE c.conrelid = 'public.segment_embeddings'::regclass AND c.contype = 'p';

    IF pk_cols = ARRAY['segment_id'] THEN
        RETURN;
    END IF;

    IF to_regclass('public.segment_embeddings_pkey') IS NOT NULL THEN
        ALTER TABLE segment_embeddings
            DROP CONSTRAINT IF EXISTS segment_embeddings_segment_model_uidx,
            ADD CONSTRAINT segment_embeddings_pkey
                PRIMARY KEY USING INDEX segment_embeddings_pkey;
    END IF;
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
DROP INDEX CONCURRENTLY IF EXISTS segment_embeddings_segment_model_uidx;
-- +goose StatementEnd
