-- name: word_check.plan.2
-- mode: read
-- scope: library $1
-- tables: processing_done_subjects, processing_jobs, transcripts, videos
SELECT t.video_id FROM transcripts t JOIN videos v ON v.id = t.video_id WHERE v.library_id = $1 AND t.is_active   AND NOT EXISTS (SELECT 1 FROM processing_done_subjects d                   WHERE d.library_id = v.library_id AND d.stage = 'word_check'                     AND d.subject_id = t.video_id)   AND NOT EXISTS (SELECT 1 FROM processing_jobs j                   WHERE j.stage = 'word_check' AND j.subject_id = t.video_id                     AND j.state IN ('pending', 'claimed', 'running', 'paused',                                     'resuming')) ORDER BY v.created_at DESC LIMIT $2
