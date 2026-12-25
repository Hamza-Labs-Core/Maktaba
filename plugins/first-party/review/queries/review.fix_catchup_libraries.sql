-- name: review.fix_catchup_libraries
-- mode: read
-- scope: catalog
-- tables: review_fix_runs
SELECT DISTINCT library_id AS subject_id FROM review_fix_runs WHERE state IN ('queued', 'running', 'undo_queued', 'undoing')
