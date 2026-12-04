-- name: transcribe.apply_correction_rules.2
-- mode: read
-- scope: subject $1
-- tables: speakers
SELECT id FROM speakers WHERE video_id = $1
