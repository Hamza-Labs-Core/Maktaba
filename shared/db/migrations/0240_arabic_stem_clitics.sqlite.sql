-- +goose Up
-- +goose StatementBegin
--
-- SQLite parity sibling for slot 0240: maktaba_stem_prepare is a Postgres function (the
-- stemmed index's preparation); SQLite has no stemmed index (slot 0231's sibling). Its line
-- search finds a word's clitic forms by the word's core instead (api/internal/textnorm.Core).
-- As on Postgres, the keyword_index stage's seed is at version 3 (KEYWORD_INDEX_VERSION), as
-- a freshly migrated database's seed must match the graph; the Down puts version 2 back.
--
INSERT INTO job_stages
    (stage, label, subject_kinds, pool, lane, lane_order, version, debounce_sec,
     debounce_max_sec, max_attempts, edges, may_request, entry_for, legacy, hidden,
     external_write, write_mode, placement, enabled, disabled_reason)
VALUES
    ('keyword_index', 'Keyword index', '["video","library"]', 'cpu', 'speech', 5, 3, 0, 0, 3, '[]', '[]', '[]', 0, 0, 0, 'auto', 'any', 1, NULL)
ON CONFLICT (stage) DO UPDATE SET version = 3 WHERE job_stages.version < 3;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
UPDATE job_stages SET version = 2 WHERE stage = 'keyword_index' AND version = 3;
-- +goose StatementEnd
