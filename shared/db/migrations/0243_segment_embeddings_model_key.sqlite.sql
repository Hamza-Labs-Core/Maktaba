-- +goose Up
-- +goose StatementBegin
--
-- SQLite parity sibling for slot 0243 (segment_embeddings keyed by (segment_id, model)).
-- SQLite has no pgvector or segment_embeddings table (slot 0152); no-op SELECT keeps
-- goose in lock-step on both backends.
--
SELECT 1;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
SELECT 1;
-- +goose StatementEnd
