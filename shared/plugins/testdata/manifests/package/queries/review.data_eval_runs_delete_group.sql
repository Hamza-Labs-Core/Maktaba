-- name: review.data_eval_runs_delete_group
-- mode: write
-- scope: inventory
-- tables: eval_runs*
DELETE FROM eval_runs WHERE id IN (
  SELECT id FROM eval_runs WHERE eval_set_id = $3 AND id > $2 ORDER BY id LIMIT $1)
RETURNING id
