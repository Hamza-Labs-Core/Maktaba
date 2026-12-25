-- name: rules.apply_rules.8
-- mode: read
-- scope: subject $1
-- tables: word_flags
SELECT transcript_id, segment_seq, char_start, start_sec, scores, key FROM word_flags WHERE video_id = $1 AND kind = 'word'
