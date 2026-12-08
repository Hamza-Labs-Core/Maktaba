-- name: gazetteer.load_names.2
-- mode: read
-- scope: library $1
-- tables: series
SELECT COALESCE(name_override, name) AS name FROM series WHERE library_id = $1
