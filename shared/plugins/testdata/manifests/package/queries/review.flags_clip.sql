-- name: review.flags_clip
-- mode: read
-- scope: libraries $1
-- tables: word_flags
SELECT video_id, start_sec, end_sec FROM word_flags WHERE library_id = ANY($1) AND id = $2
