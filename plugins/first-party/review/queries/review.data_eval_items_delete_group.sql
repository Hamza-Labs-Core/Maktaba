-- name: review.data_eval_items_delete_group
-- mode: write
-- scope: inventory
-- tables: eval_items*
DELETE FROM eval_items WHERE eval_set_id = $3 AND id > $2 AND id <= (
  SELECT id FROM (SELECT id FROM eval_items WHERE eval_set_id = $3 AND id > $2 ORDER BY id LIMIT $1) page
  ORDER BY id DESC LIMIT 1)
RETURNING id
