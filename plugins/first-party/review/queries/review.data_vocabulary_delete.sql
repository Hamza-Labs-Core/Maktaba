-- name: review.data_vocabulary_delete
-- mode: write
-- scope: inventory
-- tables: vocabulary*
DELETE FROM vocabulary WHERE id > $2 AND id <= (
  SELECT id FROM (SELECT id FROM vocabulary WHERE id > $2 ORDER BY id LIMIT $1) page
  ORDER BY id DESC LIMIT 1)
RETURNING id
