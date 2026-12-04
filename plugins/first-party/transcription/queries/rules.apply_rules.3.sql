-- name: rules.apply_rules.3
-- mode: read
-- scope: transcript $1
-- tables: transcript_edits
SELECT segment_seq, char_start, after FROM transcript_edits WHERE transcript_id = $1 AND undone_at IS NULL
