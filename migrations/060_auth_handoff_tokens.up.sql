-- One-time tokens that move a signed-in session from an in-app browser to
-- Chrome or Safari. One new table, no change to existing ones.
--
-- cmd/api runs this file at boot: repository.AutoMigrate executes the same
-- text on Postgres (see applyAuthHandoff). Safe to run again. It does not
-- depend on migrations 057 to 059.
--
-- One row per account, so a new mint replaces the previous token. Only hashes
-- are stored. Rows are removed on use, on logout, on account deletion, and by
-- the expiry sweep. There is no foreign key to users, so creating the table
-- takes no lock there.

CREATE TABLE IF NOT EXISTS auth_handoff_tokens (
    user_id UUID NOT NULL,
    token_hash VARCHAR(64) NOT NULL,
    credential_hash VARCHAR(64) NOT NULL,
    network_hash VARCHAR(64) NOT NULL DEFAULT '',
    return_path VARCHAR(512) NOT NULL DEFAULT '',
    expires_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (user_id)
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_auth_handoff_tokens_token_hash
    ON auth_handoff_tokens (token_hash);
