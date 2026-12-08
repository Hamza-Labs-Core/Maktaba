-- name: review.data_fix_runs_delete_group
-- mode: write
-- scope: inventory
-- tables: review_fix_runs*
DELETE FROM review_fix_runs WHERE id = $3 AND id > $2 AND id <= (
  SELECT id FROM (SELECT id FROM review_fix_runs WHERE id = $3 AND id > $2 ORDER BY id LIMIT $1) page
  ORDER BY id DESC LIMIT 1)
RETURNING id
