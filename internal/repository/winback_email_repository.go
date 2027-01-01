package repository

import (
	"context"
	"fmt"
	"time"

	"github.com/dadiary/backend/internal/domain"
	"github.com/dadiary/backend/internal/reminder"
	"github.com/dadiary/backend/internal/streaktime"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// WinbackEmailRepository persists win-back steps and lists candidates.
type WinbackEmailRepository struct {
	db *gorm.DB
}

// NewWinbackEmailRepository constructs the repository.
func NewWinbackEmailRepository(db *gorm.DB) *WinbackEmailRepository {
	return &WinbackEmailRepository{db: db}
}

func (r *WinbackEmailRepository) dbOrErr() (*gorm.DB, error) {
	if r == nil || r.db == nil {
		return nil, fmt.Errorf("database not configured")
	}
	return r.db, nil
}

// SentSteps returns which steps (1,3,7) were already emailed.
func (r *WinbackEmailRepository) SentSteps(ctx context.Context, userID uuid.UUID) (map[int]bool, error) {
	db, err := r.dbOrErr()
	if err != nil {
		return nil, err
	}
	var steps []int
	err = db.WithContext(ctx).
		Model(&domain.WinbackEmailStep{}).
		Where("user_id = ?", userID).
		Pluck("step", &steps).Error
	if err != nil {
		return nil, err
	}
	out := map[int]bool{}
	for _, s := range steps {
		out[s] = true
	}
	return out, nil
}

// TryClaimStep records a step send. False when already sent.
func (r *WinbackEmailRepository) TryClaimStep(ctx context.Context, userID uuid.UUID, step int) (bool, error) {
	db, err := r.dbOrErr()
	if err != nil {
		return false, err
	}
	tx := db.WithContext(ctx).
		Clauses(clause.OnConflict{DoNothing: true}).
		Create(&domain.WinbackEmailStep{
			UserID: userID,
			Step:   step,
			SentAt: time.Now().UTC(),
		})
	if tx.Error != nil {
		return false, tx.Error
	}
	return tx.RowsAffected > 0, nil
}

// ReleaseStep rolls back a failed send claim.
func (r *WinbackEmailRepository) ReleaseStep(ctx context.Context, userID uuid.UUID, step int) error {
	db, err := r.dbOrErr()
	if err != nil {
		return err
	}
	return db.WithContext(ctx).
		Where("user_id = ? AND step = ?", userID, step).
		Delete(&domain.WinbackEmailStep{}).Error
}

// CountSentOnDate counts win-back emails whose sent_at falls on vnDate (ICT).
func (r *WinbackEmailRepository) CountSentOnDate(ctx context.Context, vnDate string) (int64, error) {
	db, err := r.dbOrErr()
	if err != nil {
		return 0, err
	}
	start, err := time.ParseInLocation("2006-01-02", vnDate, streaktime.Location)
	if err != nil {
		return 0, err
	}
	end := start.AddDate(0, 0, 1)
	var n int64
	err = db.WithContext(ctx).
		Model(&domain.WinbackEmailStep{}).
		Where("sent_at >= ? AND sent_at < ?", start.UTC(), end.UTC()).
		Count(&n).Error
	return n, err
}

// ListCandidates returns active users who still owe at least one win-back step
// and have not checked in after their signup VN day. reminder.ExcludeMuted runs
// inside the query for JobWinbackEmail.
func (r *WinbackEmailRepository) ListCandidates(
	ctx context.Context,
	limit int,
	excludeReturned func(db *gorm.DB) *gorm.DB,
) ([]domain.User, error) {
	db, err := r.dbOrErr()
	if err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 5000
	}
	q := db.WithContext(ctx).Model(&domain.User{}).
		Where("users.is_active = ?", true).
		Where("users.email_unsubscribed_at IS NULL").
		Where("(users.email <> '' AND users.email IS NOT NULL)")
	q = reminder.ExcludeMuted(ctx, q, "users.id", reminder.JobWinbackEmail)
	if excludeReturned != nil {
		q = excludeReturned(q)
	}
	// Incomplete sequence: fewer than three step rows.
	q = q.Where(`(SELECT COUNT(*) FROM winback_email_steps w WHERE w.user_id = users.id) < 3`)
	var rows []domain.User
	err = q.Order("users.created_at ASC").Limit(limit).Find(&rows).Error
	return rows, err
}