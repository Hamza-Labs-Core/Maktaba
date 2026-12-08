-- name: review_fix.next_run
-- mode: read
-- scope: library $1
-- tables: review_fix_runs
SELECT id::text AS id, state FROM review_fix_runs WHERE library_id = $1 AND state IN ('queued', 'running', 'undo_queued', 'undoing') ORDER BY created_at, id LIMIT 1
