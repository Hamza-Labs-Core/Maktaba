-- name: review.flags_resolve
-- mode: write
-- scope: libraries $1
-- tables: word_flags*
UPDATE word_flags SET status = 'resolved' WHERE library_id = ANY($1) AND id = $2
