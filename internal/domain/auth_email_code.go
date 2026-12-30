package domain

import (
	"time"

	"github.com/google/uuid"
)

// Purposes of an emailed 6-digit code. A code issued for one purpose never
// verifies for another.
const (
	AuthEmailPurposeLogin = "login"
	AuthEmailPurposeReset = "reset"
)

// Scopes of auth_email_limit_hits rows.
const (
	AuthEmailHitRequestEmail = "request_email"
	AuthEmailHitRequestIP    = "request_ip"
	AuthEmailHitVerifyIP     = "verify_ip"
	// AuthEmailHitSend is one slot of the daily cap: taken when a request is
	// accepted and released if nothing is sent. It has no key, so the cap
	// survives account deletion without identifying anyone.
	AuthEmailHitSend = "send"
	// The next three mark a sent email against a smaller share of the cap.
	AuthEmailHitSendIP      = "send_ip"      // keyed by IP hash
	AuthEmailHitSendNew     = "send_new"     // any new account, no key
	AuthEmailHitSendAccount = "send_account" // one new account, keyed by address hash
	// AuthEmailHitWrongGuess is one rejected code, keyed by address hash. It is
	// counted whether or not a code exists, so it says nothing about accounts.
	AuthEmailHitWrongGuess = "guess"
)

// AuthEmailCode is the single outstanding code for one (purpose, address).
type AuthEmailCode struct {
	Purpose string `gorm:"primaryKey;size:16"`
	// EmailHash is SHA-256 of the normalized address (email.AddressHash).
	EmailHash string `gorm:"primaryKey;size:64"`
	// CodeHash is an HMAC of the code. The code itself is never stored.
	CodeHash  string    `gorm:"size:64;not null"`
	Attempts  int       `gorm:"not null"`
	ExpiresAt time.Time `gorm:"not null;index:idx_auth_email_codes_expires"`
	CreatedAt time.Time `gorm:"not null"`
}

// TableName for GORM.
func (AuthEmailCode) TableName() string { return "auth_email_codes" }

// AuthEmailLimitHit is one counted event for the persisted rate limits.
type AuthEmailLimitHit struct {
	ID        uuid.UUID `gorm:"type:uuid;primaryKey"`
	Scope     string    `gorm:"size:16;not null;index:idx_auth_email_limit_hits_key,priority:1"`
	Purpose   string    `gorm:"size:16;not null"`
	KeyHash   string    `gorm:"size:64;not null;index:idx_auth_email_limit_hits_key,priority:2"`
	CreatedAt time.Time `gorm:"not null;index:idx_auth_email_limit_hits_key,priority:3;index:idx_auth_email_limit_hits_created"`
}

// TableName for GORM.
func (AuthEmailLimitHit) TableName() string { return "auth_email_limit_hits" }
