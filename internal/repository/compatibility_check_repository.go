package repository

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/dadiary/backend/internal/domain"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

var (
	// ErrCompatibilityQuota means the user has no slot left in the rolling window.
	ErrCompatibilityQuota = errors.New("compatibility quota exhausted")
	// ErrCompatibilityIPLimit means the client IP hit its request cap.
	ErrCompatibilityIPLimit = errors.New("compatibility ip rate limited")
)

// CompatibilityLimits are the caps checked while reserving a slot.
type CompatibilityLimits struct {
	UserLimit  int
	UserWindow time.Duration
	// IPLimit <= 0 skips the IP cap.
	IPLimit  int
	IPWindow time.Duration
	// PendingTTL drops a reservation that was never finished (process crash)
	// from the user's quota.
	PendingTTL time.Duration
}

// CompatibilityCheckRepository persists compatibility_checks.
type CompatibilityCheckRepository struct {
	db *gorm.DB
	// mu serialises Reserve on SQLite, which has no advisory locks.
	mu sync.Mutex
}

// NewCompatibilityCheckRepository returns a repository backed by db.
func NewCompatibilityCheckRepository(db *gorm.DB) *CompatibilityCheckRepository {
	return &CompatibilityCheckRepository{db: db}
}

// UsageTimes returns, oldest first, the rows that count against the user's
// quota at now.
func (r *CompatibilityCheckRepository) UsageTimes(ctx context.Context, userID uuid.UUID, lim CompatibilityLimits, now time.Time) ([]time.Time, error) {
	if r == nil || r.db == nil {
		return nil, fmt.Errorf("database not configured")
	}
	return compatibilityUsage(r.db.WithContext(ctx), userID, lim, now.UTC())
}

func compatibilityUsage(db *gorm.DB, userID uuid.UUID, lim CompatibilityLimits, now time.Time) ([]time.Time, error) {
	var rows []domain.CompatibilityCheck
	err := db.Select("created_at").
		Where("user_id = ? AND created_at > ?", userID, now.Add(-lim.UserWindow)).
		Where("status = ? OR (status = ? AND created_at > ?)",
			domain.CompatibilityCompleted, domain.CompatibilityPending, now.Add(-lim.PendingTTL)).
		Order("created_at ASC").
		Find(&rows).Error
	if err != nil {
		return nil, err
	}
	times := make([]time.Time, len(rows))
	for i := range rows {
		times[i] = rows[i].CreatedAt.UTC()
	}
	return times, nil
}

// Reserve checks both caps and inserts row as pending in one transaction.
// Postgres advisory locks on the user and the IP make concurrent requests
// (double clicks, many accounts on one address) wait for each other.
//
// On ErrCompatibilityIPLimit, retryAt is when the IP gets its next slot.
func (r *CompatibilityCheckRepository) Reserve(ctx context.Context, row *domain.CompatibilityCheck, lim CompatibilityLimits) (retryAt time.Time, err error) {
	if r == nil || r.db == nil {
		return time.Time{}, fmt.Errorf("database not configured")
	}
	if row == nil || row.UserID == uuid.Nil {
		return time.Time{}, fmt.Errorf("user id required")
	}
	postgres := r.db.Dialector.Name() == "postgres"
	if !postgres {
		r.mu.Lock()
		defer r.mu.Unlock()
	}
	now := row.CreatedAt.UTC()
	limitIP := lim.IPLimit > 0 && row.IPHash != ""

	err = r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if postgres {
			// Every caller locks user then IP, so the two cannot deadlock.
			keys := []string{"compat:user:" + row.UserID.String()}
			if limitIP {
				keys = append(keys, "compat:ip:"+row.IPHash)
			}
			for _, key := range keys {
				if err := tx.Exec("SELECT pg_advisory_xact_lock(hashtextextended(?, 0))", key).Error; err != nil {
					return err
				}
			}
		}

		used, err := compatibilityUsage(tx, row.UserID, lim, now)
		if err != nil {
			return err
		}
		if len(used) >= lim.UserLimit {
			return ErrCompatibilityQuota
		}

		if limitIP {
			var recent []domain.CompatibilityCheck
			if err := tx.Select("created_at").
				Where("ip_hash = ? AND created_at > ?", row.IPHash, now.Add(-lim.IPWindow)).
				Order("created_at ASC").
				Find(&recent).Error; err != nil {
				return err
			}
			if len(recent) >= lim.IPLimit {
				retryAt = recent[len(recent)-lim.IPLimit].CreatedAt.UTC().Add(lim.IPWindow)
				return ErrCompatibilityIPLimit
			}
		}

		row.Status = domain.CompatibilityPending
		row.CreatedAt = now
		return tx.Create(row).Error
	})
	return retryAt, err
}

// Complete marks a reservation as spent.
func (r *CompatibilityCheckRepository) Complete(ctx context.Context, id uuid.UUID, isValid bool, verdict string) error {
	var stored *string
	if verdict != "" {
		stored = &verdict
	}
	return r.finish(ctx, id, map[string]any{
		"status":             domain.CompatibilityCompleted,
		"is_valid_cosmetics": isValid,
		"verdict":            stored,
	})
}

// Fail releases the user's slot. The row still counts toward the IP cap.
func (r *CompatibilityCheckRepository) Fail(ctx context.Context, id uuid.UUID) error {
	return r.finish(ctx, id, map[string]any{"status": domain.CompatibilityFailed})
}

func (r *CompatibilityCheckRepository) finish(ctx context.Context, id uuid.UUID, updates map[string]any) error {
	if r == nil || r.db == nil {
		return fmt.Errorf("database not configured")
	}
	res := r.db.WithContext(ctx).Model(&domain.CompatibilityCheck{}).
		Where("id = ? AND status = ?", id, domain.CompatibilityPending).
		Updates(updates)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return fmt.Errorf("compatibility check %s is not pending", id)
	}
	return nil
}
