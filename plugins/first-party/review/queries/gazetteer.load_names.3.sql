-- name: gazetteer.load_names.3
-- mode: read
-- scope: library $1
-- tables: speakers, videos
SELECT DISTINCT s.name FROM speakers s JOIN videos v ON v.id = s.video_id WHERE v.library_id = $1
