package repository

import (
	"context"
	"time"

	"github.com/dadiary/backend/internal/domain"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// AuthHandoffRepository persists browser handoff tokens by hash.
type AuthHandoffRepository interface {
	// Replace stores row as the account's only outstanding token.
	Replace(ctx context.Context, row *domain.AuthHandoffToken) error
	// FindActive returns the unexpired row for tokenHash, or (nil, nil).
	FindActive(ctx context.Context, tokenHash string, now time.Time) (*domain.AuthHandoffToken, error)
	// Consume removes the unexpired row. Only one concurrent caller gets true.
	Consume(ctx context.Context, tokenHash string, now time.Time) (bool, error)
	DeleteForUser(ctx context.Context, userID uuid.UUID) error
	DeleteExpired(ctx context.Context, now time.Time) (int64, error)
	// HasActiveRefreshSession reports whether refreshHash is the hash of a
	// live refresh token of userID.
	HasActiveRefreshSession(ctx context.Context, userID uuid.UUID, refreshHash string, now time.Time) (bool, error)
}

// GormAuthHandoffRepository is the GORM adapter.
type GormAuthHandoffRepository struct {
	db *gorm.DB
}

// NewAuthHandoffRepository constructs the GORM adapter.
func NewAuthHandoffRepository(db *gorm.DB) *GormAuthHandoffRepository {
	return &GormAuthHandoffRepository{db: db}
}

func (r *GormAuthHandoffRepository) Replace(ctx context.Context, row *domain.AuthHandoffToken) error {
	if r == nil || r.db == nil || row == nil || row.UserID == uuid.Nil {
		return gorm.ErrInvalidDB
	}
	return r.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "user_id"}},
		UpdateAll: true,
	}).Create(row).Error
}

func (r *GormAuthHandoffRepository) FindActive(ctx context.Context, tokenHash string, now time.Time) (*domain.AuthHandoffToken, error) {
	if r == nil || r.db == nil {
		return nil, gorm.ErrInvalidDB
	}
	var rows []domain.AuthHandoffToken
	err := r.db.WithContext(ctx).
		Where("token_hash = ? AND expires_at > ?", tokenHash, now.UTC()).
		Limit(1).Find(&rows).Error
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	return &rows[0], nil
}

func (r *GormAuthHandoffRepository) Consume(ctx context.Context, tokenHash string, now time.Time) (bool, error) {
	if r == nil || r.db == nil {
		return false, gorm.ErrInvalidDB
	}
	res := r.db.WithContext(ctx).
		Where("token_hash = ? AND expires_at > ?", tokenHash, now.UTC()).
		Delete(&domain.AuthHandoffToken{})
	return res.RowsAffected == 1, res.Error
}

func (r *GormAuthHandoffRepository) DeleteForUser(ctx context.Context, userID uuid.UUID) error {
	if r == nil || r.db == nil || userID == uuid.Nil {
		return gorm.ErrInvalidDB
	}
	return r.db.WithContext(ctx).Where("user_id = ?", userID).Delete(&domain.AuthHandoffToken{}).Error
}

func (r *GormAuthHandoffRepository) DeleteExpired(ctx context.Context, now time.Time) (int64, error) {
	if r == nil || r.db == nil {
		return 0, gorm.ErrInvalidDB
	}
	res := r.db.WithContext(ctx).Where("expires_at <= ?", now.UTC()).Delete(&domain.AuthHandoffToken{})
	return res.RowsAffected, res.Error
}

func (r *GormAuthHandoffRepository) HasActiveRefreshSession(ctx context.Context, userID uuid.UUID, refreshHash string, now time.Time) (bool, error) {
	if r == nil || r.db == nil || userID == uuid.Nil {
		return false, gorm.ErrInvalidDB
	}
	var n int64
	err := r.db.WithContext(ctx).Model(&domain.RefreshSession{}).
		Where("user_id = ? AND token_hash = ? AND revoked_at IS NULL AND expires_at > ?", userID, refreshHash, now.UTC()).
		Count(&n).Error
	return n > 0, err
}
