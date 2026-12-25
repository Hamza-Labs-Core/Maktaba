-- name: rules.apply_rules.6
-- mode: write
-- scope: catalog
-- tables: correction_rules*
UPDATE correction_rules SET hits = hits + $2, updated_at = $3 WHERE id = $1
