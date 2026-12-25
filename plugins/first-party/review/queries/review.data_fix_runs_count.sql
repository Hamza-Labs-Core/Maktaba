-- name: review.data_fix_runs_count
-- mode: read
-- scope: catalog
-- tables: review_fix_run_videos, review_fix_runs
SELECT (SELECT count(*) FROM review_fix_run_videos) AS review_fix_run_videos, (SELECT count(*) FROM review_fix_runs) AS review_fix_runs
