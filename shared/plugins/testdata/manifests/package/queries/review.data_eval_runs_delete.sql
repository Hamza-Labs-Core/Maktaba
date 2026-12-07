-- name: review.data_eval_runs_delete
-- mode: write
-- scope: inventory
-- tables: eval_runs*
DELETE FROM eval_runs WHERE id IN (
  SELECT id FROM eval_runs WHERE id > $2 ORDER BY id LIMIT $1)
RETURNING id
