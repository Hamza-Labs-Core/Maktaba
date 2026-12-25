-- name: store.write.5
-- mode: write
-- scope: transcript $2
-- tables: word_flags*
DELETE FROM word_flags WHERE id = $1 AND transcript_id = $2
