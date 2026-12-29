-- Counts password resets. Access and refresh JWTs carry the count they were
-- issued under and are rejected once it moves on. Every existing row and every
-- token without the claim is 0, so nothing is signed out by adding it.
-- Boot schema comes from GORM AutoMigrate in repository.AutoMigrate, which
-- does not read this file. Apply it by hand on Postgres when that AutoMigrate
-- is not the source of truth.

ALTER TABLE users
    ADD COLUMN IF NOT EXISTS password_version BIGINT NOT NULL DEFAULT 0;
