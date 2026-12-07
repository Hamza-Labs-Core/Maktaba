-- name: review.similar_search
-- mode: read
-- scope: libraries $1
-- tables: transcript_segments
SELECT transcript_id, seq, text FROM transcript_segments WHERE text LIKE $2 LIMIT 200
