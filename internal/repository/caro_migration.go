package repository

import (
	"github.com/dadiary/backend/internal/domain"
	"gorm.io/gorm"
)

// applyCaro creates the Caro tables. Postgres runs migrations/052 as written;
// other databases (SQLite tests) build the same tables from the models.
func applyCaro(db *gorm.DB) error {
	if db == nil || db.Dialector == nil {
		return nil
	}
	if db.Dialector.Name() != "postgres" {
		return db.AutoMigrate(&domain.CaroMatch{}, &domain.CaroEntry{}, &domain.CaroBossWin{})
	}
	if !db.Migrator().HasTable(&domain.User{}) {
		return nil
	}
	return db.Exec(caroSQL).Error
}

// caroSQL is migrations/052_caro_wager.up.sql.
// TestCaroMigrationMatchesBoot keeps the two copies the same.
const caroSQL = `-- Cờ Caro Bé Da: matches, per-player entries (daily caps), and the daily
-- first Boss win. Additive only. Existing wallets and ledger rows stay.
--
-- cmd/api runs this file at boot: repository.AutoMigrate executes the same
-- text on Postgres (see applyCaro). Safe to run again.
--
-- "day" columns are the Asia/Ho_Chi_Minh calendar date. Xu moves only through
-- user_coin_ledger (caro_stake, caro_payout, caro_refund,
-- caro_boss_first_win). Deleting an account removes its entries and boss
-- wins and blanks its seat on shared matches.

CREATE TABLE IF NOT EXISTS caro_matches (
    id UUID NOT NULL,
    mode VARCHAR(8) NOT NULL,
    player_x UUID NOT NULL,
    player_o UUID NOT NULL,
    bot_persona VARCHAR(16) NOT NULL DEFAULT '',
    bot_tier VARCHAR(16) NOT NULL DEFAULT '',
    is_boss BOOLEAN NOT NULL DEFAULT FALSE,
    stake INTEGER NOT NULL DEFAULT 0,
    status VARCHAR(16) NOT NULL,
    winner VARCHAR(4) NOT NULL DEFAULT '',
    end_reason VARCHAR(16) NOT NULL DEFAULT '',
    moves VARCHAR(400) NOT NULL DEFAULT '',
    winner_expr VARCHAR(32) NOT NULL DEFAULT '',
    loser_expr VARCHAR(32) NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    heartbeat_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    ended_at TIMESTAMPTZ,
    PRIMARY KEY (id),
    CONSTRAINT caro_matches_stake_check CHECK (stake IN (0, 5, 10, 20)),
    CONSTRAINT caro_matches_mode_check CHECK (mode IN ('bot', 'pvp')),
    CONSTRAINT caro_matches_status_check CHECK (status IN ('active', 'finished', 'void'))
);

CREATE INDEX IF NOT EXISTS idx_caro_matches_status_heartbeat
    ON caro_matches (status, heartbeat_at);

CREATE INDEX IF NOT EXISTS idx_caro_matches_player_x ON caro_matches (player_x);

CREATE INDEX IF NOT EXISTS idx_caro_matches_player_o ON caro_matches (player_o);

CREATE TABLE IF NOT EXISTS caro_entries (
    match_id UUID NOT NULL,
    user_id UUID NOT NULL,
    seat VARCHAR(1) NOT NULL,
    opponent_key VARCHAR(48) NOT NULL,
    stake INTEGER NOT NULL DEFAULT 0,
    result VARCHAR(8) NOT NULL DEFAULT '',
    net INTEGER NOT NULL DEFAULT 0,
    payout INTEGER NOT NULL DEFAULT 0,
    boss_bonus INTEGER NOT NULL DEFAULT 0,
    day VARCHAR(10) NOT NULL,
    settled_day VARCHAR(10) NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    settled_at TIMESTAMPTZ,
    PRIMARY KEY (match_id, user_id),
    CONSTRAINT caro_entries_user_id_fkey
        FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE,
    CONSTRAINT caro_entries_stake_check CHECK (stake IN (0, 5, 10, 20)),
    CONSTRAINT caro_entries_payout_check CHECK (payout >= 0)
);

CREATE INDEX IF NOT EXISTS idx_caro_entries_user_day
    ON caro_entries (user_id, day);

CREATE INDEX IF NOT EXISTS idx_caro_entries_user_settled
    ON caro_entries (user_id, settled_day);

-- One live match per account.
CREATE UNIQUE INDEX IF NOT EXISTS ux_caro_entries_live
    ON caro_entries (user_id) WHERE result = '';

CREATE TABLE IF NOT EXISTS caro_boss_wins (
    user_id UUID NOT NULL,
    day VARCHAR(10) NOT NULL,
    match_id UUID NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (user_id, day),
    CONSTRAINT caro_boss_wins_user_id_fkey
        FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
);
`
