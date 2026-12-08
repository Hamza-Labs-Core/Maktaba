-- name: review.data_fix_runs_count_group
-- mode: read
-- scope: catalog
-- tables: review_fix_run_videos, review_fix_runs
SELECT (SELECT count(*) FROM review_fix_run_videos WHERE run_id = $1) AS review_fix_run_videos, (SELECT count(*) FROM review_fix_runs WHERE id = $1) AS review_fix_runs
