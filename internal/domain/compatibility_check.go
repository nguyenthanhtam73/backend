package domain

import (
	"time"

	"github.com/google/uuid"
)

// CompatibilityCheckStatus is the lifecycle of one reserved compatibility check.
type CompatibilityCheckStatus string

const (
	// CompatibilityPending holds a slot while the model call runs.
	CompatibilityPending CompatibilityCheckStatus = "pending"
	// CompatibilityCompleted spends user quota.
	CompatibilityCompleted CompatibilityCheckStatus = "completed"
	// CompatibilityFailed is a provider failure. It counts only toward the IP cap.
	CompatibilityFailed CompatibilityCheckStatus = "failed"
)

// CompatibilityCheck is one request that was allowed to reach the model.
// Product names and photos are never stored.
type CompatibilityCheck struct {
	ID               uuid.UUID                `gorm:"type:uuid;primaryKey"`
	UserID           uuid.UUID                `gorm:"type:uuid;not null;index:idx_compatibility_checks_user_created,priority:1"`
	IPHash           string                   `gorm:"column:ip_hash;size:64;not null;default:'';index:idx_compatibility_checks_ip_created,priority:1"`
	Status           CompatibilityCheckStatus `gorm:"size:16;not null;default:pending"`
	IsValidCosmetics bool                     `gorm:"not null;default:false"`
	Verdict          *string                  `gorm:"size:16"`
	CreatedAt        time.Time                `gorm:"not null;index:idx_compatibility_checks_user_created,priority:2;index:idx_compatibility_checks_ip_created,priority:2"`
}
