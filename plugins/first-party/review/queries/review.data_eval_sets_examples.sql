-- name: review.data_eval_sets_examples
-- mode: read
-- scope: catalog
-- tables: eval_sets
SELECT name AS title, status AS detail, created_at AS at FROM eval_sets ORDER BY created_at DESC LIMIT 5
