-- name: transcribe.apply_correction_rules.3
-- mode: write
-- scope: transcript $1
-- tables: transcripts*
UPDATE transcripts SET metadata = COALESCE(metadata, '{}'::jsonb) || '{"rules_skipped": true}'::jsonb WHERE id = $1
