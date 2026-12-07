-- name: review.flags_reopen
-- mode: write
-- scope: libraries $1
-- tables: word_flags*
UPDATE word_flags SET status = 'open' WHERE library_id = ANY($1) AND id = $2
