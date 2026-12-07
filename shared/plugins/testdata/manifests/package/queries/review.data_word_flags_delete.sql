-- name: review.data_word_flags_delete
-- mode: write
-- scope: inventory
-- tables: word_flags*
DELETE FROM word_flags WHERE id IN (
  SELECT id FROM word_flags WHERE id > $2 ORDER BY id LIMIT $1)
RETURNING id
