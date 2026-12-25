-- name: transcribe.apply_correction_rules
-- mode: read
-- scope: subject $1
-- tables: videos
SELECT library_id FROM videos WHERE id = $1
