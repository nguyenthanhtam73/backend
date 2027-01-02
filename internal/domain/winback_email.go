package domain

import (
	"time"

	"github.com/google/uuid"
)

// WinbackEmailStep records one win-back email (day 1, 3, or 7 after signup).
type WinbackEmailStep struct {
	UserID uuid.UUID `gorm:"type:uuid;primaryKey"`
	Step   int       `gorm:"primaryKey"`
	SentAt time.Time `gorm:"not null"`
}

func (WinbackEmailStep) TableName() string { return "winback_email_steps" }

// ReminderEmailDaily ensures at most one outbound reminder email per user per VN day.
type ReminderEmailDaily struct {
	UserID uuid.UUID `gorm:"type:uuid;primaryKey"`
	VnDate string    `gorm:"type:date;primaryKey"` // YYYY-MM-DD Asia/Ho_Chi_Minh
	SentAt time.Time `gorm:"not null"`
}

func (ReminderEmailDaily) TableName() string { return "reminder_email_daily" }

// AuthQuickLinkToken is a single-use quick-login link (hash only at rest).
type AuthQuickLinkToken struct {
	TokenHash string    `gorm:"size:64;primaryKey"`
	UserID    uuid.UUID `gorm:"type:uuid;not null;index"`
	ExpiresAt time.Time `gorm:"not null;index"`
	CreatedAt time.Time `gorm:"not null"`
}

func (AuthQuickLinkToken) TableName() string { return "auth_quick_link_tokens" }

// WinbackEmailRunDay records that the evening win-back pass finished for a VN date.
type WinbackEmailRunDay struct {
	VnDate     string    `gorm:"type:date;primaryKey"`
	Halted     bool      `gorm:"not null;default:false"`
	FinishedAt time.Time `gorm:"not null"`
}

func (WinbackEmailRunDay) TableName() string { return "winback_email_run_days" }

// WinbackEmailDryRunDay records a disabled-flag dry run for one VN date.
type WinbackEmailDryRunDay struct {
	VnDate     string    `gorm:"type:date;primaryKey"`
	FinishedAt time.Time `gorm:"not null"`
}

func (WinbackEmailDryRunDay) TableName() string { return "winback_email_dry_run_days" }
