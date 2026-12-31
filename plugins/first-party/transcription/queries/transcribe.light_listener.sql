-- name: transcribe.light_listener
-- mode: read
-- scope: audio_track $1
-- tables: audio_tracks
SELECT language FROM audio_tracks WHERE id = $1
