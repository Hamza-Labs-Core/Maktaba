-- +goose Up
-- Story 50.37: a name and certificate for every home, with no account. A home with no account is
-- known by its key (its home ID is the key's, direct.KeyHomeID); a linked home that binds its key
-- over its tunnel has server_id set, and its row then serves its home list's entries and the
-- outside check as a direct_certs row does. Only the public key, the CSR until it is issued and the
-- public chain are kept, never a private key, an account or an address. A row with no server is
-- deleted 120 days after the home's last request (the worker).
CREATE TABLE IF NOT EXISTS direct_homes (
    home_id      TEXT        PRIMARY KEY,
    public_key   BYTEA       NOT NULL UNIQUE,  -- SubjectPublicKeyInfo (DER)
    domain       TEXT        NOT NULL,
    ca           TEXT        NOT NULL,
    server_id    UUID        UNIQUE REFERENCES servers(id) ON DELETE SET NULL,
    csr          BYTEA,                        -- waiting for the worker (DER); null once issued
    csr_at       TIMESTAMPTZ,                  -- the last CSR accepted (one per 6 hours)
    cert_pem     TEXT,
    issued_at    TIMESTAMPTZ,                  -- the first certificate: counts against the domain's week
    renewed_at   TIMESTAMPTZ,
    not_after    TIMESTAMPTZ,
    error        TEXT,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_seen_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS direct_homes_domain_issued ON direct_homes (domain, issued_at);
CREATE INDEX IF NOT EXISTS direct_homes_created ON direct_homes (created_at);
CREATE INDEX IF NOT EXISTS direct_homes_lapsed ON direct_homes (last_seen_at) WHERE server_id IS NULL;
CREATE INDEX IF NOT EXISTS direct_homes_pending ON direct_homes (updated_at) WHERE csr IS NOT NULL;

-- +goose Down
DROP TABLE IF EXISTS direct_homes;
