-- +goose Up
-- +goose StatementBegin
--
-- Slot 0241 (story 5.8, cross-language keyword search): the search queries' translations.
--
-- A search translates its query once, into the library's other language (Arabic and
-- English), with a local model (the pipeline's Translate RPC: opus-mt through CTranslate2),
-- and searches the keyword indexes with the query or its translation. This table keeps each
-- translation, so a query is put to the model once: the API reads it here (behind an LRU of
-- its own) before it calls the pipeline.
--
--   query_norm     the query as translated: lower case, its spaces collapsed
--   source_lang    the query's language ('ar', 'en')
--   target_lang    the translation's
--   model          the model id (Helsinki-NLP/opus-mt-ar-en@ct2-int8): a new model is a new
--                  key, so it never serves an older model's translation
--   translation    the model's answer ('' when it had none worth searching)
--   created_at_ms  when it was translated (Unix milliseconds, as on SQLite)
--
-- Holds no user and no library: the same words translate the same for everyone. Only the
-- home API reads and writes it: nothing for maktaba_worker. Additive.
--
CREATE TABLE IF NOT EXISTS search_translations (
    query_norm    TEXT   NOT NULL,
    source_lang   TEXT   NOT NULL,
    target_lang   TEXT   NOT NULL,
    model         TEXT   NOT NULL,
    translation   TEXT   NOT NULL,
    created_at_ms BIGINT NOT NULL,
    PRIMARY KEY (query_norm, source_lang, target_lang, model)
);
-- +goose StatementEnd

-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'maktaba_worker') THEN
        -- slot 0103's default privileges gave the group role rights on new tables: the
        -- home API is the only reader and writer of the translations.
        REVOKE ALL ON search_translations FROM maktaba_worker;
    END IF;
END
$$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS search_translations;
-- +goose StatementEnd
