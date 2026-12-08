-- name: review.data_fix_run_videos_delete
-- mode: write
-- scope: inventory
-- tables: review_fix_run_videos*
DELETE FROM review_fix_run_videos WHERE run_id > $2 AND run_id <= (
  SELECT run_id FROM (SELECT run_id FROM review_fix_run_videos WHERE run_id > $2 ORDER BY run_id LIMIT $1) page
  ORDER BY run_id DESC LIMIT 1)
RETURNING run_id
