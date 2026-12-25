-- +goose Up
-- +goose StatementBegin
--
-- SQLite parity sibling for slot 0241 (story 5.8): the search queries' translations. Same
-- columns and key; times are Unix milliseconds on both.
--
CREATE TABLE IF NOT EXISTS search_translations (
    query_norm    TEXT    NOT NULL,
    source_lang   TEXT    NOT NULL,
    target_lang   TEXT    NOT NULL,
    model         TEXT    NOT NULL,
    translation   TEXT    NOT NULL,
    created_at_ms INTEGER NOT NULL,
    PRIMARY KEY (query_norm, source_lang, target_lang, model)
);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS search_translations;
-- +goose StatementEnd
