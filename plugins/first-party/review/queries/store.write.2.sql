-- name: store.write.2
-- mode: read
-- scope: transcript $1
-- tables: word_flags
SELECT id, segment_seq, char_start, status, resolved_by, reasons, key, language, scores FROM word_flags WHERE transcript_id = $1
