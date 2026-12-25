-- name: word_check.input_fingerprint
-- mode: read
-- scope: library $1
-- tables: transcripts, videos
SELECT COUNT(*) FROM transcripts t JOIN videos v ON v.id = t.video_id WHERE v.library_id = $1 AND t.is_active
