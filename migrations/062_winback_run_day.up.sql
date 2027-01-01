-- One row per Vietnam civil day: win-back evening pass finished or halted (no re-run same day).
CREATE TABLE IF NOT EXISTS winback_email_run_days (
    vn_date DATE NOT NULL PRIMARY KEY,
    halted BOOLEAN NOT NULL DEFAULT FALSE,
    finished_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);