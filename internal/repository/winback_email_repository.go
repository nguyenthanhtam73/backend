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

// SignupWindowBounds is the created_at range for signup VN dates
// [today-7, today-1] inclusive (today is a VN civil date).
func SignupWindowBounds(today time.Time) (startInclusive, endExclusive time.Time) {
	today = streaktime.DateOf(today)
	minD := today.AddDate(0, 0, -7)
	maxD := today.AddDate(0, 0, -1)
	startInclusive = time.Date(minD.Year(), minD.Month(), minD.Day(), 0, 0, 0, 0, streaktime.Location)
	endExclusive = time.Date(maxD.Year(), maxD.Month(), maxD.Day(), 0, 0, 0, 0, streaktime.Location).
		AddDate(0, 0, 1)
	return startInclusive, endExclusive
}

// ListCandidates returns active users whose signup falls on a VN date between
// today-7 and today-1 inclusive, newest signup first. reminder.ExcludeMuted runs
// for JobWinbackEmail. Callers still filter returned check-ins in Go.
func (r *WinbackEmailRepository) ListCandidates(
	ctx context.Context,
	today time.Time,
	limit int,
) ([]domain.User, error) {
	db, err := r.dbOrErr()
	if err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 5000
	}
	minVN := streaktime.DateOf(today.AddDate(0, 0, -7)).Format("2006-01-02")
	maxVN := streaktime.DateOf(today.AddDate(0, 0, -1)).Format("2006-01-02")
	startUTC, endUTC := SignupWindowBounds(today)

	q := db.WithContext(ctx).Model(&domain.User{}).
		Where("users.is_active = ?", true).
		Where("users.email_unsubscribed_at IS NULL").
		Where("(users.email <> '' AND users.email IS NOT NULL)")
	q = reminder.ExcludeMuted(ctx, q, "users.id", reminder.JobWinbackEmail)
	q = q.Where("users.email_reminder_suppressed_at IS NULL")
	q = excludePlusLocalPartFromEmail(q, db)
	if db.Dialector != nil && db.Dialector.Name() == "postgres" {
		q = q.Where(
			"(users.created_at AT TIME ZONE 'Asia/Ho_Chi_Minh')::date BETWEEN ? AND ?",
			minVN, maxVN,
		)
	} else {
		q = q.Where("users.created_at >= ? AND users.created_at < ?", startUTC.UTC(), endUTC.UTC())
	}
	q = q.Where(`(SELECT COUNT(*) FROM winback_email_steps w WHERE w.user_id = users.id) < 3`)
	var rows []domain.User
	err = q.Order("users.created_at DESC").Limit(limit).Find(&rows).Error
	return rows, err
}

// IsRunDayClosed reports whether the win-back pass already finished for vnDate.
func (r *WinbackEmailRepository) IsRunDayClosed(ctx context.Context, vnDate string) (bool, error) {
	db, err := r.dbOrErr()
	if err != nil {
		return false, err
	}
	var n int64
	err = db.WithContext(ctx).Model(&domain.WinbackEmailRunDay{}).Where("vn_date = ?", vnDate).Count(&n).Error
	return n > 0, err
}

// CloseRunDay marks the VN civil day as done. Idempotent.
func (r *WinbackEmailRepository) CloseRunDay(ctx context.Context, vnDate string, halted bool) error {
	db, err := r.dbOrErr()
	if err != nil {
		return err
	}
	row := &domain.WinbackEmailRunDay{
		VnDate:     vnDate,
		Halted:     halted,
		FinishedAt: time.Now().UTC(),
	}
	return db.WithContext(ctx).
		Clauses(clause.OnConflict{DoNothing: true}).
		Create(row).Error
}

// IsDryRunDayClosed reports whether the disabled-flag dry run already ran for vnDate.
func (r *WinbackEmailRepository) IsDryRunDayClosed(ctx context.Context, vnDate string) (bool, error) {
	db, err := r.dbOrErr()
	if err != nil {
		return false, err
	}
	var n int64
	err = db.WithContext(ctx).Model(&domain.WinbackEmailDryRunDay{}).Where("vn_date = ?", vnDate).Count(&n).Error
	return n > 0, err
}

// CloseDryRunDay marks the VN date dry run as done (idempotent). Does not block live send.
func (r *WinbackEmailRepository) CloseDryRunDay(ctx context.Context, vnDate string) error {
	db, err := r.dbOrErr()
	if err != nil {
		return err
	}
	row := &domain.WinbackEmailDryRunDay{
		VnDate:     vnDate,
		FinishedAt: time.Now().UTC(),
	}
	return db.WithContext(ctx).
		Clauses(clause.OnConflict{DoNothing: true}).
		Create(row).Error
}

func excludePlusLocalPartFromEmail(q *gorm.DB, db *gorm.DB) *gorm.DB {
	if db != nil && db.Dialector != nil && db.Dialector.Name() == "postgres" {
		return q.Where("split_part(users.email, '@', 1) NOT LIKE '%+%'")
	}
	return q.Where(
		`(CASE WHEN instr(users.email, '@') > 0 THEN substr(users.email, 1, instr(users.email, '@') - 1) ELSE users.email END) NOT LIKE '%+%'`,
	)
}
