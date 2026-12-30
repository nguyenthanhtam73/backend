package repository

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// RetentionAccount is one account that is not soft-deleted. Email is read only
// to leave out test and staff accounts; it is never returned by the API.
type RetentionAccount struct {
	ID          uuid.UUID
	Email       string
	CreatedAt   time.Time
	SourceGroup string
}

// RetentionActivityDay is one Vietnam civil day (YYYY-MM-DD) on which an
// account did something.
type RetentionActivityDay struct {
	UserID uuid.UUID
	Day    string
}

// retentionSignals are the rows that only exist, or only get that date, because
// the account holder did something. A column of kind date already holds the
// Vietnam day. A timestamp column is converted.
//
// Rows a server job or another person writes for an account (coin ledger,
// room rewards, Caro invite entries) are not listed.
var retentionSignals = []struct {
	table, column, where string
	isDate               bool
}{
	{table: "skin_checks", column: "check_date", isDate: true},
	// A ticked care step. routine_date is the care day, which rolls at 04:00.
	{table: "routine_entries", column: "routine_date", where: "any_step_done", isDate: true},
	// A new session row is a sign-in or a token refresh. Rotated and logged
	// out sessions stay in the table.
	{table: "refresh_sessions", column: "created_at"},
	{table: "funnel_events", column: "server_ts", where: "user_id IS NOT NULL"},
	{table: "paywall_views", column: "created_at", where: "user_id IS NOT NULL"},
	{table: "usage_events", column: "created_at"},
	{table: "compatibility_checks", column: "created_at"},
	{table: "push_click_events", column: "created_at"},
	{table: "daily_quest_claims", column: "created_at"},
	{table: "mascot_room_tree_waters", column: "created_at"},
	{table: "ai_quiz_answers", column: "created_at"},
	{table: "ai_wash_sessions", column: "started_at"},
}

// RetentionRepository reads signups and activity days. It only reads.
type RetentionRepository struct {
	db *gorm.DB
}

// NewRetentionRepository returns a repository backed by GORM.
func NewRetentionRepository(db *gorm.DB) *RetentionRepository {
	return &RetentionRepository{db: db}
}

// Accounts returns every account that is not soft-deleted, with its signup
// source group.
func (r *RetentionRepository) Accounts(ctx context.Context) ([]RetentionAccount, error) {
	if r == nil || r.db == nil {
		return nil, fmt.Errorf("database not configured")
	}
	var out []RetentionAccount
	err := r.db.WithContext(ctx).Raw(`
SELECT u.id, u.email, u.created_at, ` + signupSourceSQL + ` AS source_group
FROM users u
LEFT JOIN signup_attributions a ON a.user_id = u.id
WHERE u.deleted_at IS NULL`).Scan(&out).Error
	if err != nil {
		return nil, fmt.Errorf("retention accounts: %w", err)
	}
	return out, nil
}

// ActivityDays returns each (account, Vietnam day) with at least one signal,
// once. Soft-deleted rows count: the person was there that day.
func (r *RetentionRepository) ActivityDays(ctx context.Context) ([]RetentionActivityDay, error) {
	if r == nil || r.db == nil {
		return nil, fmt.Errorf("database not configured")
	}
	postgres := r.db.Dialector.Name() == "postgres"
	parts := make([]string, len(retentionSignals))
	for i, s := range retentionSignals {
		var day string
		switch {
		case postgres && s.isDate:
			day = "to_char(" + s.column + ", 'YYYY-MM-DD')"
		case postgres:
			day = "to_char(" + s.column + " AT TIME ZONE 'Asia/Ho_Chi_Minh', 'YYYY-MM-DD')"
		case s.isDate:
			day = "substr(" + s.column + ", 1, 10)"
		default:
			// SQLite (tests). Vietnam has no daylight saving.
			day = "date(" + s.column + ", '+7 hours')"
		}
		parts[i] = "SELECT user_id, " + day + " AS day FROM " + s.table
		if s.where != "" {
			parts[i] += " WHERE " + s.where
		}
	}
	var out []RetentionActivityDay
	if err := r.db.WithContext(ctx).Raw(strings.Join(parts, "\nUNION\n")).Scan(&out).Error; err != nil {
		return nil, fmt.Errorf("retention activity days: %w", err)
	}
	return out, nil
}
