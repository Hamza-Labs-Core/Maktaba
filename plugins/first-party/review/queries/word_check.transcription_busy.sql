-- name: word_check.transcription_busy
-- mode: read
-- scope: catalog
-- tables: processing_jobs
SELECT 1 FROM processing_jobs WHERE stage = 'transcribe' AND state IN ('pending', 'claimed', 'running', 'resuming') LIMIT 1
