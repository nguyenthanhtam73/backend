-- Records that the disabled-flag dry run already ran for a VN date (does not block live send).
CREATE TABLE IF NOT EXISTS winback_email_dry_run_days (
    vn_date DATE NOT NULL PRIMARY KEY,
    finished_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);