-- name: review.data_fix_runs_examples
-- mode: read
-- scope: catalog
-- tables: review_fix_runs
SELECT before_text || ' → ' || after_text AS title, state AS detail, created_at AS at FROM review_fix_runs ORDER BY created_at DESC LIMIT 5
