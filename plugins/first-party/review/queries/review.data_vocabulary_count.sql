-- name: review.data_vocabulary_count
-- mode: read
-- scope: catalog
-- tables: vocab_pairs, vocabulary
SELECT (SELECT count(*) FROM vocab_pairs) AS vocab_pairs, (SELECT count(*) FROM vocabulary) AS vocabulary
