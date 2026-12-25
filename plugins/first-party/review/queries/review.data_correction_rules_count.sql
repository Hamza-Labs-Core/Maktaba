-- name: review.data_correction_rules_count
-- mode: read
-- scope: catalog
-- tables: correction_rules
SELECT count(*) AS correction_rules FROM correction_rules
