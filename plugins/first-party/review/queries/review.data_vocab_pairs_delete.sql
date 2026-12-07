-- name: review.data_vocab_pairs_delete
-- mode: write
-- scope: inventory
-- tables: vocab_pairs*
DELETE FROM vocab_pairs WHERE id > $2 AND id <= (
  SELECT id FROM (SELECT id FROM vocab_pairs WHERE id > $2 ORDER BY id LIMIT $1) page
  ORDER BY id DESC LIMIT 1)
RETURNING id
