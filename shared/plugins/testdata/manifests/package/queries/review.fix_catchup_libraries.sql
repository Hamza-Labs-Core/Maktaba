-- name: review.fix_catchup_libraries
-- mode: read
-- scope: catalog
-- tables: libraries
SELECT id AS subject_id FROM libraries
