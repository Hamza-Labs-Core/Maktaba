-- +goose Up
-- +goose StatementBegin
--
-- Slot 0245 (Epic 62 story 62.03): the rights a user holds beside is_admin.
--
-- One row per (user, right). The only right is `review`: correcting transcripts in the
-- libraries where the user's library_acl role is write or admin
-- (api/internal/auth/authz/review.go). An admin holds every right without a row.
-- A deleted user's rows go with them; their edits keep their user_id (transcript_edits has
-- no key to users). granted_by is the admin who granted it, kept when that admin goes.
--
-- Copied to the machines with users and library_acl (no secret). maktaba_worker: the
-- default rights (it never reads it). Additive.
--
CREATE TABLE IF NOT EXISTS user_rights (
    user_id     UUID        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name        TEXT        NOT NULL CHECK (name IN ('review')),
    granted_by  UUID,
    granted_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, name)
);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS user_rights;
-- +goose StatementEnd
