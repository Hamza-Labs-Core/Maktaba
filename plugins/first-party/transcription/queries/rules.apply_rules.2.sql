-- name: rules.apply_rules.2
-- mode: read
-- scope: transcript $1
-- tables: transcript_segments
SELECT seq, start_sec, end_sec, text, word_data FROM transcript_segments WHERE transcript_id = $1 ORDER BY seq
