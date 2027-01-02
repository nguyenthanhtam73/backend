package repository

import (
	"github.com/dadiary/backend/internal/domain"
	"gorm.io/gorm"
)

func applyWinbackAndQuickLink(db *gorm.DB) error {
	if db == nil || db.Dialector == nil {
		return nil
	}
	if db.Dialector.Name() != "postgres" {
		return db.AutoMigrate(
			&domain.WinbackEmailStep{},
			&domain.ReminderEmailDaily{},
			&domain.AuthQuickLinkToken{},
			&domain.WinbackEmailRunDay{},
			&domain.WinbackEmailDryRunDay{},
		)
	}
	if err := db.Exec(winbackAndQuickLinkSQL).Error; err != nil {
		return err
	}
	return applyWinbackRunDay(db)
}

func applyWinbackRunDay(db *gorm.DB) error {
	if db == nil || db.Dialector == nil {
		return nil
	}
	if db.Dialector.Name() != "postgres" {
		return db.AutoMigrate(&domain.WinbackEmailRunDay{})
	}
	return db.Exec(winbackRunDaySQL).Error
}

func applyWinbackDryRunDay(db *gorm.DB) error {
	if db == nil || db.Dialector == nil {
		return nil
	}
	if db.Dialector.Name() != "postgres" {
		return db.AutoMigrate(&domain.WinbackEmailDryRunDay{})
	}
	return db.Exec(winbackDryRunDaySQL).Error
}

const winbackRunDaySQL = `-- mirror of migrations/062_winback_run_day.up.sql
CREATE TABLE IF NOT EXISTS winback_email_run_days (
    vn_date DATE NOT NULL PRIMARY KEY,
    halted BOOLEAN NOT NULL DEFAULT FALSE,
    finished_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
`

const winbackDryRunDaySQL = `-- mirror of migrations/063_winback_dry_run_day.up.sql
CREATE TABLE IF NOT EXISTS winback_email_dry_run_days (
    vn_date DATE NOT NULL PRIMARY KEY,
    finished_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
`

const winbackAndQuickLinkSQL = `-- mirror of migrations/061_winback_and_quick_link.up.sql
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
`
