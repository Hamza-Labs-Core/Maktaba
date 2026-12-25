-- name: rules.apply_rules
-- mode: read
-- scope: transcript $1
-- tables: transcripts
SELECT video_id, audio_track_id FROM transcripts WHERE id = $1
