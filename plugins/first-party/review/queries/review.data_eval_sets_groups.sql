-- name: review.data_eval_sets_groups
-- mode: read
-- scope: catalog
-- tables: eval_sets
SELECT id AS "group", name AS label FROM eval_sets ORDER BY name, id
