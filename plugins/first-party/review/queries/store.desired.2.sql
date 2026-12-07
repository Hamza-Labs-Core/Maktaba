-- name: store.desired.2
-- mode: read
-- scope: catalog
-- tables: 
SELECT id, want, hold_by, hold_at, generation FROM component_desired_for($1::uuid)
