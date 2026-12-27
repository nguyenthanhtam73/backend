package repository

import (
	"github.com/dadiary/backend/internal/domain"
	"gorm.io/gorm"
)

// applyCaroInvites creates the friend invite table and columns. Postgres runs
// migrations/054 as written; other databases (SQLite tests) build the same
// schema from the models.
func applyCaroInvites(db *gorm.DB) error {
	if db == nil || db.Dialector == nil {
		return nil
	}
	if db.Dialector.Name() != "postgres" {
		return db.AutoMigrate(&domain.CaroMatch{}, &domain.CaroEntry{}, &domain.CaroInvite{})
	}
	if !db.Migrator().HasTable(&domain.User{}) {
		return nil
	}
	return db.Exec(caroInviteSQL).Error
}

// caroInviteSQL is migrations/054_caro_invites.up.sql.
// TestCaroInviteMigrationMatchesBoot keeps the two copies the same.
const caroInviteSQL = `-- Cờ Caro friend invites: a shareable link for one 0 xu match with a guest
-- who has no account. Additive only. Existing wallets and Caro rows stay.
--
-- cmd/api runs this file at boot: repository.AutoMigrate executes the same
-- text on Postgres (see applyCaroInvites). Safe to run again.
--
-- On caro_matches, guest_seat marks an invite match and that seat's player id
-- is the zero UUID, so no users row is needed. A guest has no caro_entries
-- row. unranked marks a win left out of the daily quest and weekly board.
-- Deleting an account removes its invites and the matches they started.

ALTER TABLE caro_matches ADD COLUMN IF NOT EXISTS guest_seat VARCHAR(1) NOT NULL DEFAULT '';

ALTER TABLE caro_matches ADD COLUMN IF NOT EXISTS guest_name VARCHAR(96) NOT NULL DEFAULT '';

ALTER TABLE caro_entries ADD COLUMN IF NOT EXISTS unranked BOOLEAN NOT NULL DEFAULT FALSE;

CREATE TABLE IF NOT EXISTS caro_invites (
    code VARCHAR(16) NOT NULL,
    inviter_user_id UUID NOT NULL,
    inviter_name VARCHAR(96) NOT NULL DEFAULT '',
    inviter_outfit VARCHAR(64) NOT NULL DEFAULT '',
    inviter_hair VARCHAR(64) NOT NULL DEFAULT '',
    inviter_accessory VARCHAR(64) NOT NULL DEFAULT '',
    inviter_gender VARCHAR(16) NOT NULL DEFAULT '',
    status VARCHAR(16) NOT NULL,
    match_mode VARCHAR(8) NOT NULL DEFAULT '',
    match_id UUID NOT NULL,
    guest_id UUID NOT NULL,
    guest_name VARCHAR(96) NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    expires_at TIMESTAMPTZ NOT NULL,
    claimed_at TIMESTAMPTZ,
    started_at TIMESTAMPTZ,
    PRIMARY KEY (code),
    CONSTRAINT caro_invites_inviter_user_id_fkey
        FOREIGN KEY (inviter_user_id) REFERENCES users(id) ON DELETE CASCADE,
    CONSTRAINT caro_invites_status_check CHECK (status IN ('waiting', 'active', 'completed', 'canceled')),
    CONSTRAINT caro_invites_match_mode_check CHECK (match_mode IN ('', 'bot', 'pvp'))
);

CREATE INDEX IF NOT EXISTS idx_caro_invites_inviter_status
    ON caro_invites (inviter_user_id, status);

CREATE INDEX IF NOT EXISTS idx_caro_invites_match_id ON caro_invites (match_id);
`
