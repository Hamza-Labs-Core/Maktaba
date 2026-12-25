-- name: word_check.plan
-- mode: read
-- scope: library $1
-- tables: transcripts, videos
SELECT t.video_id FROM transcripts t JOIN videos v ON v.id = t.video_id WHERE v.library_id = $1 AND t.is_active ORDER BY v.created_at DESC LIMIT $2
