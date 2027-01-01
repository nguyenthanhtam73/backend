package repository

import (
	"context"
	"fmt"
	"time"

	"github.com/dadiary/backend/internal/domain"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ReminderEmailDailyRepository caps reminder emails to one per user per VN day.
type ReminderEmailDailyRepository struct {
	db *gorm.DB
}

// NewReminderEmailDailyRepository constructs the repository.
func NewReminderEmailDailyRepository(db *gorm.DB) *ReminderEmailDailyRepository {
	return &ReminderEmailDailyRepository{db: db}
}

func (r *ReminderEmailDailyRepository) dbOrErr() (*gorm.DB, error) {
	if r == nil || r.db == nil {
		return nil, fmt.Errorf("database not configured")
	}
	return r.db, nil
}

// HasSent reports whether userID already received a reminder email on vnDate.
func (r *ReminderEmailDailyRepository) HasSent(ctx context.Context, userID uuid.UUID, vnDate string) (bool, error) {
	db, err := r.dbOrErr()
	if err != nil {
		return false, err
	}
	var n int64
	err = db.WithContext(ctx).
		Model(&domain.ReminderEmailDaily{}).
		Where("user_id = ? AND vn_date = ?", userID, vnDate).
		Count(&n).Error
	return n > 0, err
}

// TryClaim inserts the daily row. False when the user already got a reminder today.
func (r *ReminderEmailDailyRepository) TryClaim(ctx context.Context, userID uuid.UUID, vnDate string) (bool, error) {
	db, err := r.dbOrErr()
	if err != nil {
		return false, err
	}
	if userID == uuid.Nil || vnDate == "" {
		return false, fmt.Errorf("user id and vn date required")
	}
	tx := db.WithContext(ctx).
		Clauses(clause.OnConflict{DoNothing: true}).
		Create(&domain.ReminderEmailDaily{
			UserID: userID,
			VnDate: vnDate,
			SentAt: time.Now().UTC(),
		})
	if tx.Error != nil {
		return false, tx.Error
	}
	return tx.RowsAffected > 0, nil
}

// Release removes a claim after a failed send.
func (r *ReminderEmailDailyRepository) Release(ctx context.Context, userID uuid.UUID, vnDate string) error {
	db, err := r.dbOrErr()
	if err != nil {
		return err
	}
	return db.WithContext(ctx).
		Where("user_id = ? AND vn_date = ?", userID, vnDate).
		Delete(&domain.ReminderEmailDaily{}).Error
}

// CountForDate returns how many users received a reminder on vnDate.
func (r *ReminderEmailDailyRepository) CountForDate(ctx context.Context, vnDate string) (int64, error) {
	db, err := r.dbOrErr()
	if err != nil {
		return 0, err
	}
	var n int64
	err = db.WithContext(ctx).
		Model(&domain.ReminderEmailDaily{}).
		Where("vn_date = ?", vnDate).
		Count(&n).Error
	return n, err
}
