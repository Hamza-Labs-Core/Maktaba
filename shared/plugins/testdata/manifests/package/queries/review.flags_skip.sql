-- name: review.flags_skip
-- mode: write
-- scope: libraries $1
-- tables: word_flags*
UPDATE word_flags SET status = 'skipped' WHERE library_id = ANY($1) AND id = $2
