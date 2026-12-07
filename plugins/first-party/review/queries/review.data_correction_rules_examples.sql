-- name: review.data_correction_rules_examples
-- mode: read
-- scope: catalog
-- tables: correction_rules
SELECT wrong || ' → ' || right_text AS title, action AS detail, created_at AS at FROM correction_rules ORDER BY created_at DESC LIMIT 5
