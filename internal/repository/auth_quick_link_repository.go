package repository

import (
	"context"
	"time"

	"github.com/dadiary/backend/internal/domain"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// AuthQuickLinkRepository stores hashed quick-login tokens.
type AuthQuickLinkRepository struct {
	db *gorm.DB
}

// NewAuthQuickLinkRepository constructs the repository.
func NewAuthQuickLinkRepository(db *gorm.DB) *AuthQuickLinkRepository {
	return &AuthQuickLinkRepository{db: db}
}

// Insert stores a new token row.
func (r *AuthQuickLinkRepository) Insert(ctx context.Context, row *domain.AuthQuickLinkToken) error {
	if r == nil || r.db == nil || row == nil {
		return gorm.ErrInvalidDB
	}
	return r.db.WithContext(ctx).Create(row).Error
}

// Consume deletes an unexpired row. True when this caller won the race.
func (r *AuthQuickLinkRepository) Consume(ctx context.Context, tokenHash string, now time.Time) (uuid.UUID, bool, error) {
	if r == nil || r.db == nil {
		return uuid.Nil, false, gorm.ErrInvalidDB
	}
	var row domain.AuthQuickLinkToken
	err := r.db.WithContext(ctx).
		Where("token_hash = ? AND expires_at > ?", tokenHash, now.UTC()).
		Limit(1).Find(&row).Error
	if err != nil {
		return uuid.Nil, false, err
	}
	if row.UserID == uuid.Nil {
		return uuid.Nil, false, nil
	}
	res := r.db.WithContext(ctx).
		Where("token_hash = ? AND expires_at > ?", tokenHash, now.UTC()).
		Delete(&domain.AuthQuickLinkToken{})
	if res.Error != nil {
		return uuid.Nil, false, res.Error
	}
	if res.RowsAffected != 1 {
		return uuid.Nil, false, nil
	}
	return row.UserID, true, nil
}

// DeleteExpired removes old rows.
func (r *AuthQuickLinkRepository) DeleteExpired(ctx context.Context, now time.Time) (int64, error) {
	if r == nil || r.db == nil {
		return 0, gorm.ErrInvalidDB
	}
	res := r.db.WithContext(ctx).Where("expires_at <= ?", now.UTC()).Delete(&domain.AuthQuickLinkToken{})
	return res.RowsAffected, res.Error
}
