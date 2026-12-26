package repository

import (
	"context"
	"fmt"
	"time"

	"github.com/dadiary/backend/internal/domain"
	"github.com/dadiary/backend/internal/streaktime"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// CompanionGiftRepository pays the daily AI companion xu into the coin wallet.
type CompanionGiftRepository struct {
	db *gorm.DB
}

// NewCompanionGiftRepository returns the gift store.
func NewCompanionGiftRepository(db *gorm.DB) *CompanionGiftRepository {
	return &CompanionGiftRepository{db: db}
}

// ClaimDaily pays domain.AIBuddyGiftCoins once per account per
// Asia/Ho_Chi_Minh day. The ledger id is the idempotency key, so concurrent
// claims and other instances pay at most once. granted is false for a repeat.
func (r *CompanionGiftRepository) ClaimDaily(ctx context.Context, userID uuid.UUID, now time.Time) (granted bool, balance int64, day string, err error) {
	if r == nil || r.db == nil {
		return false, 0, "", fmt.Errorf("database not configured")
	}
	if userID == uuid.Nil {
		return false, 0, "", fmt.Errorf("user required")
	}
	day = streaktime.DateOf(now).Format("2006-01-02")
	key := "aibuddy:" + userID.String() + ":" + day
	err = r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var err error
		balance, granted, err = creditCoinsOnce(tx, userID, domain.AIBuddyGiftCoins, key, domain.CoinReasonAIBuddyGift, now)
		return err
	})
	if err != nil {
		return false, 0, "", err
	}
	return granted, balance, day, nil
}
