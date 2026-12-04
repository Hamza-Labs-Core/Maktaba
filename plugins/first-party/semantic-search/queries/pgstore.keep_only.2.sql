-- name: pgstore.keep_only.2
-- mode: write
-- scope: subject $1
-- tables: segment_embeddings*
DELETE FROM segment_embeddings WHERE video_id = $1::uuid AND model = $2 AND segment_id <> ALL($3::bigint[])
