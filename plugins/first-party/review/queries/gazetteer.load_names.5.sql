-- name: gazetteer.load_names.5
-- mode: read
-- scope: subject $1
-- tables: videos
SELECT title AS name FROM videos WHERE id = $1
