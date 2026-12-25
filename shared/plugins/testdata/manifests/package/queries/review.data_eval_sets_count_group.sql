-- name: review.data_eval_sets_count_group
-- mode: read
-- scope: catalog
-- tables: eval_items, eval_runs, eval_sets
SELECT (SELECT count(*) FROM eval_sets WHERE id = $1) AS eval_sets, (SELECT count(*) FROM eval_items WHERE eval_set_id = $1) AS eval_items, (SELECT count(*) FROM eval_runs WHERE eval_set_id = $1) AS eval_runs
