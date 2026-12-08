-- name: store.write
-- mode: read
-- scope: transcript $1
-- tables: transcripts
SELECT 1 FROM transcripts WHERE id = $1 AND is_active
