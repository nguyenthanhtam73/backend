-- Win-back reminder steps, per-user per-VN-day reminder cap, and one-tap login tokens.
-- Additive only; safe to re-run.

CREATE TABLE IF NOT EXISTS winback_email_steps (
    user_id UUID NOT NULL,
    step SMALLINT NOT NULL CHECK (step IN (1, 3, 7)),
    sent_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (user_id, step)
);

CREATE INDEX IF NOT EXISTS idx_winback_email_steps_sent_at
    ON winback_email_steps (sent_at);

CREATE TABLE IF NOT EXISTS reminder_email_daily (
    user_id UUID NOT NULL,
    vn_date DATE NOT NULL,
    sent_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (user_id, vn_date)
);

CREATE TABLE IF NOT EXISTS auth_quick_link_tokens (
    token_hash VARCHAR(64) NOT NULL,
    user_id UUID NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (token_hash)
);

CREATE INDEX IF NOT EXISTS idx_auth_quick_link_tokens_user
    ON auth_quick_link_tokens (user_id);

CREATE INDEX IF NOT EXISTS idx_auth_quick_link_tokens_expires
    ON auth_quick_link_tokens (expires_at);