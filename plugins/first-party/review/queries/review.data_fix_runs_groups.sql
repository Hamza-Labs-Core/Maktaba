-- name: review.data_fix_runs_groups
-- mode: read
-- scope: catalog
-- tables: review_fix_runs
SELECT id AS "group", before_text || ' → ' || after_text AS label FROM review_fix_runs WHERE state IN ('done', 'failed', 'cancelled', 'undone') ORDER BY created_at DESC, id
