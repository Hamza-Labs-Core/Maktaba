-- name: review.data_eval_sets_delete
-- mode: write
-- scope: inventory
-- tables: eval_sets*
DELETE FROM eval_sets WHERE id IN (
  SELECT id FROM eval_sets WHERE id > $2 ORDER BY id LIMIT $1)
RETURNING id
