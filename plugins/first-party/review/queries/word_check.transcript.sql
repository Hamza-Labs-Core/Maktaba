-- name: word_check.transcript
-- mode: read
-- scope: subject $1
-- tables: transcripts, videos
SELECT t.id, t.video_id, t.audio_track_id, t.language, t.model, t.metadata, COALESCE(t.revision, 0) AS revision, v.library_id, v.duration_sec AS duration_s FROM transcripts t JOIN videos v ON v.id = t.video_id WHERE t.video_id = $1 AND t.is_active
