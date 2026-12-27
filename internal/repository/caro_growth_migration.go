package repository

import (
	"github.com/dadiary/backend/internal/domain"
	"gorm.io/gorm"
)

// applyCaroGrowth creates the daily quest and weekly stats tables. Postgres
// runs migrations/053 as written; other databases (SQLite tests) build the
// same tables from the models.
func applyCaroGrowth(db *gorm.DB) error {
	if db == nil || db.Dialector == nil {
		return nil
	}
	if db.Dialector.Name() != "postgres" {
		return db.AutoMigrate(&domain.CaroDailyQuestClaim{}, &domain.CaroWeeklyStat{})
	}
	if !db.Migrator().HasTable(&domain.User{}) {
		return nil
	}
	return db.Exec(caroGrowthSQL).Error
}

// caroGrowthSQL is migrations/053_caro_growth.up.sql.
// TestCaroGrowthMigrationMatchesBoot keeps the two copies the same.
const caroGrowthSQL = `-- Cờ Caro Growth Pack: the daily quest claim and the weekly win, loss, and
-- streak counters. Additive only. Existing wallets and Caro rows stay.
--
-- cmd/api runs this file at boot: repository.AutoMigrate executes the same
-- text on Postgres (see applyCaroGrowth). Safe to run again.
--
-- day_vn is the Asia/Ho_Chi_Minh calendar date. week_key is that week's
-- Monday. The quest reward moves through user_coin_ledger (caro_daily_quest).
-- Deleting an account removes its rows from both tables.

CREATE TABLE IF NOT EXISTS caro_daily_quest_claims (
    user_id UUID NOT NULL,
    day_vn VARCHAR(10) NOT NULL,
    reward_xu INTEGER NOT NULL,
    claimed_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (user_id, day_vn),
    CONSTRAINT caro_daily_quest_claims_user_id_fkey
        FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE,
    CONSTRAINT caro_daily_quest_claims_reward_check CHECK (reward_xu > 0)
);

CREATE TABLE IF NOT EXISTS caro_weekly_stats (
    user_id UUID NOT NULL,
    week_key VARCHAR(10) NOT NULL,
    nickname VARCHAR(96) NOT NULL DEFAULT '',
    wins INTEGER NOT NULL DEFAULT 0,
    losses INTEGER NOT NULL DEFAULT 0,
    draws INTEGER NOT NULL DEFAULT 0,
    current_streak INTEGER NOT NULL DEFAULT 0,
    best_streak INTEGER NOT NULL DEFAULT 0,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (user_id, week_key),
    CONSTRAINT caro_weekly_stats_user_id_fkey
        FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE,
    CONSTRAINT caro_weekly_stats_counts_check
        CHECK (wins >= 0 AND losses >= 0 AND draws >= 0 AND current_streak >= 0 AND best_streak >= current_streak)
);

CREATE INDEX IF NOT EXISTS idx_caro_weekly_stats_rank
    ON caro_weekly_stats (week_key, wins DESC, best_streak DESC, current_streak DESC, updated_at);

CREATE INDEX IF NOT EXISTS idx_caro_weekly_stats_streak
    ON caro_weekly_stats (week_key, current_streak);
`
