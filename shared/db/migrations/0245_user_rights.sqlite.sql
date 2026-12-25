-- +goose Up
-- +goose StatementBegin
--
-- SQLite parity sibling for slot 0245 (Epic 62 story 62.03): user_rights.
--
CREATE TABLE IF NOT EXISTS user_rights (
    user_id     TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name        TEXT NOT NULL CHECK (name IN ('review')),
    granted_by  TEXT,
    granted_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    PRIMARY KEY (user_id, name)
);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS user_rights;
-- +goose StatementEnd
