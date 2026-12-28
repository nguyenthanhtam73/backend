-- AI cosmetic compatibility checks: one row per request that was allowed to
-- reach the model. It backs the per-user rolling quota and the per-IP cap.
-- Product names and photos are never stored.
--
-- cmd/api runs this file at boot: repository.AutoMigrate executes the same
-- text on Postgres (see applyCompatibilityChecks). Safe to run again.
--
-- status "pending" is a reserved slot while the model call runs, "completed"
-- spends user quota, and "failed" (provider error) counts only toward the IP
-- cap. There is no foreign key to users: account deletion replaces user_id so
-- the IP cap cannot be reset by deleting and re-registering.

CREATE TABLE IF NOT EXISTS compatibility_checks (
    id UUID NOT NULL,
    user_id UUID NOT NULL,
    ip_hash VARCHAR(64) NOT NULL DEFAULT '',
    status VARCHAR(16) NOT NULL DEFAULT 'pending',
    is_valid_cosmetics BOOLEAN NOT NULL DEFAULT FALSE,
    verdict VARCHAR(16),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (id),
    CONSTRAINT compatibility_checks_status_check CHECK (status IN ('pending', 'completed', 'failed'))
);

CREATE INDEX IF NOT EXISTS idx_compatibility_checks_user_created
    ON compatibility_checks (user_id, created_at);

CREATE INDEX IF NOT EXISTS idx_compatibility_checks_ip_created
    ON compatibility_checks (ip_hash, created_at);
