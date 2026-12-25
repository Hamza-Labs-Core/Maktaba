-- name: review.flags_summary
-- mode: read
-- scope: libraries $1
-- tables: word_flags
SELECT count(*) AS open FROM word_flags WHERE library_id = ANY($1) AND status = 'open'
