-- name: review.data_word_flags_delete
-- mode: write
-- scope: inventory
-- tables: word_flags*
DELETE FROM word_flags WHERE id > $2 AND id <= (
  SELECT id FROM (SELECT id FROM word_flags WHERE id > $2 ORDER BY id LIMIT $1) page
  ORDER BY id DESC LIMIT 1)
RETURNING id
