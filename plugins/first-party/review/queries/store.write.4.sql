-- name: store.write.4
-- mode: write
-- scope: transcript $3
-- tables: word_flags*
UPDATE word_flags SET status = 'accepted', scores = $2 WHERE id = $1 AND transcript_id = $3
