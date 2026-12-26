package repository

import (
	"github.com/dadiary/backend/internal/domain"
	"gorm.io/gorm"
)

func aiActivityModels() []any {
	return []any{
		&domain.UserAIFriendship{},
		&domain.AIQuizAnswer{},
		&domain.AILostItemClaim{},
		&domain.AIWashSession{},
		&domain.AIRoomVisit{},
		&domain.AILobbyGreet{},
	}
}

// applyAIActivities creates the AI Companion activity tables. Postgres runs
// migrations/051 as written; other databases (SQLite tests) build the same
// tables from the models.
func applyAIActivities(db *gorm.DB) error {
	if db == nil || db.Dialector == nil {
		return nil
	}
	if db.Dialector.Name() != "postgres" {
		return db.AutoMigrate(aiActivityModels()...)
	}
	if !db.Migrator().HasTable(&domain.User{}) {
		return nil
	}
	return db.Exec(aiActivitySQL).Error
}

// aiActivitySQL is migrations/051_ai_companion_activities.up.sql.
// TestAIActivityMigrationMatchesBoot keeps the two copies the same.
const aiActivitySQL = `-- Deep AI Companion activities: friendship levels, the daily quiz, the daily
-- lost item, the face wash timer, the private room visitor, and lobby
-- greetings. Additive only. Existing check-ins, routines, rooms, wallets, and
-- ledger rows stay.
--
-- cmd/api runs this file at boot: repository.AutoMigrate executes the same
-- text on Postgres (see applyAIActivities). Safe to run again.
--
-- "day" columns are the Asia/Ho_Chi_Minh calendar date. Xu is credited only
-- through user_coin_ledger. Deleting the account removes every row here.

CREATE TABLE IF NOT EXISTS user_ai_friendships (
    user_id UUID NOT NULL,
    persona VARCHAR(16) NOT NULL,
    points INTEGER NOT NULL DEFAULT 0,
    level INTEGER NOT NULL DEFAULT 1,
    daily_points_day VARCHAR(10) NOT NULL DEFAULT '',
    daily_points INTEGER NOT NULL DEFAULT 0,
    last_interaction_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (user_id, persona),
    CONSTRAINT user_ai_friendships_user_id_fkey
        FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE,
    CONSTRAINT user_ai_friendships_points_check CHECK (points >= 0),
    CONSTRAINT user_ai_friendships_level_check CHECK (level BETWEEN 1 AND 5),
    CONSTRAINT user_ai_friendships_daily_points_check CHECK (daily_points >= 0)
);

CREATE TABLE IF NOT EXISTS ai_quiz_answers (
    user_id UUID NOT NULL,
    day VARCHAR(10) NOT NULL,
    question_id VARCHAR(64) NOT NULL,
    host_persona VARCHAR(16) NOT NULL,
    selected_index INTEGER NOT NULL,
    correct BOOLEAN NOT NULL,
    coins BIGINT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (user_id, day),
    CONSTRAINT ai_quiz_answers_user_id_fkey
        FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS ai_lost_item_claims (
    user_id UUID NOT NULL,
    day VARCHAR(10) NOT NULL,
    item_id VARCHAR(32) NOT NULL,
    owner_persona VARCHAR(16) NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (user_id, day),
    CONSTRAINT ai_lost_item_claims_user_id_fkey
        FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS ai_wash_sessions (
    id UUID NOT NULL,
    user_id UUID NOT NULL,
    persona VARCHAR(16) NOT NULL,
    started_at TIMESTAMPTZ NOT NULL,
    target_seconds INTEGER NOT NULL,
    min_seconds INTEGER NOT NULL,
    completed_at TIMESTAMPTZ,
    PRIMARY KEY (id),
    CONSTRAINT ai_wash_sessions_user_id_fkey
        FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_ai_wash_sessions_user_started
    ON ai_wash_sessions (user_id, started_at);

CREATE UNIQUE INDEX IF NOT EXISTS ux_ai_wash_sessions_open
    ON ai_wash_sessions (user_id) WHERE completed_at IS NULL;

CREATE TABLE IF NOT EXISTS ai_room_visits (
    user_id UUID NOT NULL,
    day VARCHAR(10) NOT NULL,
    persona VARCHAR(16) NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (user_id, day),
    CONSTRAINT ai_room_visits_user_id_fkey
        FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS ai_lobby_greets (
    user_id UUID NOT NULL,
    day VARCHAR(10) NOT NULL,
    persona VARCHAR(16) NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (user_id, day, persona),
    CONSTRAINT ai_lobby_greets_user_id_fkey
        FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
);
`
