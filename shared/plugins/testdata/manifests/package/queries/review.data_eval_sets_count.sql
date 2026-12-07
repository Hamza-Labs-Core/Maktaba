-- name: review.data_eval_sets_count
-- mode: read
-- scope: catalog
-- tables: eval_sets, eval_items, eval_runs
SELECT (SELECT count(*) FROM eval_sets) AS eval_sets, (SELECT count(*) FROM eval_items) AS eval_items, (SELECT count(*) FROM eval_runs) AS eval_runs
