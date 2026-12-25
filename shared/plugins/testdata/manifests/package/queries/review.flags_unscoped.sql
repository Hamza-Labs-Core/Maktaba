-- name: review.flags_unscoped
-- mode: read
-- scope: library $1
-- tables: word_flags
SELECT id, original FROM word_flags WHERE library_id = $1 ORDER BY id LIMIT 200
