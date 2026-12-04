-- name: rules.apply_rules.7
-- mode: read
-- scope: subject $1
-- tables: transcript_edits, transcript_segments, transcripts
SELECT e.before, e.after, s.start_sec FROM transcript_edits e JOIN transcripts t ON t.id = e.transcript_id JOIN transcript_segments s   ON s.transcript_id = e.transcript_id AND s.seq = e.segment_seq WHERE t.video_id = $1 AND e.undone_at IS NOT NULL
