-- name: gazetteer.load_names
-- mode: read
-- scope: library $1
-- tables: libraries
SELECT name FROM libraries WHERE id = $1
