-- name: gazetteer.load_names.4
-- mode: read
-- scope: library $1
-- tables: youtube_channels
SELECT title AS name FROM youtube_channels WHERE library_id = $1
