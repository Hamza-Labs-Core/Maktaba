-- name: review.data_correction_rules_delete
-- mode: write
-- scope: inventory
-- tables: correction_rules*
DELETE FROM correction_rules WHERE id > $2 AND id <= (
  SELECT id FROM (SELECT id FROM correction_rules WHERE id > $2 ORDER BY id LIMIT $1) page
  ORDER BY id DESC LIMIT 1)
RETURNING id
