-- Set when a password is reset. Access JWTs issued before this instant are
-- rejected. NULL (every existing row) rejects nothing.
-- Boot schema comes from GORM AutoMigrate in repository.AutoMigrate, which
-- does not read this file. Apply it by hand on Postgres when that AutoMigrate
-- is not the source of truth.

ALTER TABLE users
    ADD COLUMN IF NOT EXISTS password_changed_at TIMESTAMPTZ;
