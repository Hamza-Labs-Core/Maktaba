-- name: review.data_fix_run_videos_delete_group
-- mode: write
-- scope: inventory
-- tables: review_fix_run_videos*
DELETE FROM review_fix_run_videos WHERE run_id = $3 AND video_id > $2 AND video_id <= (
  SELECT video_id FROM (SELECT video_id FROM review_fix_run_videos WHERE run_id = $3 AND video_id > $2 ORDER BY video_id LIMIT $1) page
  ORDER BY video_id DESC LIMIT 1)
RETURNING video_id
