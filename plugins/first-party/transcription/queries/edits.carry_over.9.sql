-- name: edits.carry_over.9
-- mode: write
-- scope: transcript $2
-- tables: transcript_edits*
INSERT INTO transcript_edits (id, transcript_id, segment_seq, char_start, char_len, before, after, user_id, batch_id, batch_seq, carried_from) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
