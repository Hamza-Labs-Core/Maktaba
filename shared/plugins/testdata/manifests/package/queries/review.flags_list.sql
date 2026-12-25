-- name: review.flags_list
-- mode: read
-- scope: libraries $1
-- tables: word_flags
SELECT id, original FROM word_flags WHERE library_id = ANY($1) ORDER BY id LIMIT 200
