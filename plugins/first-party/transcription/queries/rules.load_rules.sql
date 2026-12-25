-- name: rules.load_rules
-- mode: read
-- scope: catalog
-- tables: correction_rules
SELECT id, scope, scope_id, language, wrong, wrong_key, right_text, match_mode, action, enabled FROM correction_rules WHERE enabled = true AND language = $1
