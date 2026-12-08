-- name: store.desired
-- mode: read
-- scope: catalog
-- tables: components
SELECT id, want, hold_by, hold_at, generation FROM components
