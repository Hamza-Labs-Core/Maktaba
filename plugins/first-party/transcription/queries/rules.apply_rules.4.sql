-- name: rules.apply_rules.4
-- mode: write
-- scope: transcript $2
-- tables: transcript_edits*
INSERT INTO transcript_edits (id, transcript_id, segment_seq, char_start, char_len,  before, after, batch_id, batch_seq) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
