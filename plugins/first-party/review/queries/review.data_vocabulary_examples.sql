-- name: review.data_vocabulary_examples
-- mode: read
-- scope: catalog
-- tables: vocabulary
SELECT term AS title, kind AS detail, created_at AS at FROM vocabulary ORDER BY created_at DESC LIMIT 5
