-- name: review.data_suspect_words_count
-- mode: read
-- scope: catalog
-- tables: word_flags
SELECT count(*) AS word_flags FROM word_flags
