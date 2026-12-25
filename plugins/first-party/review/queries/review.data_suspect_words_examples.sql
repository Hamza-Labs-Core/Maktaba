-- name: review.data_suspect_words_examples
-- mode: read
-- scope: catalog
-- tables: word_flags
SELECT original AS title, status AS detail, created_at AS at FROM word_flags ORDER BY id DESC LIMIT 5
