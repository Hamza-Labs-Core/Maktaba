-- +goose Up
-- +goose StatementBegin
--
-- SQLite parity sibling for slot 0240: maktaba_stem_prepare is a Postgres function (the
-- stemmed index's preparation); SQLite has no stemmed index (slot 0231's sibling). Its line
-- search finds a word's clitic forms by the word's core instead (api/internal/textnorm.Core).
-- Nothing to change; the slot keeps numbering aligned.
--
SELECT 1;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
SELECT 1;
-- +goose StatementEnd
