package repository

import (
	"github.com/dadiary/backend/internal/domain"
	"gorm.io/gorm"
)

// applyAuthEmailCodes creates auth_email_codes and auth_email_limit_hits.
// Postgres runs migrations/057 as written; other databases (SQLite tests)
// build the same tables from the models.
func applyAuthEmailCodes(db *gorm.DB) error {
	if db == nil || db.Dialector == nil {
		return nil
	}
	if db.Dialector.Name() != "postgres" {
		return db.AutoMigrate(&domain.AuthEmailCode{}, &domain.AuthEmailLimitHit{})
	}
	return db.Exec(authEmailCodesSQL).Error
}

// authEmailCodesSQL is migrations/057_auth_email_codes.up.sql.
// TestAuthEmailCodesMigrationMatchesBoot keeps the two copies the same.
const authEmailCodesSQL = `-- Emailed 6-digit codes for passwordless login and password reset, and the
-- persisted rate limits around them. Two new tables, no change to existing ones.
--
-- cmd/api runs this file at boot: repository.AutoMigrate executes the same
-- text on Postgres (see applyAuthEmailCodes). Safe to run again.
--
-- auth_email_codes holds at most one code per (purpose, address); a new request
-- replaces it. email_hash is SHA-256 of the normalized address and code_hash is
-- an HMAC, so neither the address nor the code is stored. A row is also written
-- for addresses with no account, so both cases behave the same on verify.
--
-- auth_email_limit_hits is one row per counted event. There is no foreign key
-- to users. Account deletion removes the rows keyed by the account's address.
-- Rows older than 48 hours are purged by the API.

CREATE TABLE IF NOT EXISTS auth_email_codes (
    purpose VARCHAR(16) NOT NULL,
    email_hash VARCHAR(64) NOT NULL,
    code_hash VARCHAR(64) NOT NULL,
    attempts BIGINT NOT NULL DEFAULT 0,
    expires_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (purpose, email_hash),
    CONSTRAINT auth_email_codes_purpose_check CHECK (purpose IN ('login', 'reset'))
);

CREATE INDEX IF NOT EXISTS idx_auth_email_codes_expires
    ON auth_email_codes (expires_at);

CREATE TABLE IF NOT EXISTS auth_email_limit_hits (
    id UUID NOT NULL,
    scope VARCHAR(16) NOT NULL,
    purpose VARCHAR(16) NOT NULL DEFAULT '',
    key_hash VARCHAR(64) NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (id)
);

CREATE INDEX IF NOT EXISTS idx_auth_email_limit_hits_key
    ON auth_email_limit_hits (scope, key_hash, created_at);

CREATE INDEX IF NOT EXISTS idx_auth_email_limit_hits_created
    ON auth_email_limit_hits (created_at);
`
